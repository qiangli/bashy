package agentos

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/src"
)

// standInProduct is one shell script for bashy, bash, sh and outpost. It
// passes the install probes, reports a running outpost, and writes what it is
// asked to do to $STANDIN_LOG: the refresh (it takes a moment) and the
// upgrade, which is where the running outpost restarts with its services.
const standInProduct = `#!/bin/sh
log() { echo "$1" >> "$STANDIN_LOG"; }
case "$(basename "$0") $*" in
"outpost version --json") echo '{"Version":"1.0","OS":"'"$STANDIN_OS"'","Arch":"'"$STANDIN_ARCH"'"}' ;;
"outpost status --local-presence") echo '{"running":true,"addr":"127.0.0.1:1"}' ;;
"outpost --host 127.0.0.1:1 status --json") echo '{"status":{"binary_path":"'"$STANDIN_OUTPOST"'"}}' ;;
"outpost --host 127.0.0.1:1 upgrade "*) log restart ;;
*" --version") echo "$(basename "$0") 1.0-bashy-1.0" ;;
"bashy self refresh-src") log refresh-start; sleep 0.3; log refresh-done; exit "$STANDIN_REFRESH_EXIT" ;;
*) echo "unexpected: $0 $*" >&2; exit 2 ;;
esac
`

func runInstallWithStandIns(t *testing.T, refreshExit string) (log, stderr string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell stand-ins")
	}
	tmp := t.TempDir()
	t.Setenv("BASHY_HOME", filepath.Join(tmp, "home"))
	checkout, err := src.CheckoutDestination(src.Home(), "bashy")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(checkout, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	stage, inst := filepath.Join(tmp, "stage"), filepath.Join(tmp, "inst")
	members := map[string]string{}
	for _, dir := range []string{stage, inst} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range requiredProductMemberNames() {
		members[name] = filepath.Join(stage, name)
		if err := os.WriteFile(members[name], []byte(standInProduct), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(inst, "outpost"), []byte(standInProduct), 0o755); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(tmp, "log")
	t.Setenv("STANDIN_LOG", logPath)
	t.Setenv("STANDIN_OS", runtime.GOOS)
	t.Setenv("STANDIN_ARCH", runtime.GOARCH)
	t.Setenv("STANDIN_OUTPOST", filepath.Join(inst, "outpost"))
	t.Setenv("STANDIN_REFRESH_EXIT", refreshExit)
	var out, errOut bytes.Buffer
	if err := installProduct(context.Background(), members, filepath.Join(inst, "bashy"), &out, &errOut); err != nil {
		t.Fatalf("installProduct = %v; stderr %q", err, errOut.String())
	}
	b, _ := os.ReadFile(logPath)
	return string(b), errOut.String()
}

// The new bashy refreshes the checkout, and the install waits for it, before
// the running outpost is asked to upgrade and restart its services.
func TestSelfInstallRefreshesSourceBeforeRestart(t *testing.T) {
	log, _ := runInstallWithStandIns(t, "0")
	if log != "refresh-start\nrefresh-done\nrestart\n" {
		t.Fatalf("order = %q, want the refresh finished before the restart", log)
	}
}

// A refresh that fails does not stop the install; the fix line is printed.
func TestSelfInstallGoesOnWhenRefreshFails(t *testing.T) {
	log, stderr := runInstallWithStandIns(t, "1")
	if log != "refresh-start\nrefresh-done\nrestart\n" {
		t.Fatalf("order = %q, want the restart after a failed refresh", log)
	}
	if !strings.Contains(stderr, "source pin: not refreshed (exit status 1); later: bashy self refresh-src") {
		t.Fatalf("stderr = %q, want the fix line", stderr)
	}
}
