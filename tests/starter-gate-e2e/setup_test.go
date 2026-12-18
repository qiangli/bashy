package startergate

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
func gitBin(t *testing.T) string {
	t.Helper()
	p, err := gateGitPath()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func gateGitPath() (string, error) {
	// Keep the product's resolver, but never exec its bare-name fallback.
	p := gitstore.Bin()
	if !filepath.IsAbs(p) {
		fix := "provide the platform Git in the gate image or host, verify it with bashy git-scm --version, then rerun the gate"
		if runtime.GOOS == "windows" {
			fix = "provision Git with bashy git-scm --version, then rerun the gate"
		}
		return "", fmt.Errorf("gate has no resolved Git executable: gitstore.Bin returned %q; %s", p, fix)
	}
	return p, nil
}
func hostBinCache() string {
	d, e := binmgr.CacheDir()
	if e != nil {
		return ""
	}
	return d
}

func seedOwners(t *testing.T) (*cloudboxfake.Fake, map[string]*owner) {
	t.Helper()
	fake := cloudboxfake.New(t)
	owners := make(map[string]*owner)
	for _, side := range []string{"a", "b", "c"} {
		owners[side] = seedOwner(fake, side)
	}
	return fake, owners
}

func seedOwner(fake *cloudboxfake.Fake, side string) *owner {
	email := side + "@example.invalid"
	id := "p-" + side
	o := &owner{Email: email, ID: id, Token: fake.AddOwner(email)}
	label := "Fixture " + strings.ToUpper(side)
	fake.SeedProfile(email, social.Profile{
		ID: id, Visibility: social.VisibilityPublic, Cards: map[string]social.Card{
			"public": {DisplayName: label, Emails: []string{email}},
			circle:   {DisplayName: label, Emails: []string{email}},
		},
	})
	return o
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
	store := filepath.Join(g.scratch, "storage")
	if err := os.MkdirAll(store, 0755); err != nil {
		g.fail(t, "expected to create a shared volume for the bare Git store: %v", err)
	}
	g.repo = filepath.Join(store, "circle.git")
	g.address = g.repo
	g.git(t, "init", "--bare", "--initial-branch=main", g.repo)
	fake, owners := seedOwners(g.t)
	g.owners = owners
	if g.recipeName == "visitor-aoc" {
		g.owners["v"] = &owner{Email: "visitor@example.invalid", ID: "p-visitor", Token: fake.AddOwner("visitor@example.invalid")}
		g.setupOwner(t, "v", fake.URL())
	}
	if g.pack != nil {
		if _, ok := g.row["admin"]; !ok {
			g.owners["a"] = g.owners["c"]
		}
		if _, ok := g.row["contractor"]; !ok {
			g.owners["b"] = g.owners["c"]
		}
	}
	seen := map[*owner]bool{}
	sides := []string{"a", "b", "c"}
	if g.pack != nil {
		sides = []string{"c", "a", "b"}
	}
	for _, side := range sides {
		if seen[g.owners[side]] {
			continue
		}
		seen[g.owners[side]] = true
		g.setupOwner(t, side, fake.URL())
	}
	// Outpost pairing is already staged by setupOwner; keep fake alive for whole gate via g.t cleanup.
	_ = fake
	g.registerRepairs(t)
	// Circle storage must be set before meet open; use the shipped verify/set path.
	g.cli(t, "a", "profile", "storage", "set", circle, "--address", g.address)
	g.cli(t, "a", "profile", "storage", "verify", circle, "--json")
	seen = map[*owner]bool{g.owners["a"]: true}
	for _, side := range []string{"b", "c"} {
		if !seen[g.owners[side]] {
			g.invite(t, side)
			seen[g.owners[side]] = true
		}
	}
	g.sync(t, "a", "b", "c")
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
	host := "starter-" + side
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

func (g *gate) invite(t *testing.T, side string) {
	g.cli(t, "a", "member", "add", g.owners[side].Email, "--circle", circle)
	g.accept(t, side)
}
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
func (g *gate) sync(t *testing.T, sides ...string) {
	for _, s := range sides {
		g.cli(t, s, "contacts", "sync")
	}
}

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
	cmd := exec.CommandContext(g.ctx, gitBin(t), args...)
	cmd.Env = append(append(systemEnv(), gitEnv()...), "HOME="+g.scratch, "USERPROFILE="+g.scratch, "GIT_CONFIG_GLOBAL="+filepath.Join(g.scratch, "gitconfig"))
	return g.must(t, "expected fixture Git "+args[0]+" to succeed", capture(cmd, nil))
}
func (g *gate) sourceGit(t *testing.T, dir string, args ...string) string {
	// The seated gate mounts root-owned source under an unprivileged account.
	// Trust this checkout for the read, while fixture repositories keep the
	// hermetic gitEnv defaults.
	return g.git(t, append([]string{"-c", "safe.directory=" + dir, "-C", dir}, args...)...)
}
func (g *gate) command(ctx context.Context, side string, extra []string, args ...string) *exec.Cmd {
	o := g.owners[side]
	if g.pack != nil {
		g.recordAction(side, args)
	}
	bin := g.bin
	fleetRoot := filepath.Join(o.home, "fleet")
	if g.soloRecipe() || (g.recipeName == "visitor-aoc" && side == "c") {
		// BashyDelegate deliberately drops BASHY_FLEET_DIR; use the default
		// seat-local catalog so the child resolves the same stand-in binding.
		fleetRoot = filepath.Join(o.home, ".config", "bashy")
	}
	path := os.Getenv("PATH")
	env := append(gitEnv(), override, "PATH="+bin+string(os.PathListSeparator)+path,
		"HOME="+o.home, "USERPROFILE="+o.home, "APPDATA="+filepath.Join(o.home, "config"),
		"LOCALAPPDATA="+filepath.Join(o.home, "cache"), "XDG_CONFIG_HOME="+filepath.Join(o.home, "config"),
		"XDG_CACHE_HOME="+filepath.Join(o.home, "cache"),
		"USER="+o.name, "LOGNAME="+o.name, "USERNAME="+o.name, "BASHY_HOME="+filepath.Join(o.home, "bashy"),
		"BASHY_FLEET_DIR="+fleetRoot, "BASHY_ASK_DIR="+filepath.Join(o.home, ".bashy", "ask"),
		"BASHY_ADAPTERS_ROOT="+bin, "BASHY_ADAPTER_CACHE="+filepath.Join(bin, "cache"),
		"BASHY_CLOUDBOX_URL="+o.control, "BASHY_FLEET_TOKEN="+o.Token,
		"BASHY_OFFLINE=1", "BASHY_FORCE_AGENT_SHELL=0", "BASHY_HINTS=off", "BASHY_ASK_NO_SOCKET=1",
		"GIT_CONFIG_GLOBAL="+filepath.Join(o.home, "gitconfig"), "BASHY_FLEET_SEEDS=roster")
	env = append(env, "OPENAI_BASE_URL="+g.model.URL+"/v1", "OPENAI_API_KEY=fixture", "GENIE_EXTERNAL_MODEL=fixture", "GENIE_MODEL_ID=fixture", "GENIE_EXTERNAL_CONTEXT=32768", "GENIE_TOOLCHAINS=none")
	if g.pack != nil {
		role := map[string]string{"a": "admin", "b": "contractor", "c": "owner"}[side]
		seat, ok := g.row[role]
		if !ok {
			seat = g.row["owner"]
		}
		env = append(env, "GENIE_MODEL_ID="+seat.Model)
	}
	if g.mode == "seated" {
		env = append(env, "BASHY_HOST_ID=starter-gate-container")
	}
	if cache := hostBinCache(); cache != "" {
		env = append(env, "BASHY_BIN_CACHE="+cache)
	}
	env = append(env, extra...)
	bashy := filepath.Join(bin, executable("bashy"))
	cmd := exec.CommandContext(ctx, bashy, args...)
	cmd.Env, cmd.Dir = append(systemEnv(), env...), o.state
	return cmd
}
func (g *gate) verb(side string, args ...string) result {
	ctx, cancel := context.WithTimeout(g.ctx, 70*time.Second)
	defer cancel()
	return capture(g.command(ctx, side, nil, args...), nil)
}
func (g *gate) cli(t *testing.T, side string, args ...string) string {
	t.Helper()
	label := strings.Join(args[:min(2, len(args))], " ")
	return g.must(t, "expected owner "+side+"'s bashy "+label+" to succeed", g.verb(side, args...))
}
func (g *gate) openBoard(t *testing.T, local string, remote ...string) string {
	t.Helper()
	args := []string{"meet", "open", "--board", "--shared", "--circle", circle, "--topic", "Starter gate board"}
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
