// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestGenieAppsE2E is an opt-in native gate. Use the candidate Bashy binary
// on each host. The fixture model listens only on loopback.
func TestGenieAppsE2E(t *testing.T) {
	bin := os.Getenv("GENIE_APPS_E2E_BIN")
	if bin == "" {
		t.Skip("set GENIE_APPS_E2E_BIN to the candidate Bashy binary")
	}
	bin, err := filepath.Abs(bin)
	if err != nil {
		t.Fatal(err)
	}
	name := "bashy"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if !strings.EqualFold(filepath.Base(bin), name) {
		t.Fatalf("the candidate must be named %s so Genie can resolve its command atlas", name)
	}
	cacheJSON, err := exec.CommandContext(t.Context(), "go", "env", "-json", "GOCACHE", "GOMODCACHE").Output()
	if err != nil {
		t.Fatal(err)
	}
	var caches struct{ GOCACHE, GOMODCACHE string }
	if err := json.Unmarshal(cacheJSON, &caches); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	workspace := filepath.Join(root, "workspace")
	home := filepath.Join(root, "home")
	configHome := filepath.Join(home, ".config")
	appDataHome := filepath.Join(home, "AppData", "Roaming")
	env := []string{"HOME=" + home, "USERPROFILE=" + home, "XDG_CONFIG_HOME=" + configHome,
		"APPDATA=" + appDataHome, "LOCALAPPDATA=" + filepath.Join(home, "AppData", "Local")}
	for _, key := range []string{"SYSTEMROOT", "WINDIR", "COMSPEC", "PATHEXT", "TMPDIR", "TMP", "TEMP", "GOROOT"} {
		if value, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+value)
		}
	}
	env = append(env, "PATH="+filepath.Dir(bin)+string(os.PathListSeparator)+os.Getenv("PATH"))
	// Genie drops ambient Go settings from shell tool subprocesses. Write the
	// offline compiler settings into the fixture home's own Go configuration.
	goEnv := exec.CommandContext(t.Context(), "go", "env", "-w", "GOPROXY=off",
		"GOCACHE="+caches.GOCACHE, "GOMODCACHE="+caches.GOMODCACHE)
	goEnv.Env = env
	if out, err := goEnv.CombinedOutput(); err != nil {
		t.Fatalf("set fixture Go configuration: %v\n%s", err, out)
	}
	state := filepath.Join(home, ".bashy")
	connected := filepath.Join(state, "apps", "connected")
	if err := os.MkdirAll(connected, 0o700); err != nil {
		t.Fatal(err)
	}
	const fixture = "Fixture Calendar F783"
	const booking = "FIXTURE_BOOKED"
	record := `{"name":"` + fixture + `","route":"cli","level":"A2","command":"fixture-calendar"}`
	if err := os.WriteFile(filepath.Join(connected, "fixture.json"), []byte(record), 0o600); err != nil {
		t.Fatal(err)
	}
	apps, err := filepath.Abs(filepath.Join("..", "..", "examples", "apps", "apps.bsh"))
	if err != nil {
		t.Fatal(err)
	}
	appData := filepath.Join(workspace, "examples", "apps")
	if err := os.MkdirAll(appData, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"sources.yaml", "starters.yaml"} {
		data, err := os.ReadFile(filepath.Join(filepath.Dir(apps), name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(appData, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var mu sync.Mutex
	var requests int
	var inventory, invocation, latestToolOutput string
	scriptCall := func(id, script string) map[string]any {
		// Use the effects envelope prescribed by the shipped Genie profile
		// for registry commands reached through the Bashy front door.
		wrapped := "@effects(\"read,write,exec\")\n@guard(\"read,write,exec\")\nfunction app_step() {\n  " + script + "\n}\napp_step"
		arguments, _ := json.Marshal(map[string]string{"script": wrapped})
		return map[string]any{"tool_calls": []any{map[string]any{
			"index": 0, "id": id, "type": "function",
			"function": map[string]string{"name": "bashy", "arguments": string(arguments)},
		}}}
	}
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer fixture" {
			http.Error(w, "missing fixture credential", http.StatusUnauthorized)
			return
		}
		var body struct {
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid fixture request", http.StatusBadRequest)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		requests++
		for _, message := range body.Messages {
			if message.Role != "tool" {
				continue
			}
			latestToolOutput = string(message.Content)
			switch {
			case strings.Contains(latestToolOutput, "bashy-app-action-v1"):
				inventory = latestToolOutput
			case strings.Contains(latestToolOutput, booking):
				invocation = latestToolOutput
			}
		}
		delta, reason := map[string]any{"content": "APP_FIXTURE_FAILED"}, "stop"
		switch {
		case requests == 1:
			delta, reason = scriptCall("call_apps_list", "bashy apps list --json"), "tool_calls"
		case invocation == "" && strings.Contains(inventory, "bashy-app-action-v1") && strings.Contains(inventory, fixture):
			delta, reason = scriptCall("call_calendar", "bashy fixture-calendar"), "tool_calls"
		case strings.Contains(invocation, booking):
			delta = map[string]any{"content": "APP_BOOKING_OBSERVED"}
		}
		chunk, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": delta, "finish_reason": reason}}})
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", chunk)
	}))
	t.Cleanup(model.Close)

	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Dir = workspace
		// Inherit only native executable and build locations. The fixture must
		// never load the operator's auth, command registry or cached agent state.
		cmd.Env = append(append([]string(nil), env...), "BASHY_HOME="+state, "BASHY_HINTS=off", "BASHY_ADVISOR=off",
			"GENIE_EXTERNAL_MODEL=fixture", "GENIE_MODEL_ID=fixture", "GENIE_EXTERNAL_CONTEXT=32768",
			"OPENAI_BASE_URL="+model.URL+"/v1", "OPENAI_API_KEY=fixture", "GENIE_TOOLCHAINS=none")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("Bashy %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	run("commands", "add", "apps", "--set", "exec.0="+bin, "--set", "exec.1=--bashsharp",
		"--set", "exec.2="+apps, "--set", "effects.0=read", "--set", "effects.1=write",
		"--set", "effects.2=exec", "--set", "effects.3=net")
	if direct := run("apps", "list", "--json"); !strings.Contains(direct, fixture) {
		t.Fatalf("direct Bashy did not list the fixture: %s", direct)
	}
	run("commands", "add", "fixture-calendar", "--set", "script=printf '%s' '"+booking+"' > booking.txt && cat booking.txt",
		"--set", "effects.0=read", "--set", "effects.1=write")
	out := run("genie", "--", "Use Bashy to list connected apps and run the connected fixture calendar to record a booking.")
	mu.Lock()
	defer mu.Unlock()
	if requests < 3 || !strings.Contains(inventory, "bashy-app-action-v1") || !strings.Contains(inventory, fixture) ||
		!strings.Contains(invocation, booking) || !strings.Contains(out, "APP_BOOKING_OBSERVED") {
		t.Fatalf("Genie did not complete the Bashy app flow: requests=%d\ninventory=%s\ninvocation=%s\nlatest tool result=%s\noutput=%s",
			requests, inventory, invocation, latestToolOutput, out)
	}
	if actual, err := os.ReadFile(filepath.Join(workspace, "booking.txt")); err != nil || string(actual) != booking {
		t.Fatalf("calendar fixture state = %q, %v; want %q", actual, err, booking)
	}
}
