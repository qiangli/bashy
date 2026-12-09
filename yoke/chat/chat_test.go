package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qiangli/bashy/yoke/internal/adapter"
	"github.com/qiangli/yoke/pkg/bus"
)

func TestStandaloneHelpAndDeps(t *testing.T) {
	cmd := newChatCmd()
	var out, errBuf bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errBuf)
	code := adapter.RunCobraArgs(cmd, []string{"--help"}, "bashy chat:", nil)
	if code != 0 {
		t.Fatalf("chat --help exited %d: stderr=%s", code, errBuf.String())
	}
	if out.Len() == 0 {
		t.Fatalf("chat --help produced empty stdout")
	}
	adapter.AssertStandaloneDeps(t, "chat", "github.com/qiangli/bashy/yoke/internal/commswire", "github.com/qiangli/bashy/yoke/pkg/chatmark", "github.com/qiangli/bashy/yoke/internal/commandcobra")
}

func TestStandaloneChatResolvesOwnedOutpost(t *testing.T) {
	home := t.TempDir()
	t.Chdir(home)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_MEET_DIR", filepath.Join(home, "meet"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/fixture-sender")
	t.Setenv("BASHY_INSTANCE", "")
	previous := bus.RemoteResolve
	t.Cleanup(func() { bus.RemoteResolve = previous })

	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/peers":
			_, _ = io.WriteString(w, `{"peers":[{"host":"fixture-peer","owned":true}]}`)
		case "/api/v1/profile":
			_, _ = io.WriteString(w, `{"id":"fixture-owner","visibility":"private"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(hub.Close)
	t.Setenv("BASHY_CLOUDBOX_URL", hub.URL)
	t.Setenv("BASHY_FLEET_TOKEN", "fixture-token")
	pairDir := filepath.Join(home, "config", "outpost")
	if err := os.MkdirAll(pairDir, 0o700); err != nil {
		t.Fatal(err)
	}
	pair := fmt.Sprintf(`{"cloudbox":{"host":"fixture-local","portal_url":%q,"token":"fixture-token"}}`, hub.URL)
	if err := os.WriteFile(filepath.Join(pairDir, "agent.json"), []byte(pair), 0o600); err != nil {
		t.Fatal(err)
	}

	const peer = "fixture-reader@fixture-peer"
	t.Run("send", func(t *testing.T) {
		cmd := newChatCmd()
		cmd.SetArgs([]string{"send", "--", peer, " "})
		// The owned chat handler validates the body after resolving the seat.
		// A blank body exercises the routing boundary without a backing store.
		if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "[invalid-message]") {
			t.Fatalf("expected the owned chat handler to reject a blank message, got %v", err)
		}
	})
	t.Run("read", func(t *testing.T) {
		cmd := newChatCmd()
		cmd.SetArgs([]string{"read", "--", peer})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("expected filtered chat read to accept the owned seat: %v", err)
		}
	})
}
