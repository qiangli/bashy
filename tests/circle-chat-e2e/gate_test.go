package circlechat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const override = "BASHY_CIRCLE_STORAGE_TEST_LOCAL=1"

type caseResult struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

type evidence struct {
	Mode            string            `json:"mode"`
	Result          string            `json:"result"`
	Commits         map[string]string `json:"commits"`
	StorageOverride string            `json:"storage_test_override,omitempty"`
	Bindings        []string          `json:"bindings,omitempty"`
	Cases           []caseResult      `json:"cases"`
}

type gate struct {
	t                         *testing.T
	ctx                       context.Context
	root, bin, scratch, image string
	mode, address, repo       string
	ownerAddress, ownerRepo   string
	bufferRoomDir             string
	sharedRoom                string
	outsiderAdmitted          bool
	owners                    map[string]*owner
	instances                 map[string]matrixSeat
	networks, containers      []string
	evidence                  evidence
}

type owner struct {
	Email, ID, Token, Pairing, Browser             string
	name, home, state, container, control, workdir string
}

type result struct {
	stdout, stderr string
	err            error
}

func capture(cmd *exec.Cmd, stdin io.Reader) result {
	var stdout, stderr bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, &stdout, &stderr
	cmd.WaitDelay = 3 * time.Second
	err := cmd.Run()
	return result{stdout.String(), stderr.String(), err}
}

func (r result) detail() string {
	out := strings.TrimSpace(r.stderr + "\n" + r.stdout)
	if len(out) > 1800 {
		out = out[len(out)-1800:]
	}
	return out
}

func (g *gate) step(name string, fn func(*testing.T)) bool {
	for i := range g.evidence.Cases {
		entry := &g.evidence.Cases[i]
		if entry.Name == name {
			return g.t.Run(name, func(t *testing.T) {
				entry.Status = "fail"
				t.Cleanup(func() {
					if t.Skipped() {
						entry.Status = "skip"
					} else if !t.Failed() {
						entry.Status = "pass"
					}
				})
				fn(t)
			})
		}
	}
	panic("unregistered gate case " + name)
}

func (g *gate) must(t *testing.T, expectation string, r result) string {
	t.Helper()
	if r.err != nil {
		g.fail(t, "%s: %v\n%s", expectation, r.err, r.detail())
	}
	return r.stdout
}

func (g *gate) fail(t *testing.T, format string, args ...any) {
	t.Helper()
	msg := fmt.Sprintf(format, args...)
	for _, o := range g.owners {
		for _, token := range []string{o.Token, o.Pairing, o.Browser} {
			if token != "" {
				msg = strings.ReplaceAll(msg, token, "<fixture-token>")
			}
		}
	}
	for i := range g.evidence.Cases {
		if strings.HasSuffix(t.Name(), "/"+g.evidence.Cases[i].Name) {
			g.evidence.Cases[i].Error = msg
		}
	}
	t.Fatal(msg + "\nReproduce this case with bashy dag --file tests/circle-chat-e2e/dag.md " + target(g.mode))
}

func target(mode string) string {
	switch mode {
	case "native":
		return "native"
	case "vendors":
		return "vendor-smoke"
	default:
		return "test-circle-chat-e2e"
	}
}

func TestGate(t *testing.T) {
	mode := os.Getenv("CIRCLE_CHAT_MODE")
	if mode == "" {
		t.Skip("invoke the circle-chat DAG to run the gate")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("setup: expected a Bashy checkout: %v", err)
	}
	// The DAG invokes go test by package path, which sets cwd to this package.
	ctx, cancel := context.WithTimeout(t.Context(), 16*time.Minute)
	defer cancel()
	scratch := t.TempDir()
	g := &gate{
		t: t, ctx: ctx, root: root, scratch: scratch, bin: filepath.Join(scratch, "bin"), mode: mode,
		image: os.Getenv("CIRCLE_CHAT_IMAGE"), owners: map[string]*owner{},
		evidence: evidence{Mode: mode, Result: "fail", Commits: map[string]string{}},
	}
	names := []string{"build", "setup", "missing_storage_repair", "direct_chat_once_and_reply",
		"shared_meet_once", "failed_send_retry_and_repeat", "recipient_membership_repair",
		"mcp_chat_and_storage", "unseated_sender_refused", "cleanup"}
	names = append(names, "late_joiner_three_accounts_one_room")
	if mode == "native" {
		names = append(names, "google_meet_invite", "remote_work")
	}
	if mode == "vendors" {
		names = []string{"build", "setup", "vendor_smoke", "cleanup"}
	} else {
		for _, cell := range matrixCells() {
			names = append(names, "git_chat_"+cell.name)
			if !cell.mcp {
				names = append(names, "git_meet_"+cell.name)
			}
		}
		names = append(names, "two_host_relay", "buffer_two_owners", "buffer_member_without_outpost")
	}
	for _, name := range names {
		g.evidence.Cases = append(g.evidence.Cases, caseResult{Name: name, Status: "blocked"})
	}
	if mode == "vendors" {
		g.evidence.Bindings = strings.Fields(strings.ReplaceAll(os.Getenv("CIRCLE_CHAT_VENDORS"), ",", " "))
	}
	skipSmoke := mode == "vendors" && len(g.evidence.Bindings) == 0 && os.Getenv("CIRCLE_CHAT_VENDORS") == ""
	path := os.Getenv("CIRCLE_CHAT_EVIDENCE")
	if skipSmoke && path == "" {
		t.Skip("set CIRCLE_CHAT_VENDORS to three bindings to run the vendor smoke")
	}
	if path == "" || !filepath.IsAbs(path) {
		g.fail(t, "evidence: expected CIRCLE_CHAT_EVIDENCE to be a fresh absolute JSON path")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		g.fail(t, "evidence: expected a fresh JSON file: %v", err)
	}
	t.Cleanup(func() {
		if t.Skipped() {
			g.evidence.Result = "skip"
		} else if !t.Failed() {
			g.evidence.Result = "pass"
		}
		out := json.NewEncoder(f)
		out.SetIndent("", "  ")
		err := out.Encode(g.evidence)
		closeErr := f.Close()
		if err != nil || closeErr != nil {
			g.fail(t, "evidence: expected a complete JSON file: encode=%v close=%v", err, closeErr)
		}
	})
	if skipSmoke {
		for i := range g.evidence.Cases {
			g.evidence.Cases[i].Status = "skip"
		}
		t.Skip("set CIRCLE_CHAT_VENDORS to three bindings to run the vendor smoke")
	}
	defer g.step("cleanup", g.cleanup)

	if !g.step("build", g.build) || !g.step("setup", g.setup) {
		return
	}
	if mode == "vendors" {
		g.step("vendor_smoke", g.smoke)
		return
	}
	g.step("two_host_relay", g.twoHostRelay)
	if !g.step("missing_storage_repair", g.storageRepair) {
		return
	}
	g.step("direct_chat_once_and_reply", g.directChat)
	if mode == "native" {
		g.step("google_meet_invite", g.googleMeetInvite)
	}
	g.step("shared_meet_once", g.sharedMeet)
	g.step("failed_send_retry_and_repeat", g.retry)
	for _, cell := range matrixCells() {
		g.step("git_chat_"+cell.name, func(t *testing.T) { g.matrixChat(t, cell) })
		if !cell.mcp {
			g.step("git_meet_"+cell.name, func(t *testing.T) { g.matrixMeet(t, cell) })
		}
	}
	if mode == "native" {
		g.step("remote_work", g.remoteWork)
	}
	g.step("recipient_membership_repair", func(t *testing.T) {
		g.membership(t)
		g.outsiderAdmitted = true
	})
	g.step("mcp_chat_and_storage", g.mcp)
	g.step("buffer_two_owners", g.bufferTwoOwners)
	g.step("buffer_member_without_outpost", g.bufferMemberWithoutOutpost)
	g.step("late_joiner_three_accounts_one_room", g.lateJoiner)
	// The refused envelope stays pending, so run every clean-intake case first.
	g.step("unseated_sender_refused", g.refuseUnseated)
}

func executable(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

func buildEnv() []string {
	return append(os.Environ(), "GOWORK=off", "GOPROXY=off", "GOSUMDB=off",
		"GOTOOLCHAIN=local", "CGO_ENABLED=0", "BASHY_EXE=", "GOFLAGS=", "GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH)
}

func (g *gate) build(t *testing.T) {
	if g.mode != "native" && runtime.GOOS != "linux" {
		g.fail(t, "expected Linux Podman for %s", g.mode)
	}
	if g.mode != "native" && g.image == "" {
		g.fail(t, "expected CIRCLE_CHAT_IMAGE to name a preloaded Podman image")
	}
	if err := os.MkdirAll(filepath.Join(g.bin, "cache", "yoke"), 0755); err != nil {
		g.fail(t, "expected a writable fixture build directory: %v", err)
	}
	for _, repo := range []struct{ name, dir string }{
		{"bashy", g.root}, {"yoke", filepath.Join(g.root, "..", "yoke")},
		{"outpost", filepath.Join(g.root, "..", "outpost")},
	} {
		sha := g.must(t, "expected Git HEAD from "+repo.name, capture(exec.CommandContext(g.ctx, gitBin(), "-C", repo.dir, "rev-parse", "HEAD"), nil))
		g.evidence.Commits[repo.name] = strings.TrimSpace(sha)
	}
	for _, product := range []struct{ dir, name string }{
		{g.root, "bashy"}, {filepath.Join(g.root, "..", "outpost"), "outpost"},
	} {
		cmd := exec.CommandContext(g.ctx, goBin(), "build", "-o", filepath.Join(g.bin, executable(product.name)), "./cmd/"+product.name)
		if product.name == "bashy" && g.mode != "native" {
			cmd = exec.CommandContext(g.ctx, "sh", "scripts/go-product.sh", "build", "-o", filepath.Join(g.bin, "bashy"), "./cmd/bashy")
		}
		cmd.Dir, cmd.Env = product.dir, buildEnv()
		g.must(t, "expected to build "+product.name, capture(cmd, nil))
	}
	// Reuse the contact-card gate's sealed adapter layout. The wrappers see
	// their prebuilt executables and need neither Go nor network in the image.
	verbs := []string{"ask", "chat", "contacts", "group", "inbox", "mb", "meet", "member", "profile"}
	if g.mode == "native" {
		verbs = append(verbs, "sprint", "weave", "llm", "offer", "todo")
	}
	args := []string{"build", "-o", filepath.Join(g.bin, "cache", "yoke") + string(os.PathSeparator)}
	for _, verb := range verbs {
		dir := filepath.Join(g.bin, "yoke", verb)
		if err := os.MkdirAll(dir, 0755); err != nil {
			g.fail(t, "expected to create the %s adapter directory: %v", verb, err)
		}
		src := filepath.Join(g.root, "yoke", verb, verb+".bsh")
		copyFile(t, g, src, filepath.Join(dir, verb+".bsh"), 0644)
		args = append(args, "./"+verb)
	}
	cmd := exec.CommandContext(g.ctx, goBin(), args...)
	cmd.Dir, cmd.Env = filepath.Join(g.root, "yoke"), buildEnv()
	g.must(t, "expected to build the CLI adapters", capture(cmd, nil))
	if g.mode != "vendors" {
		for _, name := range []string{"fix-hub-storage", "fix-recipient-membership"} {
			copyFile(t, g, filepath.Join(g.root, "examples", "circle-storage", name+".bsh"),
				filepath.Join(g.bin, name+".bsh"), 0644)
		}
	}
	self, err := os.Executable()
	if err != nil {
		g.fail(t, "expected to locate the Go control fixture: %v", err)
	}
	copyFile(t, g, self, filepath.Join(g.bin, executable("circle-fixture")), 0755)
}

func copyFile(t *testing.T, g *gate, src, dest string, mode os.FileMode) {
	t.Helper()
	data, err := os.ReadFile(src)
	if err == nil {
		err = os.WriteFile(dest, data, mode)
	}
	if err != nil {
		g.fail(t, "expected to stage %s: %v", filepath.Base(src), err)
	}
}
