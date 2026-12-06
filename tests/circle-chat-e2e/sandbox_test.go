package circlechat

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/fleet/cloudboxfake"
	"github.com/qiangli/yoke/pkg/social"
)

const circle = "team"
const controlPort = "18080"

// Like contact-card-e2e, use cloudboxfake for both profile cards and the
// invitation lifecycle. Circle Git chat uses no peer-ticket or circuit relay.
func seedControl(t *testing.T, secondOutpost bool) (*cloudboxfake.Fake, map[string]*owner) {
	t.Helper()
	fake := cloudboxfake.New(t)
	owners := make(map[string]*owner)
	for _, side := range []string{"a", "b", "c", "outsider"} {
		if secondOutpost && side == "c" {
			owners[side] = &owner{Email: owners["b"].Email, ID: owners["b"].ID, Token: owners["b"].Token}
			continue
		}
		profile := side
		if side == "outsider" {
			if !secondOutpost {
				continue
			}
			profile = "c"
		}
		email, id := profile+"@example.invalid", "p-"+profile
		owners[side] = &owner{Email: email, ID: id, Token: fake.AddOwner(email)}
		label := "Fixture " + strings.ToUpper(profile)
		fake.SeedProfile(email, social.Profile{
			ID: id, Visibility: social.VisibilityPublic, Cards: map[string]social.Card{
				"public": {DisplayName: label, Emails: []string{email}},
				circle:   {DisplayName: label, Emails: []string{email}},
			},
		})
	}
	return fake, owners
}

func TestServeCircleControl(t *testing.T) {
	mode := os.Getenv("CIRCLE_CHAT_CONTROL")
	if mode == "" {
		t.Skip("control container entry point")
	}
	fake, owners := seedControl(t, true)
	pairOutposts(t, fake, owners)
	server := &http.Server{Addr: ":" + controlPort, Handler: controlHandler(t, fake, owners), ReadHeaderTimeout: 5 * time.Second}
	t.Fatalf("setup: expected the control plane to keep serving: %v", server.ListenAndServe())
}

func pairOutposts(t *testing.T, fake *cloudboxfake.Fake, owners map[string]*owner) {
	t.Helper()
	for _, side := range []string{"a", "b", "c"} {
		owners[side].Pairing = fake.PairHost(t, owners[side].Token, outpostName(side))
	}
}

func outpostName(side string) string { return "circle-" + side }

func controlHandler(t *testing.T, fake *cloudboxfake.Fake, owners map[string]*owner) http.Handler {
	t.Helper()
	base, err := url.Parse(fake.URL())
	if err != nil {
		t.Fatalf("setup: expected a fake control plane URL: %v", err)
	}
	mux := http.NewServeMux()
	proxy := httputil.NewSingleHostReverseProxy(base)
	var buffer atomic.Bool
	owners["outsider"].Browser = fake.AddOwnerSession(owners["outsider"].Email)
	mux.HandleFunc("POST /fixture/buffer/{mode}", func(w http.ResponseWriter, r *http.Request) {
		on := r.PathValue("mode") == "on"
		if on {
			fake.EnableChatBuffer()
		}
		buffer.Store(on)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/api/v1/chat/circles/", func(w http.ResponseWriter, r *http.Request) {
		if !buffer.Load() {
			http.NotFound(w, r)
			return
		}
		proxy.ServeHTTP(w, r)
	})
	mux.Handle("/", proxy)
	mux.HandleFunc("GET /fixture", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(owners); err != nil {
			t.Errorf("setup: expected to publish fixture identities: %v", err)
		}
	})
	registerRelayFixture(mux, owners["b"].Token)
	return mux
}

func (g *gate) pod(ctx context.Context, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, "podman", args...)
}

func (g *gate) setup(t *testing.T) {
	store := filepath.Join(g.scratch, "storage")
	if err := os.MkdirAll(store, 0755); err != nil {
		g.fail(t, "expected to create a shared volume for the bare Git store: %v", err)
	}
	g.repo = filepath.Join(store, "circle.git")
	g.address = g.repo
	// The owner-only store has a different admission policy from the team
	// store. Sharing a repository between those scopes rejects team posts
	// as cross-account writes to an owned outpost store.
	g.ownerRepo = filepath.Join(store, "owned", "circle.git")
	g.ownerAddress = g.ownerRepo
	if g.mode != "vendors" {
		if err := os.MkdirAll(filepath.Dir(g.ownerRepo), 0755); err != nil {
			g.fail(t, "expected to stage the owned-outpost Git store: %v", err)
		}
		g.git(t, "init", "--bare", "--initial-branch=main", g.ownerRepo)
	}
	g.git(t, "init", "--bare", "--initial-branch=main", g.repo)

	if g.mode == "native" {
		// The fake control plane must outlive this step: started on the
		// step's own *testing.T it is closed when "setup" returns, and every
		// later case finds the connection refused.
		fake, owners := seedControl(g.t, true)
		pairOutposts(t, fake, owners)
		control := httptest.NewServer(controlHandler(t, fake, owners))
		g.t.Cleanup(control.Close)
		g.owners = owners
		for _, side := range []string{"a", "b", "c", "outsider"} {
			g.setupOwner(t, side, "", control.URL)
		}
	} else {
		g.address = "/storage/circle.git"
		g.ownerAddress = "/storage/owned/circle.git"
		g.sandbox(t, store)
	}
	if g.mode != "vendors" {
		g.registerRepairs(t)
	}
	g.invite(t, "b")
	g.sync(t, "a", "b")
	if g.mode == "vendors" {
		g.sync(t, "c")
	}
}

// Register the two shipped defaults in the disposable owner's command
// registry, using the same exec and effect fields as bashy-defaults.
func (g *gate) registerRepairs(t *testing.T) {
	t.Helper()
	bin := g.bin
	if g.mode != "native" {
		bin = "/fixture"
	}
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

func (g *gate) sandbox(t *testing.T, store string) {
	prefix := "circle-chat-" + filepath.Base(filepath.Dir(g.scratch))
	for _, side := range []string{"a", "b"} {
		network := prefix + "-" + side
		g.must(t, "expected to create an internal network for owner "+side, capture(g.pod(g.ctx,
			"network", "create", "--internal", network), nil))
		g.networks = append(g.networks, network)
	}
	control := prefix + "-control"
	g.startContainer(t, control, []string{
		"--cap-drop=all", "--network", g.networks[0], "--network", g.networks[1],
		"--env", "CIRCLE_CHAT_CONTROL=" + g.mode, "--volume", store + ":/storage:z",
	}, "/fixture/circle-fixture", "-test.run=^TestServeCircleControl$")
	var bases []string
	for _, network := range g.networks {
		pattern := fmt.Sprintf(`{{(index .NetworkSettings.Networks %q).IPAddress}}`, network)
		ip := strings.TrimSpace(g.must(t, "expected the control fixture address on "+network,
			capture(g.pod(g.ctx, "inspect", "--format", pattern, control), nil)))
		if net.ParseIP(ip) == nil {
			g.fail(t, "expected a control-plane IP on %s, got %q", network, ip)
		}
		bases = append(bases, "http://"+net.JoinHostPort(ip, controlPort))
	}
	for i, side := range []string{"a", "b", "c"} {
		index := min(i, 1)
		name := prefix + "-" + side
		opts := []string{"--network", g.networks[index], "--volume", store + ":/storage:z"}
		opts = append(opts, g.stateMount(t, side, "/state")...)
		if side == "b" {
			opts = append(opts, g.stateMount(t, "outsider", "/extra")...)
		}
		g.startContainer(t, name, opts, "/bin/sleep", "3600")
	}
	// Both network paths must actually reach the one control fixture.
	var fixtures [2]map[string]*owner
	for i, side := range []string{"a", "b"} {
		name := prefix + "-" + side
		ctx, cancel := context.WithTimeout(g.ctx, 30*time.Second)
		for {
			probe := capture(g.pod(ctx, "exec", name, "curl", "--fail", "--silent", "--show-error", "--max-time", "2", bases[i]+"/fixture"), nil)
			if probe.err == nil && json.Unmarshal([]byte(probe.stdout), &fixtures[i]) == nil && len(fixtures[i]) == 4 {
				break
			}
			select {
			case <-ctx.Done():
				cancel()
				g.fail(t, "expected owner %s to reach the fake control plane: %s", side, probe.detail())
			case <-time.After(200 * time.Millisecond):
			}
		}
		cancel()
	}
	g.owners = fixtures[0]
	for i, side := range []string{"a", "b", "c", "outsider"} {
		o, other := g.owners[side], fixtures[1][side]
		if o == nil || other == nil || *o != *other || o.Token == "" {
			g.fail(t, "expected identical fake owner %s on both networks", side)
		}
		index := min(i, 1)
		container := prefix + "-" + side
		if side == "outsider" {
			container = prefix + "-b"
		}
		g.setupOwner(t, side, container, bases[index])
	}
}

func (g *gate) stateMount(t *testing.T, side, path string) []string {
	t.Helper()
	dir := filepath.Join(g.scratch, side)
	if err := os.MkdirAll(dir, 0755); err != nil {
		g.fail(t, "expected to create owner %s's state directory: %v", side, err)
	}
	flags := []string{"--volume", dir + ":" + path + ":Z"}
	if path == "/state" {
		var id [16]byte
		rand.Read(id[:])
		hostID := filepath.Join(dir, "machine-id")
		if err := os.WriteFile(hostID, []byte(hex.EncodeToString(id[:])+"\n"), 0644); err != nil {
			g.fail(t, "expected to stage owner %s's machine identity: %v", side, err)
		}
		flags = append(flags, "--volume", hostID+":/etc/machine-id:ro,Z")
	}
	return flags
}

func (g *gate) startContainer(t *testing.T, name string, options []string, program string, args ...string) {
	t.Helper()
	flags := []string{"run", "--detach", "--pull=never", "--user", "0", "--name", name, "--volume", g.bin + ":/fixture:ro,z"}
	flags = append(flags, options...)
	flags = append(flags, "--entrypoint", program, g.image)
	g.containers = append(g.containers, name)
	g.must(t, "expected to start sandbox "+name, capture(g.pod(g.ctx, append(flags, args...)...), nil))
}

func (g *gate) setupOwner(t *testing.T, side, container, base string) {
	t.Helper()
	o := g.owners[side]
	o.name, o.container, o.control = "owner-"+side, container, base
	o.state = filepath.Join(g.scratch, side)
	o.home = o.state
	if container != "" {
		o.home = "/state"
		if side == "outsider" {
			o.home = "/extra"
		}
	}
	dir := filepath.Join(o.state, "config", "matrix")
	if err := os.MkdirAll(dir, 0755); err != nil {
		g.fail(t, "expected to create owner %s's pairing directory: %v", side, err)
	}
	// Match the contact-card gate's fake Outpost pairing. It supplies a
	// distinct host name for room seats and the public social API identity.
	host := outpostName(side)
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

func systemEnv() []string {
	// Whitelist process plumbing. Git, Bashy, and vendors see disposable
	// homes and none of the gate operator's API keys or agent identity.
	var env []string
	for _, key := range []string{"PATH", "SystemRoot", "WINDIR", "ComSpec", "PATHEXT", "TMP", "TEMP", "TMPDIR"} {
		if val, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+val)
		}
	}
	return env
}

func gitEnv() []string {
	return []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_COUNT=0",
		"GIT_TERMINAL_PROMPT=0", "GIT_AUTHOR_NAME=Circle Fixture", "GIT_COMMITTER_NAME=Circle Fixture",
		"GIT_AUTHOR_EMAIL=git@example.invalid", "GIT_COMMITTER_EMAIL=git@example.invalid"}
}

func (g *gate) git(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(g.ctx, gitBin(), args...)
	cmd.Env = append(append(systemEnv(), gitEnv()...), "HOME="+g.scratch, "USERPROFILE="+g.scratch,
		"GIT_CONFIG_GLOBAL="+filepath.Join(g.scratch, "gitconfig"))
	return g.must(t, "expected fixture Git "+args[0]+" to succeed", capture(cmd, nil))
}

func (g *gate) command(ctx context.Context, side string, stdin bool, extra []string, args ...string) *exec.Cmd {
	o := g.owners[side]
	bin := g.bin
	if o.container != "" {
		bin = "/fixture"
	}
	path := os.Getenv("PATH")
	if o.container != "" {
		path = "/usr/local/bin:/usr/bin:/bin"
	}
	env := append(gitEnv(), override, "PATH="+bin+string(os.PathListSeparator)+path,
		"HOME="+o.home, "USERPROFILE="+o.home, "APPDATA="+filepath.Join(o.home, "config"),
		"LOCALAPPDATA="+filepath.Join(o.home, "cache"), "XDG_CONFIG_HOME="+filepath.Join(o.home, "config"),
		"XDG_CACHE_HOME="+filepath.Join(o.home, "cache"),
		"USER="+o.name, "LOGNAME="+o.name, "USERNAME="+o.name, "BASHY_HOME="+filepath.Join(o.home, "bashy"),
		"BASHY_FLEET_DIR="+filepath.Join(o.home, "fleet"), "BASHY_ASK_DIR="+filepath.Join(o.home, "ask"),
		"BASHY_ADAPTERS_ROOT="+bin, "BASHY_ADAPTER_CACHE="+filepath.Join(bin, "cache"),
		"BASHY_CLOUDBOX_URL="+o.control, "BASHY_FLEET_TOKEN="+o.Token,
		"BASHY_OFFLINE=1", "BASHY_FORCE_AGENT_SHELL=0", "BASHY_HINTS=off", "BASHY_ASK_NO_SOCKET=1",
		"GIT_CONFIG_GLOBAL="+filepath.Join(o.home, "gitconfig"))
	if g.mode != "vendors" {
		env = append(env, "BASHY_FLEET_SEEDS=off")
	}
	if o.container == "" {
		// A native owner has a fresh home, which would hide the cache where
		// bashy keeps the tools it provisions (MinGit on Windows) while the
		// run is offline. Share that cache: it holds tools, not state.
		if cache := hostBinCache(); cache != "" {
			env = append(env, "BASHY_BIN_CACHE="+cache)
		}
	}
	if g.bufferRoomDir != "" {
		env = append(env, "BASHY_MEET_DIR="+filepath.Join(o.home, g.bufferRoomDir))
	}
	env = append(env, extra...)
	bashy := filepath.Join(bin, executable("bashy"))
	workdir := o.workdir
	if workdir == "" {
		workdir = o.home
	}
	if o.container != "" {
		flags := []string{"exec", "--workdir", workdir}
		if stdin {
			flags = append(flags, "--interactive")
		}
		for _, entry := range env {
			flags = append(flags, "--env", entry)
		}
		flags = append(flags, o.container, bashy)
		return g.pod(ctx, append(flags, args...)...)
	}
	cmd := exec.CommandContext(ctx, bashy, args...)
	cmd.Env, cmd.Dir = append(systemEnv(), env...), workdir
	return cmd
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

func (g *gate) cleanup(t *testing.T) {
	for i := len(g.containers) - 1; i >= 0; i-- {
		g.cleanPod(t, "rm", "--force", "--ignore", "--time", "0", g.containers[i])
	}
	for i := len(g.networks) - 1; i >= 0; i-- {
		g.cleanPod(t, "network", "rm", g.networks[i])
	}
}

func (g *gate) cleanPod(t *testing.T, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r := capture(g.pod(ctx, args...), nil)
	if r.err != nil {
		t.Errorf("expected to clean up %s: %v: %s", args[len(args)-1], r.err, r.detail())
	}
}

func decode[T any](t *testing.T, g *gate, expectation, raw string) T {
	t.Helper()
	var got T
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		g.fail(t, "expected %s as JSON: %v", expectation, err)
	}
	return got
}
