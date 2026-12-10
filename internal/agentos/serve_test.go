package agentos

import (
	"bytes"
	"strings"
	"testing"
)

func TestServeArguments(t *testing.T) {
	for _, tt := range []struct {
		arg      string
		wantCode int
		wantOut  []string
		wantErr  []string
		wantPath string
	}{
		{arg: "-h", wantOut: []string{serveUsage, "bashy -c", "owner-only", "BASHY_SESSION", "Ctrl-C"}},
		{arg: "--help", wantOut: []string{serveUsage, "bashy -c", "owner-only", "BASHY_SESSION", "Ctrl-C"}},
		{arg: "--unknown", wantCode: 2, wantErr: []string{`unknown flag "--unknown"`, serveUsage}},
		{arg: "sockets/session.sock", wantPath: "sockets/session.sock"},
	} {
		t.Run(tt.arg, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			var path string
			code := runServe([]string{tt.arg}, &stdout, &stderr, func(socket string) error {
				if tt.wantPath == "" {
					t.Fatal("serve called for a flag")
				}
				path = socket
				return nil
			})
			if code != tt.wantCode || path != tt.wantPath {
				t.Fatalf("exit = %d, socket = %q, want %d and %q", code, path, tt.wantCode, tt.wantPath)
			}
			for _, output := range []struct {
				got  string
				want []string
			}{
				{stdout.String(), tt.wantOut},
				{stderr.String(), tt.wantErr},
			} {
				if len(output.want) == 0 && output.got != "" {
					t.Errorf("unexpected output %q", output.got)
				}
				for _, want := range output.want {
					if !strings.Contains(output.got, want) {
						t.Errorf("output %q is missing %q", output.got, want)
					}
				}
			}
		})
	}
}
