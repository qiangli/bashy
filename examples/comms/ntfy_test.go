// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package comms_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

var (
	buildOnce sync.Once
	buildBin  string
	buildErr  error
	buildDir  string
)

func TestMain(m *testing.M) {
	base := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	if strings.HasPrefix(base, "fake-bashy") {
		os.Exit(fakeBashyMain(os.Args[1:]))
	}

	var err error
	buildDir, err = os.MkdirTemp("", "comms-ntfy-*")
	if err != nil {
		panic(err)
	}
	code := m.Run()
	_ = os.RemoveAll(buildDir)
	os.Exit(code)
}

// fakeBashyMain stands in for `bashy secret` and `bashy meet dm` on Linux,
// macOS, and Windows without requiring POSIX /bin/sh fixtures or LLM calls.
func fakeBashyMain(args []string) int {
	logPath := os.Getenv("FAKE_BASHY_LOG")
	appendLog := func(entry map[string]any) {
		if logPath == "" {
			return
		}
		b, _ := json.Marshal(entry)
		f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return
		}
		_, _ = f.Write(append(b, '\n'))
		_ = f.Close()
	}

	if len(args) == 0 {
		return 2
	}
	switch args[0] {
	case "secret":
		if len(args) < 2 {
			return 2
		}
		switch args[1] {
		case "gen":
			fmt.Println("fakesecretseed123456")
			return 0
		case "list":
			raw := os.Getenv("FAKE_VAULT_SECRETS")
			for _, item := range strings.Split(raw, ",") {
				if k, _, ok := strings.Cut(strings.TrimSpace(item), "="); ok && k != "" {
					fmt.Println(k)
				}
			}
			return 0
		case "exec":
			// secret exec NAME=ENVVAR -- cmd args...
			sep := slices.Index(args, "--")
			if sep < 2 || sep+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "fake secret exec: missing -- command")
				return 2
			}
			vault := map[string]string{}
			for _, item := range strings.Split(os.Getenv("FAKE_VAULT_SECRETS"), ",") {
				if k, v, ok := strings.Cut(strings.TrimSpace(item), "="); ok && k != "" {
					vault[k] = v
				}
			}
			env := os.Environ()
			for _, binding := range args[2:sep] {
				if strings.HasPrefix(binding, "-") {
					continue
				}
				name, envVar, ok := strings.Cut(binding, "=")
				if !ok {
					envVar = strings.NewReplacer("/", "_", "-", "_").Replace(strings.ToUpper(name))
				}
				val, exists := vault[name]
				if !exists {
					fmt.Fprintf(os.Stderr, "secret %q not found\n", name)
					return 1
				}
				env = append(env, envVar+"="+val)
			}
			appendLog(map[string]any{"cmd": "secret exec", "bindings": args[2:sep]})
			child := exec.Command(args[sep+1], args[sep+2:]...)
			child.Env = env
			child.Stdin = os.Stdin
			child.Stdout = os.Stdout
			child.Stderr = os.Stderr
			if err := child.Run(); err != nil {
				if ee, ok := err.(*exec.ExitError); ok {
					return ee.ExitCode()
				}
				return 1
			}
			return 0
		}
	case "meet":
		if len(args) >= 2 && args[1] == "dm" {
			return fakeMeetDM(args[2:], appendLog)
		}
	}
	fmt.Fprintf(os.Stderr, "fake-bashy: unsupported args %v\n", args)
	return 2
}

func fakeMeetDM(args []string, appendLog func(map[string]any)) int {
	var agent, channel, sender string
	var restText []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--channel":
			if i+1 < len(args) {
				channel = args[i+1]
				i++
			}
		case "--sender":
			if i+1 < len(args) {
				sender = args[i+1]
				i++
			}
		default:
			if strings.HasPrefix(args[i], "--channel=") {
				channel = strings.TrimPrefix(args[i], "--channel=")
			} else if strings.HasPrefix(args[i], "--sender=") {
				sender = strings.TrimPrefix(args[i], "--sender=")
			} else if agent == "" && len(restText) == 0 {
				agent = args[i]
			} else {
				restText = append(restText, args[i])
			}
		}
	}

	var text, thread string
	if len(restText) > 0 {
		text = strings.Join(restText, " ")
	} else {
		raw, _ := io.ReadAll(os.Stdin)
		var in struct {
			Text   string `json:"text"`
			Thread string `json:"thread"`
		}
		if err := json.Unmarshal(bytes.TrimSpace(raw), &in); err != nil || strings.TrimSpace(in.Text) == "" {
			fmt.Fprintln(os.Stderr, "meet: dm stdin JSON has no text")
			return 1
		}
		text = strings.TrimSpace(in.Text)
		thread = in.Thread
	}

	// FAKE_PAIRING format: "sender1:ask+control+approve;sender2:ask;denied-user:DENIED"
	var paired bool
	var denied bool
	var scopes []string
	for _, entry := range strings.Split(os.Getenv("FAKE_PAIRING"), ";") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		who, sc, ok := strings.Cut(entry, ":")
		if !ok || who != sender {
			continue
		}
		if sc == "DENIED" {
			denied = true
		} else {
			paired = true
			scopes = strings.Split(sc, "+")
		}
	}

	appendLog(map[string]any{
		"cmd":     "meet dm",
		"agent":   agent,
		"channel": channel,
		"sender":  sender,
		"thread":  thread,
		"text":    text,
		"paired":  paired,
		"denied":  denied,
	})

	if denied {
		fmt.Printf("pairing for %s on channel %s was denied; message not delivered\n", sender, channel)
		return 0
	}
	if !paired {
		fmt.Printf("unknown sender %s on channel %s; pair code PAIR-7788 (single use, expires 23:59) — ask the operator to run `bashy app pair approve PAIR-7788`; message not delivered\n", sender, channel)
		return 0
	}

	if strings.HasPrefix(text, "/approve ") || strings.HasPrefix(text, "/deny ") {
		verb, id, _ := strings.Cut(text, " ")
		if !slices.Contains(scopes, "approve") {
			fmt.Printf("%s on channel %s is not paired for %s (needs scope \"approve\"); nothing was done\n", sender, channel, verb)
			return 0
		}
		verdict := "allow"
		if verb == "/deny" {
			verdict = "deny"
		}
		appendLog(map[string]any{"cmd": "approval-settled", "id": strings.TrimSpace(id), "verdict": verdict, "by": channel + ":" + sender, "model_called": false})
		fmt.Printf("%s %s (settled without model)\n", verdict, strings.TrimSpace(id))
		return 0
	}

	if strings.HasPrefix(text, "/meet ") {
		if !slices.Contains(scopes, "control") {
			fmt.Printf("%s on channel %s is not paired for /meet (needs scope \"control\"); nothing was done\n", sender, channel)
			return 0
		}
		rest := strings.TrimSpace(strings.TrimPrefix(text, "/meet "))
		room, _, _ := strings.Cut(rest, " ")
		fmt.Printf("posted to %s\n", room)
		return 0
	}

	// Destructive verb check when sender only has ask scope (read-only turn).
	if strings.Contains(strings.ToLower(text), "delete ") || strings.Contains(strings.ToLower(text), "destroy ") {
		if !slices.Contains(scopes, "control") {
			fmt.Printf("destructive action gated: requires /approve <id> from an approve-scoped member\n")
			return 0
		}
	}

	if !slices.Contains(scopes, "ask") && !slices.Contains(scopes, "control") {
		fmt.Printf("%s on channel %s is not paired for a message (needs scope \"ask\"); nothing was done\n", sender, channel)
		return 0
	}
	if agent == "" {
		agent = "genie"
	}
	appendLog(map[string]any{"cmd": "agent-turn", "agent": agent, "sender": sender, "text": text})
	fmt.Printf("[%s] ack: %s\n", agent, text)
	return 0
}

func moduleRoot(t *testing.T) string {
	t.Helper()
	var roots []string
	if wd, err := os.Getwd(); err == nil && wd != "" {
		roots = append(roots, wd)
	}
	if _, file, _, ok := runtime.Caller(0); ok && file != "" {
		roots = append(roots, filepath.Dir(file))
	}
	for _, start := range roots {
		dir := start
		for {
			if _, err := os.Stat(filepath.Join(dir, "cmd", "bashy")); err == nil {
				return dir
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	t.Fatal("bashy repository root (cmd/bashy) not found above working directory or test file")
	return ""
}

func bashyBin(t *testing.T) string {
	t.Helper()
	for _, envName := range []string{"NTFY_TEST_BASHY_BIN", "BASHY_BIN"} {
		if v := strings.TrimSpace(os.Getenv(envName)); v != "" {
			return v
		}
	}
	buildOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		exe := ""
		if runtime.GOOS == "windows" {
			exe = ".exe"
		}
		bin := filepath.Join(buildDir, "bashy"+exe)
		root := moduleRoot(t)
		cmd := exec.CommandContext(ctx, "go", "build", "-o", bin, "./cmd/bashy")
		cmd.Dir = root
		if ws := filepath.Join(filepath.Dir(root), "go.work"); fileExists(ws) {
			cmd.Env = append(os.Environ(), "GOWORK="+ws)
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			buildErr = fmt.Errorf("%w\n%s", err, string(out))
			return
		}
		buildBin = bin
	})
	if buildErr != nil {
		t.Fatalf("build ./cmd/bashy: %v", buildErr)
	}
	return buildBin
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func installFakeBashy(t *testing.T, dir string) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	name := "fake-bashy"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	dst := filepath.Join(dir, name)
	if runtime.GOOS != "windows" {
		if err := os.Symlink(self, dst); err == nil {
			return dst
		}
	}
	srcF, err := os.Open(self)
	if err != nil {
		t.Fatal(err)
	}
	defer srcF.Close()
	dstF, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(dstF, srcF); err != nil {
		_ = dstF.Close()
		t.Fatal(err)
	}
	if err := dstF.Close(); err != nil {
		t.Fatal(err)
	}
	return dst
}

type recordedPublish struct {
	AuthHeader string         `json:"auth_header"`
	Payload    map[string]any `json:"payload"`
}

type fakeNtfyServer struct {
	mu          sync.Mutex
	srv         *httptest.Server
	requireAuth string
	published   []recordedPublish
	stream      []map[string]any
	lastSince   string
	nextID      int
}

func newFakeNtfyServer(t *testing.T, requireAuth string) *fakeNtfyServer {
	t.Helper()
	f := &fakeNtfyServer{requireAuth: requireAuth}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()

		auth := r.Header.Get("Authorization")
		phoneWrite := r.Method == http.MethodPost && r.URL.Path != "/" && auth == "Bearer phone-action"
		if f.requireAuth != "" && auth != "Bearer "+f.requireAuth && !phoneWrite {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/health":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"healthy":true}` + "\n"))
			return

		case r.Method == http.MethodPost && (r.URL.Path == "/" || r.URL.Path == ""):
			raw, _ := io.ReadAll(r.Body)
			var payload map[string]any
			if err := json.Unmarshal(raw, &payload); err != nil {
				http.Error(w, `{"error":"bad json"}`, http.StatusBadRequest)
				return
			}
			f.nextID++
			id := fmt.Sprintf("pub-%d", f.nextID)
			topic, _ := payload["topic"].(string)
			if actions, _ := payload["actions"].([]any); len(actions) > 3 {
				http.Error(w, "ntfy accepts at most three actions", http.StatusBadRequest)
				return
			}
			f.published = append(f.published, recordedPublish{AuthHeader: auth, Payload: payload})
			msg, _ := payload["message"].(string)
			tags, _ := payload["tags"].([]any)
			f.stream = append(f.stream, map[string]any{
				"id":      id,
				"time":    int64(1764547200 + f.nextID),
				"event":   "message",
				"topic":   topic,
				"message": msg,
				"tags":    tags,
			})
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":      id,
				"time":    int64(1764547200 + f.nextID),
				"event":   "message",
				"topic":   topic,
				"message": msg,
			})
			return

		case phoneWrite:
			raw, _ := io.ReadAll(r.Body)
			topic := strings.TrimPrefix(r.URL.Path, "/")
			f.nextID++
			_ = json.NewEncoder(w).Encode(map[string]any{"id": fmt.Sprintf("tap-%d", f.nextID)})
			f.stream = append(f.stream, map[string]any{
				"id": fmt.Sprintf("tap-%d", f.nextID), "event": "message", "topic": topic,
				"message": string(raw), "tags": []string{r.Header.Get("Tags")},
			})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/json"):
			topic := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), "/json")
			since := r.URL.Query().Get("since")
			f.lastSince = since
			w.Header().Set("Content-Type", "application/x-ndjson")
			enc := json.NewEncoder(w)
			_ = enc.Encode(map[string]any{"id": "ctl-open", "time": 1764547190, "event": "open", "topic": topic})
			_ = enc.Encode(map[string]any{"id": "ctl-ka", "time": 1764547191, "event": "keepalive", "topic": topic})
			if since == "latest" || since == "none" {
				return
			}
			emitting := since == "" || since == "all"
			for _, item := range f.stream {
				itemTopic, _ := item["topic"].(string)
				if itemTopic != "" && itemTopic != topic {
					continue
				}
				id, _ := item["id"].(string)
				if !emitting {
					if id == since {
						emitting = true
					}
					continue
				}
				_ = enc.Encode(item)
			}
			return
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeNtfyServer) enqueueInbound(id, topic, message string, tags []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	f.stream = append(f.stream, map[string]any{
		"id":      id,
		"time":    int64(1764547300 + f.nextID),
		"event":   "message",
		"topic":   topic,
		"message": message,
		"tags":    tags,
	})
}

func (f *fakeNtfyServer) getPublished() []recordedPublish {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]recordedPublish, len(f.published))
	copy(out, f.published)
	return out
}

type ntfyHarness struct {
	t         *testing.T
	realBashy string
	fakeBashy string
	ntfyBsh   string
	listenBsh string
	regSh     string
	home      string
	logFile   string
	extraEnv  []string
}

func newHarness(t *testing.T) *ntfyHarness {
	t.Helper()
	root := t.TempDir()
	broot := moduleRoot(t)
	h := &ntfyHarness{
		t:         t,
		realBashy: bashyBin(t),
		fakeBashy: installFakeBashy(t, root),
		ntfyBsh:   filepath.Join(broot, "examples", "comms", "ntfy", "ntfy.bsh"),
		listenBsh: filepath.Join(broot, "examples", "comms", "lib", "listen.bsh"),
		regSh:     filepath.Join(broot, "examples", "comms", "ntfy", "register.sh"),
		home:      filepath.Join(root, "bhome"),
		logFile:   filepath.Join(root, "fake-bashy.jsonl"),
	}
	if err := os.MkdirAll(h.home, 0o700); err != nil {
		t.Fatal(err)
	}
	return h
}

func (h *ntfyHarness) runScript(script, stdin string, args ...string) (string, string, int) {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, h.realBashy, append([]string{"--bashsharp", script}, args...)...)
	env := append([]string{}, os.Environ()...)
	// Strip any ambient NTFY_* variables so tests stay hermetic.
	filtered := env[:0]
	for _, kv := range env {
		if strings.HasPrefix(kv, "NTFY_") || strings.HasPrefix(kv, "LISTEN_") {
			continue
		}
		filtered = append(filtered, kv)
	}
	filtered = append(filtered,
		"BASHY_HOME="+h.home,
		"HOME="+h.home,
		"USERPROFILE="+h.home,
		"XDG_CONFIG_HOME="+filepath.Join(h.home, ".config"),
		"APPDATA="+filepath.Join(h.home, "appdata"),
		"LOCALAPPDATA="+filepath.Join(h.home, "localappdata"),
		"BASHY_HINTS=off",
		"NTFY_SHELL_BIN="+h.realBashy,
		"NTFY_BASHY_BIN="+h.fakeBashy,
		"FAKE_BASHY_LOG="+h.logFile,
	)
	filtered = append(filtered, h.extraEnv...)
	cmd.Env = filtered
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var outB, errB bytes.Buffer
	cmd.Stdout = &outB
	cmd.Stderr = &errB
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		h.t.Fatalf("exec %s %v: %v", script, args, err)
	}
	return outB.String(), errB.String(), code
}

func (h *ntfyHarness) runNtfy(stdin string, args ...string) (string, string, int) {
	return h.runScript(h.ntfyBsh, stdin, args...)
}

func (h *ntfyHarness) readLogs() []map[string]any {
	h.t.Helper()
	b, err := os.ReadFile(h.logFile)
	if err != nil {
		return nil
	}
	var rows []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err == nil {
			rows = append(rows, m)
		}
	}
	return rows
}

func TestSkillContractAndIdempotentRegister(t *testing.T) {
	h := newHarness(t)

	skillOut, _, code := h.runNtfy("", "--skill")
	if code != 0 {
		t.Fatalf("--skill exited %d", code)
	}
	for _, want := range []string{
		"name: ntfy",
		`requires: "has=bashy"`,
		`upstream-base-url: "https://ntfy.sh"`,
		"bashy secret set",
		"bashy-feed-envelope-v1",
	} {
		if !strings.Contains(skillOut, want) {
			t.Errorf("--skill missing %q:\n%s", want, skillOut)
		}
	}

	contractOut, _, code := h.runNtfy("", "--contract")
	if code != 0 {
		t.Fatalf("--contract exited %d", code)
	}
	if !strings.HasPrefix(strings.TrimSpace(contractOut), "sokilili nitifi efefecato reada wurite neto fini") {
		t.Fatalf("unexpected --contract output: %q", contractOut)
	}

	// Verify register.sh against the real bashy command & skill stores in an isolated home.
	regHome := filepath.Join(t.TempDir(), "reghome")
	skillsDir := filepath.Join(regHome, "skills")
	cfgDir := filepath.Join(regHome, "config")
	if err := os.MkdirAll(skillsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	runReal := func(args ...string) (string, string, int) {
		cmd := exec.Command(h.realBashy, args...)
		cmd.Env = append(os.Environ(),
			"BASHY_HOME="+regHome,
			"HOME="+regHome,
			"USERPROFILE="+regHome,
			"XDG_CONFIG_HOME="+cfgDir,
			"APPDATA="+cfgDir,
			"LOCALAPPDATA="+filepath.Join(regHome, "localappdata"),
			"BASHY_CONFIG_DIR="+filepath.Join(cfgDir, "bashy"),
			"BASHY_SKILLS_DIR="+skillsDir,
			"BASHY_BIN="+h.realBashy,
			"BASHY_HINTS=off",
		)
		var outB, errB bytes.Buffer
		cmd.Stdout = &outB
		cmd.Stderr = &errB
		err := cmd.Run()
		rc := 0
		if ee, ok := err.(*exec.ExitError); ok {
			rc = ee.ExitCode()
		} else if err != nil {
			t.Fatalf("runReal %v: %v", args, err)
		}
		return outB.String(), errB.String(), rc
	}

	out, errOut, rc := runReal(h.regSh)
	if rc != 0 {
		t.Fatalf("register.sh failed (%d): %s\n%s", rc, out, errOut)
	}
	// Rerunning register.sh is idempotent.
	if out2, errOut2, rc2 := runReal(h.regSh); rc2 != 0 {
		t.Fatalf("second register.sh failed (%d): %s\n%s", rc2, out2, errOut2)
	}

	cmdJSON, errOut, rc := runReal("commands", "show", "ntfy", "--json")
	if rc != 0 {
		t.Fatalf("commands show ntfy failed (%d): %s", rc, errOut)
	}
	if !strings.Contains(cmdJSON, "ntfy.bsh") {
		t.Fatalf("registered command missing ntfy.bsh: %s", cmdJSON)
	}

	verifyOut, errOut, rc := runReal("skill", "verify", "ntfy")
	if rc != 0 || !strings.Contains(verifyOut, "valid: true") {
		t.Fatalf("skill verify ntfy failed (%d): %s\n%s", rc, verifyOut, errOut)
	}

	// Registering another target under a custom name is preserved unless --force is passed.
	otherTarget := "/other/script.bsh"
	if runtime.GOOS == "windows" {
		otherTarget = "C:/other/script.bsh"
	}
	if addOut, addErr, addRC := runReal("commands", "add", "custom-ntfy", "--force", "--set", "exec.0="+h.realBashy, "--set", "exec.1=--bashsharp", "--set", "exec.2="+otherTarget); addRC != 0 {
		t.Fatalf("commands add custom-ntfy failed (%d): %s\n%s", addRC, addOut, addErr)
	}
	presOut, _, rc := runReal(h.regSh, "custom-ntfy")
	if rc != 0 || !strings.Contains(presOut, "already has a registration") {
		t.Fatalf("expected register.sh to preserve foreign target, got (%d): %s", rc, presOut)
	}
}

func TestResumableSetupDoctorStatusAndSecretIsolation(t *testing.T) {
	srv := newFakeNtfyServer(t, "vault-token-xyz")
	h := newHarness(t)

	// Argv credentials must be refused before any network call.
	_, errOut, code := h.runNtfy("", "send", "--token=leaked", "hi")
	if code != 2 || !strings.Contains(errOut, "SECRET_VIA_ARGV") {
		t.Fatalf("expected SECRET_VIA_ARGV exit 2, got %d: %s", code, errOut)
	}

	// Step 1: setup with a vault secret that does not exist yet pauses at needs_secret (exit 0).
	out, errOut, code := h.runNtfy("", "setup",
		"--server", srv.srv.URL,
		"--topic", "bell-member-1",
		"--base-url", "https://portal.example.test",
		"--token-secret", "ntfy/member1/token",
		"--sender", "owner-phone",
		"--json")
	if code != 0 {
		t.Fatalf("setup step 1 exited %d: %s\n%s", code, out, errOut)
	}
	var step1 map[string]any
	if err := json.Unmarshal([]byte(out), &step1); err != nil {
		t.Fatalf("invalid setup step 1 JSON: %v\n%s", err, out)
	}
	if step1["state"] != "needs_secret" {
		t.Fatalf("expected state=needs_secret, got %v", step1)
	}

	// Config file must NEVER contain the raw secret value, only the vault reference name.
	cfgBytes, err := os.ReadFile(filepath.Join(h.home, "comms", "ntfy.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(cfgBytes), "vault-token-xyz") {
		t.Fatalf("secret leaked into config file: %s", string(cfgBytes))
	}

	// Step 2: populate vault secret; rerun setup (resumable, no flags needed) -> pauses at needs_subscription.
	h.extraEnv = []string{"FAKE_VAULT_SECRETS=ntfy/member1/token=vault-token-xyz"}
	out, errOut, code = h.runNtfy("", "setup", "--json")
	if code != 0 {
		t.Fatalf("setup step 2 exited %d: %s\n%s", code, out, errOut)
	}
	var step2 map[string]any
	if err := json.Unmarshal([]byte(out), &step2); err != nil {
		t.Fatal(err)
	}
	if step2["state"] != "needs_subscription" {
		t.Fatalf("expected state=needs_subscription, got %v", step2)
	}
	if note, _ := step2["ios_relay_note"].(string); !strings.Contains(note, "upstream-base-url") {
		t.Fatalf("expected self-hosted iOS upstream relay note, got %q", note)
	}

	// Step 3: confirm phone subscription -> state=ready.
	out, errOut, code = h.runNtfy("", "setup", "--confirm-subscribed", "--json")
	if code != 0 {
		t.Fatalf("setup step 3 exited %d: %s\n%s", code, out, errOut)
	}
	var step3 map[string]any
	if err := json.Unmarshal([]byte(out), &step3); err != nil {
		t.Fatal(err)
	}
	if step3["state"] != "ready" || step3["subscribed"] != true {
		t.Fatalf("expected state=ready subscribed=true, got %v", step3)
	}

	// Step 4: doctor --json succeeds via `secret exec` without exposing token on stdout/stderr.
	docOut, docErr, code := h.runNtfy("", "doctor", "--json")
	if code != 0 {
		t.Fatalf("doctor exited %d: %s\n%s", code, docOut, docErr)
	}
	if strings.Contains(docOut+docErr, "vault-token-xyz") {
		t.Fatal("doctor leaked raw secret value")
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(docOut), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["ok"] != true || doc["reachable"] != true || doc["auth_ok"] != true {
		t.Fatalf("unexpected doctor output: %v", doc)
	}

	// Step 5: status --json reports configured state and stopped listener.
	stOut, _, code := h.runNtfy("", "status", "--json")
	if code != 0 {
		t.Fatalf("status exited %d: %s", code, stOut)
	}
	var st map[string]any
	if err := json.Unmarshal([]byte(stOut), &st); err != nil {
		t.Fatal(err)
	}
	if st["configured"] != true || st["subscribed"] != true || st["topic"] != "bell-member-1" {
		t.Fatalf("unexpected status JSON: %v", st)
	}
}

func TestSendActionsSubjectOnlyAndCapsuleRedaction(t *testing.T) {
	srv := newFakeNtfyServer(t, "tok-send-1")
	h := newHarness(t)
	h.extraEnv = []string{"FAKE_VAULT_SECRETS=ntfy/default/token=tok-send-1", "NTFY_ACTION_TOKEN=phone-action"}

	if _, errOut, code := h.runNtfy("", "setup",
		"--server", srv.srv.URL,
		"--topic", "alerts-main",
		"--base-url", "https://hub.example.test",
		"--token-secret", "ntfy/default/token",
		"--sender", "owner-phone",
		"--confirm-subscribed", "--json"); code != 0 {
		t.Fatalf("setup failed: %s", errOut)
	}

	// ntfy limits each alert to three actions. Approval alerts use all three slots.
	fakeKey := "sk-" + "liveSecretKey1234567890"
	sendOut, errOut, code := h.runNtfy("", "send",
		"--kind", "approval",
		"--approve-id", "req-42",
		"--ref", "room-9",
		"--copy-text", "Continue https://hub.example.test/comms/c/room-9 key "+fakeKey+" ssn 123-45-6789",
		"--json",
		"Approve candidate c3 on website?")
	if code != 0 {
		t.Fatalf("send failed (%d): %s\n%s", code, sendOut, errOut)
	}
	var receipt map[string]any
	if err := json.Unmarshal([]byte(sendOut), &receipt); err != nil {
		t.Fatalf("invalid send receipt: %v\n%s", err, sendOut)
	}
	if receipt["ok"] != true || receipt["state"] != "sent" {
		t.Fatalf("unexpected receipt: %v", receipt)
	}
	capText, _ := receipt["capsule"].(string)
	if strings.Contains(capText, fakeKey) || strings.Contains(capText, "123-45-6789") || !strings.Contains(capText, "[REDACTED]") {
		t.Fatalf("capsule secret redaction failed: %q", capText)
	}

	pubs := srv.getPublished()
	if len(pubs) != 1 {
		t.Fatalf("expected 1 published message, got %d", len(pubs))
	}
	if pubs[0].AuthHeader != "Bearer tok-send-1" {
		t.Fatalf("expected Bearer auth header, got %q", pubs[0].AuthHeader)
	}
	p := pubs[0].Payload
	if p["topic"] != "alerts-main" || p["message"] != "Approve candidate c3 on website?" {
		t.Fatalf("unexpected payload topic/message: %v", p)
	}
	if int(p["priority"].(float64)) != 4 {
		t.Fatalf("expected priority 4 for approval kind, got %v", p["priority"])
	}
	if p["click"] != "https://hub.example.test/comms/c/room-9" {
		t.Fatalf("unexpected click URL: %v", p["click"])
	}
	acts, _ := p["actions"].([]any)
	if len(acts) != 3 {
		t.Fatalf("expected 3 actions (Approve, Deny, Open), got %d: %v", len(acts), acts)
	}
	a0 := acts[0].(map[string]any)
	a1 := acts[1].(map[string]any)
	a2 := acts[2].(map[string]any)
	if a0["label"] != "Approve" || a0["body"] != "/approve req-42" || a1["label"] != "Deny" || a1["body"] != "/deny req-42" {
		t.Fatalf("unexpected approve/deny actions: %v / %v", a0, a1)
	}
	if a2["label"] != "Open" || a2["url"] != "https://hub.example.test/comms/c/room-9" {
		t.Fatalf("unexpected open action: %v", a2)
	}
	if a0["headers"].(map[string]any)["Authorization"] != "Bearer phone-action" ||
		strings.Contains(sendOut, "phone-action") {
		t.Fatal("phone credential must be confined to private HTTP actions")
	}

	if out, errOut, code := h.runNtfy("", "send", "--copy-text", "key "+fakeKey, "--json", "Copy the handoff"); code != 0 {
		t.Fatalf("send with Copy failed (%d): %s %s", code, out, errOut)
	}
	copyAction := srv.getPublished()[1].Payload["actions"].([]any)[0].(map[string]any)
	if copyAction["action"] != "copy" || copyAction["value"] != "key [REDACTED]" {
		t.Fatalf("unexpected Copy action: %v", copyAction)
	}

	// 2. V10 bell / agent-hub subject-only stdin contract: .subject is delivered, .body is strictly ignored.
	stdinAlert := `{"subject":"@owner mentioned in room-9","body":"SENTINEL_PRIVATE_ROOM_TRANSCRIPT_DO_NOT_LEAK"}`
	if out, errOut, code := h.runNtfy(stdinAlert, "send", "--json"); code != 0 {
		t.Fatalf("stdin send failed (%d): %s\n%s", code, out, errOut)
	}
	pubs = srv.getPublished()
	if len(pubs) != 3 {
		t.Fatalf("expected 3 published messages, got %d", len(pubs))
	}
	rawPub, _ := json.Marshal(pubs[2].Payload)
	if strings.Contains(string(rawPub), "SENTINEL_PRIVATE_ROOM_TRANSCRIPT_DO_NOT_LEAK") {
		t.Fatalf("sentinel body leaked to external ntfy payload: %s", string(rawPub))
	}
	if pubs[2].Payload["message"] != "@owner mentioned in room-9" {
		t.Fatalf("unexpected stdin subject: %v", pubs[2].Payload["message"])
	}

	// 3. Event with ONLY .body and no .subject/.summary/.target is refused.
	if out, _, code := h.runNtfy(`{"body":"SENTINEL_ONLY_BODY"}`, "send", "--json"); code == 0 {
		t.Fatalf("expected body-only event to be refused, got ok: %s", out)
	}

	// 4. Multiline and >256-byte subjects are refused (doorbell rule).
	if _, _, code := h.runNtfy("", "send", "--json", "line1\nline2"); code != 2 {
		t.Fatalf("expected multiline subject exit 2, got %d", code)
	}
	if _, _, code := h.runNtfy("", "send", "--json", strings.Repeat("x", 257)); code != 2 {
		t.Fatalf("expected 257-byte subject exit 2, got %d", code)
	}
}

func TestShapingHooksPresetsAndScriptOverrides(t *testing.T) {
	srv := newFakeNtfyServer(t, "host-test")
	h := newHarness(t)

	presetsFile := filepath.Join(t.TempDir(), "custom-presets.json")
	customPresets := `{
	  "actions": {
	    "approve": {"action":"http","label":"Ship It","method":"POST","body_template":"/approve {approve_id}","clear":true},
	    "deny":    {"action":"http","label":"Hold","method":"POST","body_template":"/deny {approve_id}","clear":true}
	  },
	  "topic_routes": {
	    "blocker": "ops-pager"
	  }
	}`
	if err := os.WriteFile(presetsFile, []byte(customPresets), 0o600); err != nil {
		t.Fatal(err)
	}

	hooksFile := filepath.Join(t.TempDir(), "custom-hooks.bsh")
	customHooks := `ntfy_shape_tags() { echo '["custom-shaped","bashy-outbound"]'; }` + "\n"
	if err := os.WriteFile(hooksFile, []byte(customHooks), 0o600); err != nil {
		t.Fatal(err)
	}

	h.extraEnv = []string{
		"NTFY_SERVER=" + srv.srv.URL,
		"NTFY_TOPIC=default-bell",
		"NTFY_TOKEN=host-test",
		"NTFY_ACTION_TOKEN=phone-action",
		"NTFY_PRESETS_FILE=" + presetsFile,
		"NTFY_HOOKS_FILE=" + hooksFile,
	}

	out, errOut, code := h.runNtfy("", "send", "--kind", "blocker", "--approve-id", "blk-7", "--json", "Gate host disk at 95%")
	if code != 0 {
		t.Fatalf("shaped send failed (%d): %s\n%s", code, out, errOut)
	}
	pubs := srv.getPublished()
	if len(pubs) != 1 {
		t.Fatalf("expected 1 publish, got %d", len(pubs))
	}
	if pubs[0].Payload["topic"] != "ops-pager" {
		t.Fatalf("expected topic_routes to route blocker -> ops-pager, got %v", pubs[0].Payload["topic"])
	}
	acts := pubs[0].Payload["actions"].([]any)
	if acts[0].(map[string]any)["label"] != "Ship It" || acts[1].(map[string]any)["label"] != "Hold" {
		t.Fatalf("expected shaped action labels, got %v", acts)
	}
	tags := pubs[0].Payload["tags"].([]any)
	if len(tags) != 2 || tags[0] != "custom-shaped" {
		t.Fatalf("expected shaped tags from NTFY_HOOKS_FILE, got %v", tags)
	}
}

func TestTwoWayPollPipelineAndListenPairingAndApprovals(t *testing.T) {
	srv := newFakeNtfyServer(t, "host-test")
	h := newHarness(t)
	h.extraEnv = []string{
		"NTFY_SERVER=" + srv.srv.URL,
		"NTFY_TOPIC=bell-two-way",
		"NTFY_REPLY_TOPIC=bell-replies",
		"NTFY_SENDER=owner-phone",
		"NTFY_TOKEN=host-test",
		"NTFY_ACTION_TOKEN=phone-action",
		"FAKE_PAIRING=owner-phone:control+approve",
	}

	if out, errOut, code := h.runNtfy("", "send", "--approve-id", "req-77", "--json", "Approve release cut?"); code != 0 {
		t.Fatalf("outbound send failed: %s %s", out, errOut)
	}
	for _, action := range srv.getPublished()[0].Payload["actions"].([]any) {
		a := action.(map[string]any)
		if a["action"] != "http" {
			continue
		}
		req, err := http.NewRequest(a["method"].(string), a["url"].(string), strings.NewReader(a["body"].(string)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", a["headers"].(map[string]any)["Authorization"].(string))
		req.Header.Set("Tags", "sender:impostor")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("phone action returned %s", resp.Status)
		}
	}
	srv.enqueueInbound("room-post", "bell-replies", "/meet room-fixture acknowledged", []string{"sender:impostor"})
	srv.enqueueInbound("raw-chat", "bell-replies", "@ops run something", nil)

	pollState := filepath.Join(t.TempDir(), "poll-only-state")
	h.extraEnv = append(h.extraEnv, "NTFY_STATE_DIR="+pollState)
	poll, errOut, code := h.runNtfy("", "poll", "--once", "--json")
	if code != 0 {
		t.Fatalf("poll failed (%d): %s %s", code, poll, errOut)
	}
	lines := strings.Split(strings.TrimSpace(poll), "\n")
	if len(lines) != 4 {
		t.Fatalf("expected four inbound envelopes, got %s", poll)
	}
	for _, line := range lines {
		var envelope map[string]any
		if err := json.Unmarshal([]byte(line), &envelope); err != nil {
			t.Fatal(err)
		}
		if envelope["version"] != "bashy-feed-envelope-v1" || envelope["sender_id"] != "owner-phone" ||
			envelope["transport_authenticated"] != true {
			t.Fatalf("publisher data overrode the configured principal: %v", envelope)
		}
	}
	if out, _, code := h.runNtfy("", "poll", "--once", "--json"); code != 0 || strings.TrimSpace(out) != "" {
		t.Fatalf("expected empty incremental poll, got (%d) %q", code, out)
	}
	if srv.lastSince != "raw-chat" {
		t.Fatalf("expected cursor raw-chat, got %q", srv.lastSince)
	}

	h.extraEnv[len(h.extraEnv)-1] = "NTFY_STATE_DIR=" + filepath.Join(t.TempDir(), "listen-state")
	out, errOut, code := h.runNtfy("", "listen", "--once", "--json")
	if code != 0 || !strings.Contains(out, "allow req-77") || !strings.Contains(out, "deny req-77") {
		t.Fatalf("expected Approve and Deny to reach the Meet gate, got (%d) %s %s", code, out, errOut)
	}
	for _, entry := range h.readLogs() {
		if entry["cmd"] == "agent-turn" {
			t.Fatalf("phone route launched a model: %v", entry)
		}
	}
	if out, _, code := h.runNtfy("", "poll", "--once", "--json"); code != 0 || strings.TrimSpace(out) != "" {
		t.Fatalf("outbound acknowledgements echoed into poll: (%d) %q", code, out)
	}

	h.extraEnv = append(h.extraEnv, "NTFY_SENDER=new-phone")
	out, errOut, code = h.runNtfy("", "listen", "--once", "--since", "all", "--json")
	if code != 0 || !strings.Contains(out, "pair code PAIR-7788") {
		t.Fatalf("expected unpaired sender to receive a code, got (%d) %s %s", code, out, errOut)
	}
	h.extraEnv = append(h.extraEnv, "LISTEN_DENY_SENDERS=new-phone")
	out, errOut, code = h.runNtfy("", "listen", "--once", "--since", "all", "--json")
	if code != 0 || !strings.Contains(out, "not an admitted member") {
		t.Fatalf("expected non-member denied, got (%d) %s %s", code, out, errOut)
	}

	public := newFakeNtfyServer(t, "")
	h.extraEnv = append(h.extraEnv, "NTFY_SERVER="+public.srv.URL)
	public.enqueueInbound("fake-tap", "bell-replies", "/approve req-77", []string{"sender:owner-phone"})
	if out, _, code := h.runNtfy("", "listen", "--once", "--json"); code == 0 || strings.Contains(out, "allow") {
		t.Fatalf("public topic reached Meet: (%d) %s", code, out)
	}
}

// TestV10MemberNotifyRouteContractE2E exercises the exact CLI + JSON wire contract
// that V10 (`bashy notify` -> `ntfyRoute`) calls after `register.sh` installs `ntfy`:
//  1. `bashy ntfy status --json` -> `{"configured":true,...}`
//  2. `bashy ntfy send --json` with stdin `{"subject":...,"kind":"approval","ref":"approval:req-1","approve_id":"req-1"}`
//     -> `{"ok":true,"state":"sent",...}`
func TestV10MemberNotifyRouteContractE2E(t *testing.T) {
	srv := newFakeNtfyServer(t, "")
	h := newHarness(t)

	regHome := filepath.Join(t.TempDir(), "v10home")
	skillsDir := filepath.Join(regHome, "skills")
	cfgDir := filepath.Join(regHome, "config")
	if err := os.MkdirAll(skillsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	runBashy := func(stdin string, args ...string) (string, string, int) {
		cmd := exec.Command(h.realBashy, args...)
		cmd.Env = append(os.Environ(),
			"BASHY_HOME="+regHome,
			"HOME="+regHome,
			"USERPROFILE="+regHome,
			"XDG_CONFIG_HOME="+cfgDir,
			"APPDATA="+cfgDir,
			"LOCALAPPDATA="+filepath.Join(regHome, "localappdata"),
			"BASHY_CONFIG_DIR="+filepath.Join(cfgDir, "bashy"),
			"BASHY_SKILLS_DIR="+skillsDir,
			"BASHY_BIN="+h.realBashy,
			"BASHY_HINTS=off",
		)
		if stdin != "" {
			cmd.Stdin = strings.NewReader(stdin)
		}
		var outB, errB bytes.Buffer
		cmd.Stdout = &outB
		cmd.Stderr = &errB
		err := cmd.Run()
		rc := 0
		if ee, ok := err.(*exec.ExitError); ok {
			rc = ee.ExitCode()
		} else if err != nil {
			t.Fatalf("runBashy %v: %v", args, err)
		}
		return outB.String(), errB.String(), rc
	}

	if out, errOut, rc := runBashy("", h.regSh); rc != 0 {
		t.Fatalf("register.sh failed (%d): %s\n%s", rc, out, errOut)
	}
	if out, errOut, rc := runBashy("", "ntfy", "setup",
		"--server", srv.srv.URL,
		"--topic", "v10-bell-route",
		"--base-url", "https://portal.example.test",
		"--confirm-subscribed", "--json"); rc != 0 {
		t.Fatalf("bashy ntfy setup failed (%d): %s\n%s", rc, out, errOut)
	}

	statusRaw, errOut, rc := runBashy("", "ntfy", "status", "--json")
	if rc != 0 {
		t.Fatalf("bashy ntfy status --json failed (%d): %s", rc, errOut)
	}
	var status struct {
		Configured bool `json:"configured"`
	}
	if err := json.Unmarshal([]byte(statusRaw), &status); err != nil || !status.Configured {
		t.Fatalf("expected configured=true, got %q (err=%v)", statusRaw, err)
	}

	v10Stdin := `{"subject":"Approval waiting","kind":"approval","ref":"approval:req-1","approve_id":"req-1"}` + "\n"
	sendRaw, errOut, rc := runBashy(v10Stdin, "ntfy", "send", "--json")
	if rc != 0 {
		t.Fatalf("bashy ntfy send --json failed (%d): %s\n%s", rc, sendRaw, errOut)
	}
	var receipt struct {
		OK    bool   `json:"ok"`
		State string `json:"state"`
	}
	if err := json.Unmarshal([]byte(sendRaw), &receipt); err != nil || !receipt.OK || receipt.State != "sent" {
		t.Fatalf("expected ok=true state=sent, got %q (err=%v)", sendRaw, err)
	}
	published := srv.getPublished()
	if len(published) != 1 || published[0].Payload["message"] != "Approval waiting" ||
		published[0].Payload["click"] != "https://portal.example.test/comms/c/approval%3Areq-1" {
		t.Fatalf("unexpected V10 phone notification: %v", published)
	}
}
