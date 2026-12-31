package agentos

import (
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

const gatewayRecordMarker = bus.GatewayRecordFDEnv

// The server offers one record on a socket it makes for this child; the
// child checks it back at this process (bus.ProveGatewayParent). Go refuses
// ExtraFiles on Windows (syscall/exec_windows.go: EWINDOWS) and DirectMCPParent
// has no Windows processCommand, so Windows sends neither the socket nor its
// marker; the capped child records assistant via gateway.
func attachGatewayRecord(goos string, cmd *exec.Cmd, record bus.GatewayRecord) (*bus.GatewayRecordOffer, error) {
	if goos == "windows" {
		return nil, nil
	}
	return bus.OfferGatewayRecord(cmd, record)
}

func takeGatewayRecordPipe() *os.File {
	marker := os.Getenv(gatewayRecordMarker)
	os.Unsetenv(gatewayRecordMarker)
	if marker != "3" || !isRecordFD(3) {
		return nil
	}
	return os.NewFile(3, "gateway record")
}

func readGatewayRecord() error {
	f := takeGatewayRecordPipe()
	if f == nil {
		return nil
	}
	if record, ok := bus.ProveGatewayParent(f, bus.DirectMCPParent() || bus.DirectGatewayRunParent()); ok {
		bus.SetGatewayRecord(record.Owner, record.Client)
	}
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
