package shareroutesatellite

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	os.Exit(m.Run())
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	for dir := filepath.Dir(file); ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, "cmd", "bashy")); err == nil {
			return dir
		}
		if filepath.Dir(dir) == dir {
			t.Fatal("bashy repository root not found")
		}
	}
}

func bashyBin(t *testing.T) string {
	t.Helper()
	bin, err := exec.LookPath("bashy")
	if err != nil {
		t.Skip("bashy is not installed")
	}
	return bin
}

const fakeOutpost = `#!/bin/sh
echo "$*" >> "$FAKE_DIR/calls.log"
case "$1 $2" in
  "apps add") exit 0 ;;
  "apps share")
    [ "${FAKE_SHARE_FAIL:-}" = 1 ] && exit 1
    echo '{"share":{"id":"grant-42"}}' ;;
  "apps unshare") exit 0 ;;
  *) exit 2 ;;
esac
`

type fixture struct {
	t                  *testing.T
	root, file, script string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	f := &fixture{t: t, root: root, file: filepath.Join(root, "approved.pdf"), script: filepath.Join(moduleRoot(t), "examples", "share-route-satellite", "share-route-satellite.bsh")}
	if err := os.WriteFile(f.file, []byte("approved bytes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(root, "outpost")
	if err := os.WriteFile(fake, []byte(fakeOutpost), 0o700); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) run(args ...string) (string, int) {
	f.t.Helper()
	if runtime.GOOS == "windows" {
		f.t.Skip("fixture uses a POSIX fake outpost")
	}
	cmd := exec.Command(bashyBin(f.t), append([]string{"--bashsharp", f.script}, args...)...)
	cmd.Env = append(os.Environ(), "BASHY_HINTS=off", "FAKE_DIR="+f.root, "SHARE_ROUTE_SATELLITE_OUTPOST_BIN="+filepath.Join(f.root, "outpost"), "SHARE_ROUTE_SATELLITE_URL=http://127.0.0.1:8765/approved.pdf")
	out, err := cmd.CombinedOutput()
	if err == nil {
		return string(out), 0
	}
	if exit, ok := err.(*exec.ExitError); ok {
		return string(out), exit.ExitCode()
	}
	f.t.Fatal(err)
	return "", -1
}

func (f *fixture) offerArgs() []string {
	b, err := os.ReadFile(f.file)
	if err != nil {
		f.t.Fatal(err)
	}
	sum := fmt.Sprintf("%x", sha256.Sum256(b))
	return []string{"offer", "--file", f.file, "--name", "approved.pdf", "--sha256", sum, "--size", fmt.Sprint(len(b)), "--to", "member@example.test", "--expires", "2026-12-02T12:00:00Z"}
}

func TestOfferPublishesOneApprovedFileAndGrantsOneMember(t *testing.T) {
	f := newFixture(t)
	out, code := f.run(f.offerArgs()...)
	if code != 0 || strings.TrimSpace(out) != `{"ref":"satellite://share-docs-874009709507/grant-42"}` {
		t.Fatalf("offer exit %d: %s", code, out)
	}
	calls, err := os.ReadFile(filepath.Join(f.root, "calls.log"))
	if err != nil {
		t.Fatal(err)
	}
	got := string(calls)
	for _, want := range []string{"apps add share-docs-874009709507 --url http://127.0.0.1:8765/approved.pdf --require-login", "apps share share-docs-874009709507 --email member@example.test --json"} {
		if !strings.Contains(got, want) {
			t.Errorf("calls missing %q:\n%s", want, got)
		}
	}
}

func TestRevokeRemovesExactlyTheGrant(t *testing.T) {
	f := newFixture(t)
	out, code := f.run("revoke", "--ref", "satellite://share-docs-874009709507/grant-42")
	if code != 0 || !strings.Contains(out, `"revoked":true`) {
		t.Fatalf("revoke exit %d: %s", code, out)
	}
	calls, _ := os.ReadFile(filepath.Join(f.root, "calls.log"))
	if !strings.Contains(string(calls), "apps unshare grant-42") {
		t.Errorf("unshare call: %s", calls)
	}
}

func TestOfferRefusesChangedOrUnconfiguredFile(t *testing.T) {
	f := newFixture(t)
	args := f.offerArgs()
	args[8] = "1"
	if out, code := f.run(args...); code == 0 || !strings.Contains(out, "approved file size changed") {
		t.Fatalf("size mismatch exit %d: %s", code, out)
	}
	t.Setenv("SHARE_ROUTE_SATELLITE_URL", "https://elsewhere.example/file")
	// f.run intentionally uses the test's inherited environment before its fixed
	// route configuration, so pass an invalid URL through a direct invocation.
	cmd := exec.Command(bashyBin(t), append([]string{"--bashsharp", f.script}, f.offerArgs()...)...)
	cmd.Env = append(os.Environ(), "BASHY_HINTS=off", "FAKE_DIR="+f.root, "SHARE_ROUTE_SATELLITE_OUTPOST_BIN="+filepath.Join(f.root, "outpost"), "SHARE_ROUTE_SATELLITE_URL=https://elsewhere.example/file")
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "must be the loopback URL") {
		t.Fatalf("non-loopback URL accepted: %s", out)
	}
}
