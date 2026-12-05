package riversidegate

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/binmgr"
	"github.com/qiangli/yoke/pkg/feed/gitstore"
	"github.com/qiangli/yoke/pkg/fleet/cloudboxfake"
	"github.com/qiangli/yoke/pkg/social"
)

func executable(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}
func gitBin() string { return gitstore.Bin() }
func goBin() string {
	name := "go"
	if runtime.GOOS == "windows" {
		name = "go.exe"
	}
	if root := os.Getenv("GOROOT"); root != "" {
		if p := filepath.Join(root, "bin", name); fileExists(p) {
			return p
		}
	}
	return "go"
}
func fileExists(p string) bool { i, e := os.Stat(p); return e == nil && !i.IsDir() }
func hostBinCache() string { d, e := binmgr.CacheDir(); if e != nil { return "" }; return d }
func buildEnv() []string {
	return append(os.Environ(), "GOWORK=off", "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "CGO_ENABLED=0", "BASHY_EXE=", "GOFLAGS=", "GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH)
}

func seedOwners(t *testing.T) (*cloudboxfake.Fake, map[string]*owner) {
	t.Helper()
	fake := cloudboxfake.New(t)
	owners := make(map[string]*owner)
	for _, side := range []string{"a", "b", "c"} {
		email := side + "@example.invalid"
		id := "p-" + side
		owners[side] = &owner{Email: email, ID: id, Token: fake.AddOwner(email)}
		label := "Fixture " + strings.ToUpper(side)
		fake.SeedProfile(email, social.Profile{
			ID: id, Visibility: social.VisibilityPublic, Cards: map[string]social.Card{
				"public": {DisplayName: label, Emails: []string{email}},
				circle:   {DisplayName: label, Emails: []string{email}},
			},
		})
	}
	return fake, owners
}

func (g *gate) build(t *testing.T) {
	if g.mode != "native" {
		g.fail(t, "expected RIVERSIDE_GATE_MODE=native on this host; manager runs container targets later")
	}
	if err := os.MkdirAll(filepath.Join(g.bin, "cache", "yoke"), 0755); err != nil {
		g.fail(t, "expected a writable fixture build directory: %v", err)
	}
	for _, repo := range []struct{ name, dir string }{
		{"bashy", g.root}, {"yoke", filepath.Join(g.root, "..", "yoke")}, {"outpost", filepath.Join(g.root, "..", "outpost")},
	} {
		sha := g.must(t, "expected Git HEAD from "+repo.name, capture(exec.CommandContext(g.ctx, gitBin(), "-C", repo.dir, "rev-parse", "HEAD"), nil))
		g.evidence.Commits[repo.name] = strings.TrimSpace(sha)
	}
	for _, product := range []struct{ dir, name string }{
		{g.root, "bashy"}, {filepath.Join(g.root, "..", "outpost"), "outpost"},
	} {
		cmd := exec.CommandContext(g.ctx, goBin(), "build", "-o", filepath.Join(g.bin, executable(product.name)), "./cmd/"+product.name)
		cmd.Dir, cmd.Env = product.dir, buildEnv()
		g.must(t, "expected to build "+product.name, capture(cmd, nil))
	}
	verbs := []string{"ask", "chat", "contacts", "inbox", "meet", "member", "profile", "dag"}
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
	for _, name := range []string{"fix-hub-storage", "fix-recipient-membership"} {
		copyFile(t, g, filepath.Join(g.root, "examples", "circle-storage", name+".bsh"), filepath.Join(g.bin, name+".bsh"), 0644)
	}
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

func (g *gate) setup(t *testing.T) {
	// R6b guards when they land: set caps explicitly; on this base they do not yet exist, so leave ready.
	if v := os.Getenv("BASHY_DIRECTOR_MAX_STARTS_PER_ROOM"); v != "" {
		t.Logf("R6b start cap present: %s", v)
	} else {
		t.Log("R6b start cap not yet on base; setting step ready (BASHY_DIRECTOR_MAX_STARTS_PER_ROOM)")
	}
	if v := os.Getenv("BASHY_DIRECTOR_TURN_TIMEOUT"); v != "" {
		t.Logf("R6b wall-time limit present: %s", v)
	} else {
		t.Log("R6b wall-time limit not yet on base; setting step ready (BASHY_DIRECTOR_TURN_TIMEOUT)")
	}
	store := filepath.Join(g.scratch, "storage")
	if err := os.MkdirAll(store, 0755); err != nil {
		g.fail(t, "expected to create a shared volume for the bare Git store: %v", err)
	}
	g.repo = filepath.Join(store, "circle.git")
	g.address = g.repo
	g.git(t, "init", "--bare", "--initial-branch=main", g.repo)
	fake, owners := seedOwners(g.t)
	g.owners = owners
	for _, side := range []string{"a", "b", "c"} {
		g.setupOwner(t, side, fake.URL())
	}
	// Outpost pairing is already staged by setupOwner; keep fake alive for whole gate via g.t cleanup.
	_ = fake
	g.registerRepairs(t)
	// Circle storage must be set before meet open; use the shipped verify/set path.
	g.cli(t, "a", "profile", "storage", "set", circle, "--address", g.address)
	g.cli(t, "a", "profile", "storage", "verify", circle, "--json")
	g.invite(t, "b")
	g.sync(t, "a", "b")
	// Contractor seat has the app from R1 specs: minimal Riverside Bikes starter.
	g.appDir = filepath.Join(g.scratch, "riverside")
	if err := os.MkdirAll(g.appDir, 0755); err != nil {
		g.fail(t, "expected to create riverside app dir: %v", err)
	}
	catSrc, err := os.ReadFile(filepath.Join(g.root, "tests", "riverside-gate-e2e", "testdata", "catalogue.json"))
	if err != nil {
		g.fail(t, "expected testdata catalogue: %v", err)
	}
	if err := os.WriteFile(filepath.Join(g.appDir, "catalogue.json"), catSrc, 0644); err != nil {
		g.fail(t, "expected to stage catalogue: %v", err)
	}
	// spec/features.yaml price-import tbd slot: create minimal spec notice.
	specDir := filepath.Join(g.appDir, "spec")
	if err := os.MkdirAll(specDir, 0755); err != nil {
		g.fail(t, "spec dir: %v", err)
	}
	_ = os.WriteFile(filepath.Join(specDir, "features.yaml"), []byte("features:\n  - name: price-import\n    tbd: true\n"), 0644)
	// Shaping contract with effect cap (required for verify to pass).
	_ = os.WriteFile(filepath.Join(g.appDir, "contract.bsh"), []byte("# Riverside gate shaping contract\n@effects(\"read,write,exec,net\")\n"), 0644)
	_ = os.MkdirAll(filepath.Join(g.appDir, "checks"), 0755)
	_ = os.WriteFile(filepath.Join(g.appDir, "checks", "build.bsh"), []byte("#!/bin/sh\ntest -f catalogue.json\n"), 0755)
	// Initialize git for shaped source (required by shape service).
	g.git(t, "init", "--initial-branch=main", g.appDir)
	g.git(t, "-C", g.appDir, "add", "--", "catalogue.json", "spec/features.yaml", "contract.bsh", "checks/build.bsh")
	g.git(t, "-C", g.appDir, "commit", "-m", "Riverside starter from R1 specs")
	// Register as a shaped app in contractor's fleet (idempotent; ignore if already exists).
	_ = g.verb("b", "app", "add", "riverside", "--type", "shaped", "--source", g.appDir, "--label", "Riverside", "--tip", "gate")
	// Also register in owner's fleet so shape approve as owner finds it.
	_ = g.verb("c", "app", "add", "riverside", "--type", "shaped", "--source", g.appDir, "--label", "Riverside", "--tip", "gate")
}

func (g *gate) setupOwner(t *testing.T, side, base string) {
	t.Helper()
	o := g.owners[side]
	o.name = "owner-" + side
	o.state = filepath.Join(g.scratch, side)
	o.home = o.state
	o.control = base
	dir := filepath.Join(o.state, "config", "matrix")
	if err := os.MkdirAll(dir, 0755); err != nil {
		g.fail(t, "expected to create owner %s's pairing directory: %v", side, err)
	}
	host := "riverside-" + side
	record := map[string]any{"agent_name": host, "portal_url": base, "access_token": o.Token,
		"cloudbox": map[string]string{"host": host, "portal_url": base, "token": o.Token, "owner_email": o.Email}}
	data, err := json.Marshal(record)
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "agent.json"), data, 0600)
	}
	if err != nil {
		g.fail(t, "expected to stage owner %s's pairing: %v", side, err)
	}
}

func (g *gate) registerRepairs(t *testing.T) {
	t.Helper()
	bin := g.bin
	for _, name := range []string{"fix-hub-storage", "fix-recipient-membership"} {
		args := []string{"commands", "add", name,
			"--set", "exec.0=" + filepath.Join(bin, executable("bashy")),
			"--set", "exec.1=--bashsharp",
			"--set", "exec.2=" + filepath.Join(bin, name+".bsh")}
		effects := []string{"read", "write", "exec", "net", "priv"}
		if name == "fix-recipient-membership" {
			effects = append(effects, "send")
		}
		for i, effect := range effects {
			args = append(args, "--set", fmt.Sprintf("effects.%d=%s", i, effect))
		}
		g.cli(t, "a", args...)
	}
}

func (g *gate) invite(t *testing.T, side string) { g.cli(t, "a", "member", "add", g.owners[side].Email, "--circle", circle); g.accept(t, side) }
func (g *gate) accept(t *testing.T, side string) {
	t.Helper()
	type invitation struct {
		ID        string `json:"id"`
		FromEmail string `json:"from_email"`
	}
	type inv struct {
		Invitations []invitation
	}
	raw := g.cli(t, side, "member", "invitations", "--json")
	var got inv
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		g.fail(t, "expected invitations JSON: %v", err)
	}
	for _, in := range got.Invitations {
		if in.FromEmail == g.owners["a"].Email && in.ID != "" {
			g.cli(t, side, "member", "accept", in.ID)
			return
		}
	}
	g.fail(t, "expected owner %s to have an invitation from owner a: %s", side, raw)
}
func (g *gate) sync(t *testing.T, sides ...string) { for _, s := range sides { g.cli(t, s, "contacts", "sync") } }

func systemEnv() []string {
	var env []string
	for _, key := range []string{"PATH", "SystemRoot", "WINDIR", "ComSpec", "PATHEXT", "TMP", "TEMP", "TMPDIR"} {
		if val, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+val)
		}
	}
	return env
}
func gitEnv() []string {
	return []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_COUNT=0", "GIT_TERMINAL_PROMPT=0", "GIT_AUTHOR_NAME=Circle Fixture", "GIT_COMMITTER_NAME=Circle Fixture", "GIT_AUTHOR_EMAIL=git@example.invalid", "GIT_COMMITTER_EMAIL=git@example.invalid"}
}
func (g *gate) git(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(g.ctx, gitBin(), args...)
	cmd.Env = append(append(systemEnv(), gitEnv()...), "HOME="+g.scratch, "USERPROFILE="+g.scratch, "GIT_CONFIG_GLOBAL="+filepath.Join(g.scratch, "gitconfig"))
	return g.must(t, "expected fixture Git "+args[0]+" to succeed", capture(cmd, nil))
}
func (g *gate) command(ctx context.Context, side string, stdin bool, extra []string, args ...string) *exec.Cmd {
	o := g.owners[side]
	bin := g.bin
	path := os.Getenv("PATH")
	env := append(gitEnv(), override, "PATH="+bin+string(os.PathListSeparator)+path,
		"HOME="+o.home, "USERPROFILE="+o.home, "APPDATA="+filepath.Join(o.home, "config"),
		"LOCALAPPDATA="+filepath.Join(o.home, "cache"), "XDG_CONFIG_HOME="+filepath.Join(o.home, "config"),
		"XDG_CACHE_HOME="+filepath.Join(o.home, "cache"),
		"USER="+o.name, "LOGNAME="+o.name, "USERNAME="+o.name, "BASHY_HOME="+filepath.Join(o.home, "bashy"),
		"BASHY_FLEET_DIR="+filepath.Join(o.home, "fleet"), "BASHY_ASK_DIR="+filepath.Join(o.home, "ask"),
		"BASHY_ADAPTERS_ROOT="+bin, "BASHY_ADAPTER_CACHE="+filepath.Join(bin, "cache"),
		"BASHY_CLOUDBOX_URL="+o.control, "BASHY_FLEET_TOKEN="+o.Token,
		"BASHY_OFFLINE=1", "BASHY_FORCE_AGENT_SHELL=0", "BASHY_HINTS=off", "BASHY_ASK_NO_SOCKET=1",
		"GIT_CONFIG_GLOBAL="+filepath.Join(o.home, "gitconfig"), "BASHY_FLEET_SEEDS=off")
	if cache := hostBinCache(); cache != "" {
		env = append(env, "BASHY_BIN_CACHE="+cache)
	}
	// R6b setting step ready: pass through caps if present.
	if v := os.Getenv("BASHY_DIRECTOR_MAX_STARTS_PER_ROOM"); v != "" {
		env = append(env, "BASHY_DIRECTOR_MAX_STARTS_PER_ROOM="+v)
	}
	if v := os.Getenv("BASHY_DIRECTOR_TURN_TIMEOUT"); v != "" {
		env = append(env, "BASHY_DIRECTOR_TURN_TIMEOUT="+v)
	}
	env = append(env, extra...)
	bashy := filepath.Join(bin, executable("bashy"))
	cmd := exec.CommandContext(ctx, bashy, args...)
	cmd.Env, cmd.Dir = append(systemEnv(), env...), o.state
	return cmd
}
func (g *gate) ownerEnv(t *testing.T, side string) []string {
	t.Helper()
	o := g.owners[side]
	bin := g.bin
	path := os.Getenv("PATH")
	env := append(gitEnv(), override, "PATH="+bin+string(os.PathListSeparator)+path,
		"HOME="+o.home, "USERPROFILE="+o.home, "APPDATA="+filepath.Join(o.home, "config"),
		"LOCALAPPDATA="+filepath.Join(o.home, "cache"), "XDG_CONFIG_HOME="+filepath.Join(o.home, "config"),
		"XDG_CACHE_HOME="+filepath.Join(o.home, "cache"),
		"USER="+o.name, "LOGNAME="+o.name, "USERNAME="+o.name, "BASHY_HOME="+filepath.Join(o.home, "bashy"),
		"BASHY_FLEET_DIR="+filepath.Join(o.home, "fleet"), "BASHY_ASK_DIR="+filepath.Join(o.home, "ask"),
		"BASHY_ADAPTERS_ROOT="+bin, "BASHY_ADAPTER_CACHE="+filepath.Join(bin, "cache"),
		"BASHY_CLOUDBOX_URL="+o.control, "BASHY_FLEET_TOKEN="+o.Token,
		"BASHY_OFFLINE=1", "BASHY_FORCE_AGENT_SHELL=0", "BASHY_HINTS=off", "BASHY_ASK_NO_SOCKET=1",
		"GIT_CONFIG_GLOBAL="+filepath.Join(o.home, "gitconfig"), "BASHY_FLEET_SEEDS=off",
		"BASHY_PRINCIPAL="+o.Email)
	if cache := hostBinCache(); cache != "" {
		env = append(env, "BASHY_BIN_CACHE="+cache)
	}
	return env
}
func (g *gate) verb(side string, args ...string) result {
	ctx, cancel := context.WithTimeout(g.ctx, 70*time.Second)
	defer cancel()
	return capture(g.command(ctx, side, false, nil, args...), nil)
}
func (g *gate) cli(t *testing.T, side string, args ...string) string {
	t.Helper()
	label := strings.Join(args[:min(2, len(args))], " ")
	return g.must(t, "expected owner "+side+"'s bashy "+label+" to succeed", g.verb(side, args...))
}
func (g *gate) cleanup(t *testing.T, getHits func() int) {
	// Fake control plane is tied to g.t and closed at test end; nothing to clean.
	t.Logf("gate cleanup: model hits=%d, scratch=%s", getHits(), g.scratch)
}
func decode[T any](t *testing.T, g *gate, expectation, raw string) T {
	t.Helper()
	var got T
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		g.fail(t, "expected %s as JSON: %v", expectation, err)
	}
	return got
}
func min(a, b int) int { if a < b { return a }; return b }

var roomIDLine = func() string { return "id" }

func (g *gate) openBoard(t *testing.T, local string, remote ...string) string {
	t.Helper()
	args := []string{"meet", "open", "--board", "--shared", "--circle", circle, "--topic", "Riverside gate board"}
	if local != "" {
		args = append(args, "--participant", local)
	}
	for _, seat := range remote {
		args = append(args, "--participant", seat)
	}
	out := g.cli(t, "a", args...)
	// Parse room ID from output like circle-chat-e2e.
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "id") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				return fields[1]
			}
		}
	}
	g.fail(t, "expected meet open to announce the new shared room ID: %s", out)
	return ""
}
func (g *gate) boardHistory(t *testing.T, side, room string) string {
	t.Helper()
	// Intake then observe.
	_ = g.verb(side, "inbox", "--peek")
	out := g.cli(t, side, "meet", "observe", room, "--follow=false", "--json")
	return out
}
