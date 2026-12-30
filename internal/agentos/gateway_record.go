package agentos

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"github.com/qiangli/yoke/pkg/bus"
)

type gatewayRecordKey struct{}

var gatewayClientLabel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,39}$`)

func gatewayRunRecordFor(h http.Header) bus.GatewayRecord {
	c := (&siteMCP{outpost: true, stamp: mcpGatewayApp}).caller(h)
	if c.Tier != siteTierOwner {
		return bus.GatewayRecord{}
	}
	return gatewayDisplayRecord(c.Principal, h.Get(mcpGatewayClientHeader))
}

func gatewayDisplayRecord(owner, client string) bus.GatewayRecord {
	if owner == "" || owner == "anonymous" || len(owner) > 320 || strings.ContainsAny(owner, "\r\n\x00") {
		return bus.GatewayRecord{}
	}
	label := strings.TrimSpace(client)
	if !gatewayClientLabel.MatchString(label) {
		label = ""
	}
	return bus.GatewayRecord{Owner: owner, Client: label}
}

// The server writes one bounded record before starting the verb. The
// descriptor is private to that child and closed before any agent launch.
func gatewayRecordPipe(record bus.GatewayRecord) (*os.File, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	err = json.NewEncoder(w).Encode(record)
	w.Close()
	if err != nil {
		r.Close()
		return nil, err
	}
	return r, nil
}

const gatewayRecordMarker = "BASHY_GATEWAY_RECORD_FD"

// Go refuses ExtraFiles on Windows (syscall/exec_windows.go: EWINDOWS) and
// DirectMCPParent has no Windows processCommand, so Windows sends neither the
// record pipe nor its marker; the capped child records assistant via gateway.
func attachGatewayRecord(goos string, cmd *exec.Cmd, record bus.GatewayRecord) (func(), error) {
	if goos == "windows" {
		return func() {}, nil
	}
	r, err := gatewayRecordPipe(record)
	if err != nil {
		return nil, err
	}
	cmd.ExtraFiles = []*os.File{r}
	cmd.Env = append(cmd.Env, gatewayRecordMarker+"=3")
	return func() { _ = r.Close() }, nil
}

func takeGatewayRecordPipe() *os.File {
	marker := os.Getenv(gatewayRecordMarker)
	os.Unsetenv(gatewayRecordMarker)
	if marker != "3" || !isRecordPipeFD(3) {
		return nil
	}
	return os.NewFile(3, "gateway record")
}

func readGatewayRecord() error {
	f := takeGatewayRecordPipe()
	if f == nil {
		return nil
	}
	defer f.Close()
	if !bus.DirectMCPParent() && !bus.DirectGatewayRunParent() {
		return nil
	}
	var record bus.GatewayRecord
	if err := json.NewDecoder(io.LimitReader(f, 4096)).Decode(&record); err != nil {
		return err
	}
	bus.SetGatewayRecord(record.Owner, record.Client)
	return nil
}

func recordGatewayVerbStart() error {
	if err := readGatewayRecord(); err != nil {
		return err
	}
	if bus.CurrentGatewayRecord().Owner == "" {
		bus.SetGatewayAssistant()
	}
	return nil
}
