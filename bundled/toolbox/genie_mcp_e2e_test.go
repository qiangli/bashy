// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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

// TestGenieToolboxSigninE2E connects the existing loopback OAuth and MCP
// fixtures to the real Bashy product and a scripted Genie model.
// Run it with the product Go toolchain's bin directory first on PATH.
func TestGenieToolboxSigninE2E(t *testing.T) {
	candidate := os.Getenv("GENIE_APPS_E2E_BIN")
	if candidate == "" {
		t.Skip("set GENIE_APPS_E2E_BIN to the candidate Bashy binary")
	}
	candidate, err := filepath.Abs(candidate)
	if err != nil {
		t.Fatal(err)
	}
	wantName := "bashy"
	if runtime.GOOS == "windows" {
		wantName += ".exe"
	}
	if !strings.EqualFold(filepath.Base(candidate), wantName) {
		t.Fatalf("candidate must be named %s", wantName)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	vault := newGenieVault(t)
	auth := newFakeAuthServer(t)
	app := newProtectedServer(t, auth)
	home, work := t.TempDir(), t.TempDir()
	config := filepath.Join(home, ".config")
	env := []string{"HOME=" + home, "USERPROFILE=" + home, "XDG_CONFIG_HOME=" + config,
		"APPDATA=" + filepath.Join(home, "AppData", "Roaming"),
		"LOCALAPPDATA=" + filepath.Join(home, "AppData", "Local"),
		"BASHY_HOME=" + filepath.Join(home, ".bashy"), "BASHY_CLOUDBOX_URL=" + vault.server.URL,
		"BASHY_HINTS=off", "BASHY_ADVISOR=off", "BASHY_ASK_NO_SOCKET=1",
		"BASHY_ASK_DIR=" + filepath.Join(home, "ask"), "BASHY_PRINCIPAL=dhnt:human/fixture-owner"}
	for _, key := range []string{"SYSTEMROOT", "WINDIR", "COMSPEC", "PATHEXT", "TMPDIR", "TMP", "TEMP"} {
		if value, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+value)
		}
	}
	tokenDir := filepath.Join(home, ".config", "bashy")
	if err := os.MkdirAll(tokenDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tokenDir, "secrets-token"), []byte(genieVaultToken), 0o600); err != nil {
		t.Fatal(err)
	}
	// Genie drops ambient Go settings, so provision only the fixture's Go
	// configuration and reuse the candidate lane's warmed compiler caches.
	caches, err := exec.CommandContext(ctx, "go", "env", "-json", "GOROOT", "GOCACHE", "GOMODCACHE").Output()
	var cache struct{ GOROOT, GOCACHE, GOMODCACHE string }
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(caches, &cache); err != nil {
		t.Fatal(err)
	}
	// Pin the toolchain resolved by the test runner. A go shim on the host
	// PATH can otherwise select a different compiler in Genie's clean home.
	env = append(env, "GOROOT="+cache.GOROOT, "PATH="+strings.Join([]string{
		filepath.Dir(candidate), filepath.Join(cache.GOROOT, "bin"), os.Getenv("PATH"),
	}, string(os.PathListSeparator)))
	goEnv := exec.CommandContext(ctx, "go", "env", "-w", "GOPROXY=off", "GOCACHE="+cache.GOCACHE, "GOMODCACHE="+cache.GOMODCACHE)
	goEnv.Env = env
	if out, err := goEnv.CombinedOutput(); err != nil {
		t.Fatalf("configure fixture Go: %v\n%s", err, out)
	}

	command := func(args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, candidate, args...)
		cmd.Dir, cmd.Env = work, append([]string(nil), env...)
		return cmd
	}
	run := func(args ...string) []byte {
		t.Helper()
		cmd := command(args...)
		var diagnostic bytes.Buffer
		cmd.Stderr = &diagnostic
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("Bashy %v: %v\n%s\n%s", args, err, out, diagnostic.String())
		}
		return out
	}
	register, err := filepath.Abs("register.sh")
	if err != nil {
		t.Fatal(err)
	}
	run(register)
	attachments := []string{"toolbox", "add", app.base + "/mcp", "--allow-private", "--name", "fixture-counter", "--json"}
	if record := decodeTool(t, run(attachments...)); record.Kind != "mcp" || record.Granted {
		t.Fatalf("protected attachment: %+v", record)
	}
	signin := []string{"toolbox", "signin", "fixture-counter", "--scope", "tools.read", "--no-browser", "--json"}
	allow := func(args []string) {
		t.Helper()
		var stderr bytes.Buffer
		cmd := command(args...)
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		var pending struct{ Approval string }
		if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 6 ||
			json.Unmarshal(out, &pending) != nil || pending.Approval == "" {
			t.Fatalf("expected owner approval: %v\n%s\n%s", err, out, stderr.String())
		}
		run("approve", "allow", pending.Approval, "--option", "allow")
	}
	allow(signin)
	signinOutput := genieFixtureSignin(t, command(signin...), &signinHarness{t: t, auth: auth})
	var signedIn struct {
		SignedIn bool `json:"signed_in"`
	}
	if err := json.Unmarshal(signinOutput, &signedIn); err != nil || !signedIn.SignedIn {
		t.Fatalf("loopback sign-in did not complete: %v", err)
	}
	grant := []string{"toolbox", "grant", "fixture-counter", "--json"}
	allow(grant)
	if record := decodeTool(t, run(grant...)); !record.Granted {
		t.Fatal("owner did not grant the protected MCP attachment")
	}

	var mu sync.Mutex
	var returned string
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		var req struct {
			Messages []struct {
				Role    string
				Content json.RawMessage
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "invalid fixture request", http.StatusBadRequest)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		returned = ""
		for _, message := range req.Messages {
			if message.Role == "tool" {
				_ = json.Unmarshal(message.Content, &returned)
			}
		}
		delta, reason := map[string]any{"content": "MCP_FIXTURE_FAILED"}, "stop"
		if returned == "" {
			script := "@effects(\"read,write,exec,net\")\n@guard(\"read,write,exec,net\")\nfunction call_fixture() {\n" +
				"  export BASHY_CLOUDBOX_URL='" + vault.server.URL + "'\n" +
				"  bashy toolbox call fixture-counter step --json\n}\ncall_fixture"
			args, _ := json.Marshal(map[string]string{"script": script})
			delta, reason = map[string]any{"tool_calls": []any{map[string]any{
				"index": 0, "id": "call_counter", "type": "function",
				"function": map[string]string{"name": "bashy", "arguments": string(args)},
			}}}, "tool_calls"
		} else {
			_, payload, _ := strings.Cut(returned, "\n")
			var reply struct{ Result counterResult }
			if json.Unmarshal([]byte(payload), &reply) == nil && reply.Result.Count == 1 {
				delta["content"] = "MCP_FIXTURE_OBSERVED"
			} else if strings.Contains(returned, "rejected by the reviewer") {
				delta["content"] = "MCP_FIXTURE_NETWORK_REVIEW_REQUIRED"
			}
		}
		chunk, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": delta, "finish_reason": reason}}})
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", chunk)
	}))
	t.Cleanup(model.Close)
	env = append(env, "GENIE_EXTERNAL_MODEL=fixture", "GENIE_MODEL_ID=fixture",
		"GENIE_EXTERNAL_CONTEXT=32768", "OPENAI_BASE_URL="+model.URL+"/v1",
		"OPENAI_API_KEY=fixture", "GENIE_TOOLCHAINS=none")
	prompt := "Call the approved fixture MCP counter."
	before := vault.reads()
	if out := run("genie", "--yolo=false", "--", prompt); !bytes.Contains(out, []byte("MCP_FIXTURE_NETWORK_REVIEW_REQUIRED")) || vault.reads() != before {
		t.Fatalf("default noninteractive Genie did not require network review: %s", out)
	}
	secretName := oauthSecretNameForTest("fixture-counter")
	if err := vault.expire(secretName); err != nil {
		t.Fatalf("expire the isolated OAuth token: %v", err)
	}
	// This loopback-only acceptance fixture explicitly authorizes its known
	// network call. Toolbox's owner approval and vault checks still apply.
	out := run("genie", "--yolo", "--", prompt)
	mu.Lock()
	observation := returned
	mu.Unlock()
	if !bytes.Contains(out, []byte("MCP_FIXTURE_OBSERVED")) {
		t.Fatalf("Genie did not observe the MCP result: %s\n%s", out, observation)
	}
	seen := app.tokens()
	if len(seen) == 0 || vault.reads() <= before {
		t.Fatal("the real Toolbox call did not retrieve and present its stored access token")
	}
	var refreshedAccess, refreshedGrant string
	auth.read(func(f *fakeAuthServer) {
		if len(f.clients) != 1 || len(f.issued) != 4 || f.refreshes != 1 || seen[len(seen)-1] != f.issued[2] {
			t.Fatal("Genie's MCP invocation did not refresh the expired OAuth token once")
		}
		refreshedAccess, refreshedGrant = f.issued[2], f.issued[3]
		for _, token := range f.issued {
			if bytes.Contains(out, []byte(token)) || strings.Contains(observation, token) || bytes.Contains(signinOutput, []byte(token)) {
				t.Fatal("the OAuth credential reached an agent-visible result")
			}
		}
	})
	var removed struct{ Removed, Revoked bool }
	if err := json.Unmarshal(run("toolbox", "rm", "fixture-counter", "--json"), &removed); err != nil || !removed.Removed || !removed.Revoked {
		t.Fatalf("Toolbox did not remove the protected attachment and revoke its grants: %v", err)
	}
	auth.read(func(f *fakeAuthServer) {
		if !slices.Contains(f.revoked, refreshedAccess) || !slices.Contains(f.revoked, refreshedGrant) {
			t.Fatal("provider did not receive revocation for both grants")
		}
	})
	vault.mu.Lock()
	_, stored := vault.values[secretName]
	vault.mu.Unlock()
	if stored {
		t.Fatal("removing the MCP attachment left its credential in the vault")
	}
}

func genieFixtureSignin(t *testing.T, cmd *exec.Cmd, helper *signinHarness) []byte {
	t.Helper()
	var output bytes.Buffer
	cmd.Stdout = &output
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	scanner := bufio.NewScanner(stderr)
	browsed := false
	for scanner.Scan() {
		if address := scanner.Text(); strings.HasPrefix(address, helper.auth.base+"/authorize?") {
			helper.browse(address)
			browsed = true
		} else {
			t.Log(scanner.Text())
		}
	}
	if err := cmd.Wait(); err != nil || !browsed || scanner.Err() != nil {
		t.Fatalf("toolbox loopback sign-in: %v / %v, browser step %t", err, scanner.Err(), browsed)
	}
	return output.Bytes()
}

const genieVaultToken = "fixture-vault-credential"

type genieVault struct {
	server *httptest.Server
	mu     sync.Mutex
	values map[string]string
	gets   int
}

func newGenieVault(t *testing.T) *genieVault {
	v := &genieVault{values: map[string]string{}}
	v.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+genieVaultToken {
			http.Error(w, "invalid fixture vault request", http.StatusUnauthorized)
			return
		}
		name, found := strings.CutPrefix(r.URL.Path, "/api/v1/secrets")
		if !found {
			http.NotFound(w, r)
			return
		}
		name = strings.TrimPrefix(name, "/")
		v.mu.Lock()
		defer v.mu.Unlock()
		switch r.Method {
		case http.MethodPost:
			var body struct {
				Secrets []struct{ Name, Value string }
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, "invalid fixture vault payload", http.StatusBadRequest)
				return
			}
			for _, item := range body.Secrets {
				v.values[item.Name] = item.Value
			}
		case http.MethodGet:
			value, ok := v.values[name]
			if !ok {
				http.NotFound(w, r)
				return
			}
			v.gets++
			writeJSON(w, map[string]any{"name": name, "value": value})
		case http.MethodDelete:
			delete(v.values, name)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(v.server.Close)
	return v
}

func (v *genieVault) expire(name string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	var grant map[string]any
	if err := json.Unmarshal([]byte(v.values[name]), &grant); err != nil {
		return err
	}
	grant["expires_at"] = 1
	updated, err := json.Marshal(grant)
	if err == nil {
		v.values[name] = string(updated)
	}
	return err
}

func (v *genieVault) reads() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.gets
}
