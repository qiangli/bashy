// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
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

	"gopkg.in/yaml.v3"
)

type genieAppsTestHome struct {
	bin, root, workspace, home, state, binDir string
	env                                       []string
}

func genieAppsHomeEnv(home string) []string {
	return []string{"HOME=" + home, "USERPROFILE=" + home,
		"XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
		"APPDATA=" + filepath.Join(home, "AppData", "Roaming"),
		"LOCALAPPDATA=" + filepath.Join(home, "AppData", "Local")}
}

func newGenieAppsTestHome(t *testing.T) genieAppsTestHome {
	t.Helper()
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
	binDir := filepath.Join(root, "bin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	env := genieAppsHomeEnv(home)
	for _, key := range []string{"SYSTEMROOT", "WINDIR", "COMSPEC", "PATHEXT", "TMPDIR", "TMP", "TEMP", "GOROOT"} {
		if value, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+value)
		}
	}
	env = append(env, "PATH="+strings.Join([]string{filepath.Dir(bin), binDir, os.Getenv("PATH")}, string(os.PathListSeparator)))
	// Genie drops ambient Go settings from shell tool subprocesses. Write the
	// offline compiler settings into the fixture home's own Go configuration.
	goEnv := exec.CommandContext(t.Context(), "go", "env", "-w", "GOPROXY=off",
		"GOCACHE="+caches.GOCACHE, "GOMODCACHE="+caches.GOMODCACHE)
	goEnv.Env = env
	if out, err := goEnv.CombinedOutput(); err != nil {
		t.Fatalf("set fixture Go configuration: %v\n%s", err, out)
	}
	return genieAppsTestHome{bin: bin, root: root, workspace: workspace, home: home,
		state: filepath.Join(home, ".bashy"), binDir: binDir, env: env}
}

func checkGenieAppsBashyOnlyInstall(t *testing.T, scratch genieAppsTestHome) {
	t.Helper()
	candidateDir := t.TempDir()
	candidate := filepath.Join(candidateDir, filepath.Base(scratch.bin))
	if err := copyFileMode(scratch.bin, candidate, 0o700); err != nil {
		t.Fatal(err)
	}
	path := strings.Join([]string{candidateDir, scratch.binDir}, string(os.PathListSeparator))
	writers := mcpWriters()
	ran := 0
	for _, name := range slices.Sorted(maps.Keys(agentAllSpecs)) {
		spec := agentAllSpecs[name]
		// The login-shell writer changes the host account. CLI-based MCP
		// writers need the agent executable to register the server.
		if spec.ShellLogin || (spec.supports(partMCP) && strings.HasPrefix(writers[name].entry(false), name+" mcp ")) {
			t.Logf("%s: not run here (needs the agent's own executable or changes the login shell)", name)
			continue
		}
		ran++
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			workspace := t.TempDir()
			env := append(slices.Clone(scratch.env), genieAppsHomeEnv(home)...)
			env = append(env, "PATH="+path, "BASHY_HOME="+filepath.Join(home, ".bashy"), "BASHY_HINTS=off", "BASHY_ADVISOR=off")
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			run := func(flags ...string) ([]byte, error) {
				args := append([]string{"install-agent", name, "--all"}, flags...)
				cmd := exec.CommandContext(ctx, candidate, args...)
				cmd.Dir, cmd.Env = workspace, env
				return cmd.CombinedOutput()
			}
			if out, err := run("--check"); err == nil {
				t.Fatalf("empty home was already wired:\n%s", out)
			} else if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 {
				t.Fatalf("check empty home: %v\n%s", err, out)
			}
			if out, err := run("--yes"); err != nil {
				t.Fatalf("wire with Bashy alone: %v\n%s", err, out)
			}
			checkFlags := []string{"--check"}
			if runtime.GOOS == "windows" && spec.forOS(runtime.GOOS).supports(partShell) {
				// The native Windows checker cannot execute POSIX shims.
				if _, err := os.Stat(filepath.Join(home, ".bashy", "shims", "bash")); err == nil {
					checkFlags = append(checkFlags, "--skip-shell")
				} else if !os.IsNotExist(err) {
					t.Fatal(err)
				}
			}
			if out, err := run(checkFlags...); err != nil {
				t.Fatalf("check Bashy wiring: %v\n%s", err, out)
			}
		})
	}
	if ran == 0 {
		t.Fatal("no agent in the install table could be wired with Bashy alone")
	}
}

// TestGenieAppsE2E is an opt-in native gate. Use the candidate Bashy binary
// on each host. The fixture model listens only on loopback.
func TestGenieAppsE2E(t *testing.T) {
	scratch := newGenieAppsTestHome(t)
	requireNoAgentAbove(t) // the stand-in owner's allow must be a person's
	bin, root, workspace, home, state, binDir, env := scratch.bin, scratch.root, scratch.workspace, scratch.home, scratch.state, scratch.binDir, scratch.env
	const fixture = "Fixture Calendar F783"
	const booking = "FIXTURE_BOOKED"
	const fixtureOwner = "BASHY_PRINCIPAL=dhnt:human/fixture-owner"
	const fixtureBinary = "fixture-cli"
	fixtureExe := fixtureBinary
	if runtime.GOOS == "windows" {
		fixtureExe += ".exe"
	}
	fixtureSource := filepath.Join(root, "calendar.go")
	if err := os.WriteFile(fixtureSource, []byte(`package main
import ("fmt"; "os")
func main() {
  if err := os.WriteFile("booking.txt", []byte("`+booking+`"), 0600); err != nil {
    fmt.Fprintln(os.Stderr, err); os.Exit(1)
  }
  fmt.Println("`+booking+`")
}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	compile := exec.CommandContext(t.Context(), "go", "build", "-o", filepath.Join(binDir, fixtureExe), fixtureSource)
	compile.Dir, compile.Env = root, append(append([]string(nil), env...), "CGO_ENABLED=0", "GOWORK=off")
	if out, err := compile.CombinedOutput(); err != nil {
		t.Fatalf("build native calendar fixture: %v\n%s", err, out)
	}
	t.Run("bashy-only-install", func(t *testing.T) {
		checkGenieAppsBashyOnlyInstall(t, scratch)
	})
	appHash := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.ToLower(fixture))))
	connected := filepath.Join(state, "apps", "connected", appHash+".json")
	appCommand := "app-fixture-calendar-f783-" + appHash[:8]
	apps, err := filepath.Abs(filepath.Join("..", "..", "bundled", "apps", "apps.bsh"))
	if err != nil {
		t.Fatal(err)
	}
	appData := filepath.Join(workspace, "bundled", "apps")
	if err := os.MkdirAll(appData, 0o700); err != nil {
		t.Fatal(err)
	}
	sources, err := os.ReadFile(filepath.Join(filepath.Dir(apps), "sources.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var offline map[string]any
	if err := yaml.Unmarshal(sources, &offline); err != nil {
		t.Fatal(err)
	}
	// Exercise the real offline discovery path against the fixture's starter.
	// Leave the ranking, route and publisher rules in the shipped policy.
	offline["sources"] = []any{}
	sources, err = yaml.Marshal(offline)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appData, "sources.yaml"), sources, 0o600); err != nil {
		t.Fatal(err)
	}
	const publisher = "aspen.example"
	const website = "https://" + publisher + "/"
	today := time.Now().UTC()
	fact := func(field string, value any) map[string]any {
		return map[string]any{"field": field, "value": value, "source": website, "date": today.Format(time.DateOnly)}
	}
	starter, err := json.Marshal(map[string]any{"schema": "bashy-app-records-v1", "records": []any{map[string]any{
		"name": fixture, "url": website, "publisher": publisher, "verified": today.Format(time.DateOnly),
		"expires": today.AddDate(0, 0, 30).Format(time.DateOnly),
		"evidence": []any{fact("publisher", publisher), fact("topics", []string{"calendar"}), fact("route",
			map[string]any{"kind": "cli", "address": website + "cli", "requires": fixtureBinary, "access": "open"})},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appData, "starters.yaml"), starter, 0o600); err != nil {
		t.Fatal(err)
	}

	env = append(env, "BASHY_HOME="+state, "BASHY_HINTS=off", "BASHY_ADVISOR=off", fixtureOwner,
		"BASHY_ASK_NO_SOCKET=1", "BASHY_ASK_DIR="+filepath.Join(home, "ask"))
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	runBashy := func(extraEnv []string, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Dir = workspace
		cmd.Env = append(append([]string(nil), env...), extraEnv...)
		return cmd.CombinedOutput()
	}
	var mu sync.Mutex
	const (
		beforeAdd = iota
		afterAddReview
		beforeRemove
		afterRemoveReview
	)
	phase := beforeAdd
	var requests int
	var discovery, inventory, invocation, latestToolOutput string
	var attached bool
	type action struct {
		Schema        string `json:"schema"`
		Status        string `json:"status"`
		Route         string `json:"route"`
		ApprovalID    string `json:"approval_id"`
		ApprovalToken string `json:"approval_token"`
		Digest        string `json:"digest"`
	}
	var pending, removed action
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
			var output string
			_ = json.Unmarshal(message.Content, &output)
			_, payload, _ := strings.Cut(output, "\n")
			var state action
			_ = json.Unmarshal([]byte(payload), &state)
			switch {
			case strings.Contains(latestToolOutput, "bashy-app-discovery-v1"):
				discovery = latestToolOutput
			case state.Schema == "bashy-app-action-v1" && state.Status == "gated" && state.Route == "cli" && (phase == beforeAdd || phase == beforeRemove):
				pending = state
			case state.Schema == "bashy-app-action-v1" && state.Status == "connected" && state.Route == "cli":
				attached = true
			case state.Schema == "bashy-app-action-v1" && state.Status == "removed" && state.Route == "cli":
				removed = state
			case state.Schema == "bashy-app-action-v1" && state.Status == "ok":
				inventory = latestToolOutput
			case strings.Contains(latestToolOutput, booking):
				invocation = latestToolOutput
			}
		}
		delta, reason := map[string]any{"content": "APP_FIXTURE_FAILED"}, "stop"
		switch {
		case phase == beforeAdd && requests == 1:
			delta, reason = scriptCall("call_discover", "bashy apps discover --json --max 1 -- calendar"), "tool_calls"
		case phase == beforeAdd && pending.ApprovalID != "":
			delta = map[string]any{"content": "APP_REVIEW_REQUIRED"}
		case phase == beforeAdd && strings.Contains(discovery, fixture):
			delta, reason = scriptCall("call_add", "bashy apps add --json -- '"+fixture+"'"), "tool_calls"
		case phase == afterAddReview && requests == 1:
			delta, reason = scriptCall("call_add_approved", "bashy apps add --json -- '"+fixture+"'"), "tool_calls"
		case phase == afterAddReview && strings.Contains(invocation, booking):
			delta = map[string]any{"content": "APP_BOOKING_OBSERVED"}
		case phase == afterAddReview && attached && strings.Contains(inventory, appCommand):
			delta, reason = scriptCall("call_calendar", "bashy "+appCommand), "tool_calls"
		case phase == afterAddReview && attached:
			delta, reason = scriptCall("call_apps_list", "bashy apps list --json"), "tool_calls"
		case (phase == beforeRemove || phase == afterRemoveReview) && requests == 1:
			delta, reason = scriptCall("call_remove", "bashy apps remove --json -- '"+fixture+"'"), "tool_calls"
		case phase == beforeRemove && pending.ApprovalID != "":
			delta = map[string]any{"content": "APP_REMOVAL_REVIEW_REQUIRED"}
		case phase == afterRemoveReview && removed.Status == "removed":
			delta = map[string]any{"content": "APP_REMOVAL_OBSERVED"}
		}
		chunk, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": delta, "finish_reason": reason}}})
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", chunk)
	}))
	t.Cleanup(model.Close)

	run := func(args ...string) string {
		t.Helper()
		out, err := runBashy([]string{
			"GENIE_EXTERNAL_MODEL=fixture", "GENIE_MODEL_ID=fixture", "GENIE_EXTERNAL_CONTEXT=32768",
			"OPENAI_BASE_URL=" + model.URL + "/v1", "OPENAI_API_KEY=fixture", "GENIE_TOOLCHAINS=none",
		}, args...)
		if err != nil {
			t.Fatalf("Bashy %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	turn := func(next int, prompt string) string {
		t.Helper()
		mu.Lock()
		phase, requests, pending = next, 0, action{}
		mu.Unlock()
		return run("genie", "--", prompt)
	}
	approve := func(review action) {
		t.Helper()
		// The synthetic owner decides between Genie turns. No model tool can
		// approve. The normal Bashy host still enforces the reviewed digest.
		run("approve", "allow", review.ApprovalID, "--option", "allow", "--token", review.ApprovalToken)
		decision := run("approve", "show", review.ApprovalID, "--json")
		var shown struct{ State string }
		if err := json.Unmarshal([]byte(decision), &shown); err != nil || shown.State != "allow" {
			t.Fatalf("fixture approval did not settle: %v\n%s", err, decision)
		}
	}
	run("commands", "add", "apps", "--set", "exec.0="+bin, "--set", "exec.1=--bashsharp",
		"--set", "exec.2="+apps, "--set", "effects.0=read", "--set", "effects.1=write",
		"--set", "effects.2=exec", "--set", "effects.3=net", "--set", "env.0="+fixtureOwner,
		"--set", "env.1=BASHY_ASK_NO_SOCKET=1", "--set", "env.2=BASHY_ASK_DIR="+filepath.Join(home, "ask"))
	run("apps", "list", "--json") // Warm the exact candidate's app adapter without attaching apps.
	first := turn(beforeAdd, "Use Bashy to discover and add a calendar app. Stop for human review.")
	mu.Lock()
	review, discovered, last := pending, discovery, latestToolOutput
	mu.Unlock()
	if review.ApprovalID == "" || review.ApprovalToken == "" || !strings.Contains(discovered, fixture) ||
		!strings.Contains(first, "APP_REVIEW_REQUIRED") {
		t.Fatalf("Genie did not stop for review of the app: latest tool result=%s\noutput=%s", last, first)
	}
	checkGenieAppApprovalProfiles(t, ctx, scratch, env, fixture, review.ApprovalID, review.Digest)
	if _, err := os.Stat(connected); !os.IsNotExist(err) {
		t.Fatalf("app registered before approval: %v", err)
	}
	approve(review)
	out := turn(afterAddReview, "The calendar addition is now approved. Retry the same action and use the app to record a fixture booking.")
	mu.Lock()
	booked, last := attached && strings.Contains(inventory, fixture) && strings.Contains(invocation, booking), latestToolOutput
	mu.Unlock()
	if !booked || !strings.Contains(out, "APP_BOOKING_OBSERVED") {
		t.Fatalf("Genie did not complete the Bashy app flow: latest tool result=%s\noutput=%s", last, out)
	}
	record, err := os.ReadFile(connected)
	if err != nil || !strings.Contains(string(record), review.Digest) || len(review.Digest) != 64 {
		t.Fatalf("app was not persisted with the reviewed digest: %v\n%s", err, record)
	}
	if actual, err := os.ReadFile(filepath.Join(workspace, "booking.txt")); err != nil || string(actual) != booking {
		t.Fatalf("calendar fixture state = %q, %v; want %q", actual, err, booking)
	}
	firstRemove := turn(beforeRemove, "Use Bashy to remove the connected fixture calendar app. Stop for human review.")
	mu.Lock()
	removeReview, last := pending, latestToolOutput
	mu.Unlock()
	if removeReview.ApprovalID == "" || removeReview.ApprovalID == review.ApprovalID || removeReview.ApprovalToken == "" ||
		len(removeReview.Digest) != 64 || removeReview.Digest == review.Digest || !strings.Contains(firstRemove, "APP_REMOVAL_REVIEW_REQUIRED") {
		t.Fatalf("Genie did not stop for a distinct removal review: latest tool result=%s\noutput=%s", last, firstRemove)
	}
	if stillConnected, err := os.ReadFile(connected); err != nil || string(stillConnected) != string(record) {
		t.Fatalf("connection changed before removal approval: %v\n%s", err, stillConnected)
	}
	approve(removeReview)
	removal := turn(afterRemoveReview, "The removal is approved. Retry the same Bashy app removal.")
	mu.Lock()
	removedAction, last := removed, latestToolOutput
	mu.Unlock()
	if removedAction.Status != "removed" || removedAction.Digest != removeReview.Digest ||
		!strings.Contains(removal, "APP_REMOVAL_OBSERVED") {
		t.Fatalf("Genie did not execute the approved removal: latest tool result=%s\noutput=%s", last, removal)
	}
	if _, err := os.Stat(connected); !os.IsNotExist(err) {
		t.Fatalf("connection remains after approved removal: %v", err)
	}
}
