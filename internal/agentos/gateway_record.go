package agentos

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"

	"github.com/qiangli/yoke/pkg/bus"
)

type gatewayRecordKey struct{}

var gatewayClientLabel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,39}$`)

func gatewayRunRecordFor(h http.Header) bus.GatewayRecord {
	c := (&siteMCP{outpost: true, stamp: mcpGatewayApp}).caller(h)
	if c.Tier != siteTierOwner || c.Principal == "" || c.Principal == "anonymous" || len(c.Principal) > 320 || strings.ContainsAny(c.Principal, "\r\n\x00") {
		return bus.GatewayRecord{}
	}
	label := strings.TrimSpace(h.Get(mcpGatewayClientHeader))
	if !gatewayClientLabel.MatchString(label) {
		label = ""
	}
	return bus.GatewayRecord{Owner: c.Principal, Client: label}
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

func readGatewayRecord() error {
	if os.Getenv(gatewayRecordMarker) != "3" || !bus.DirectMCPParent() {
		return nil
	}
	os.Unsetenv(gatewayRecordMarker)
	f := os.NewFile(3, "gateway record")
	if f == nil {
		return errors.New("missing gateway record")
	}
	defer f.Close()
	var record bus.GatewayRecord
	if err := json.NewDecoder(io.LimitReader(f, 4096)).Decode(&record); err != nil {
		return err
	}
	bus.SetGatewayRecord(record.Owner, record.Client)
	return nil
}
