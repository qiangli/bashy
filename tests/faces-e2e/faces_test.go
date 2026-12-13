//go:build e2e

package facese2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"go/build"
	"html"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	viewSchema = "dhnt.view/v1"
	rerun      = "Rerun BASHY_BIN=/path/to/bashy go test -tags e2e -count=1 ./tests/faces-e2e/"
)

func TestFacesE2E(t *testing.T) {
	bin := os.Getenv("BASHY_BIN")
	if bin == "" {
		t.Skip("Set BASHY_BIN to a built bashy binary. " + rerun)
	}
	bin, err := filepath.Abs(bin)
	if err != nil {
		t.Fatalf("resolve BASHY_BIN: %v. %s", err, rerun)
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("resolve checkout for CLI fixtures: %v. %s", err, rerun)
	}
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	if err := os.Mkdir(repo, 0o700); err != nil {
		t.Fatalf("create fixture repo: %v. %s", err, rerun)
	}
	config := filepath.Join(home, "config")
	commands := filepath.Join(home, "commands")
	// Meet's adapter uses the installed Go toolchain and cached modules.
	// Keep its writable build cache and every Bashy store inside the fixture.
	moduleCache := os.Getenv("GOMODCACHE")
	if moduleCache == "" {
		gopath, _, _ := strings.Cut(build.Default.GOPATH, string(os.PathListSeparator))
		if gopath == "" {
			t.Fatalf("Go module cache is unknown. Set GOMODCACHE to the cache used to build Bashy. %s", rerun)
		}
		moduleCache = filepath.Join(gopath, "pkg", "mod")
	}
	env := []string{
		"HOME=" + home, "USERPROFILE=" + home, "TMPDIR=" + home, "TEMP=" + home,
		"BASHY_HOME=" + filepath.Join(home, "state"),
		"BASHY_COMMANDS_DIR=" + commands,
		"BASHY_ADAPTERS_ROOT=" + root, "BASHY_ADAPTER_INPROC=1",
		"XDG_CONFIG_HOME=" + config, "XDG_DATA_HOME=" + filepath.Join(home, "data"),
		"XDG_CACHE_HOME=" + filepath.Join(home, "cache"),
		"BASHY_PRINCIPAL=faces-person", "BASHY_HINTS=off", "BASHY_OFFLINE=1",
		"BASHY_SPRINT_ANNOUNCE=0",
		"PATH=" + strings.Join([]string{filepath.Join(build.Default.GOROOT, "bin"), "/usr/bin", "/bin"}, string(os.PathListSeparator)),
		"GOMODCACHE=" + moduleCache, "GOCACHE=" + filepath.Join(home, "go-cache"),
		"GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "GOENV=off", "GOFLAGS=-mod=readonly",
		"GIT_CONFIG_NOSYSTEM=1", "GIT_ALLOW_PROTOCOL=file",
	}
	if root := os.Getenv("SYSTEMROOT"); root != "" {
		env = append(env, "SYSTEMROOT="+root)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	command := func(args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Dir, cmd.Env = repo, env
		return cmd
	}
	run := func(t *testing.T, args ...string) string {
		t.Helper()
		var stderr bytes.Buffer
		cmd := command(args...)
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("bashy %s failed: %v\n%s%s\n%s", strings.Join(args, " "), err, out, &stderr, rerun)
		}
		return string(out)
	}

	const (
		sprintTitle = "Faces review <b>x</b>"
		storyOne    = "Draft the release notes"
		storyTwo    = "Review the release notes"
		room        = "Faces review room"
		alice       = "faces-alice"
		bob         = "faces-bob"
		app         = "faces-greeting"
		wish        = "Update the sample greeting"
	)
	run(t, "git", "init", "-q")
	var sprint struct {
		Result struct {
			Number int    `json:"sprint"`
			UUID   string `json:"uuid"`
		}
	}
	raw := run(t, "sprint", "add", sprintTitle, "--json")
	if err := json.Unmarshal([]byte(raw), &sprint); err != nil || sprint.Result.Number <= 0 || sprint.Result.UUID == "" {
		t.Fatalf("sprint add returned no sprint number or UUID: %v\n%s\n%s", err, raw, rerun)
	}
	for _, story := range []string{storyOne, storyTwo} {
		run(t, "todo", "add", story, "--sprint", strconv.Itoa(sprint.Result.Number))
	}
	for _, agent := range []string{alice, bob} {
		run(t, "agent", "add", agent, "--tool", "codex", "--model", "gpt5.6-sol")
	}
	run(t, "meet", "open", "--board", "--topic", room, "--participant", alice, "--participant", bob)

	source, prepared := filepath.Join(home, "source"), filepath.Join(home, "prepared")
	writeFixture(t, filepath.Join(source, "contract.bsh"), "@effects(\"read\")\n")
	writeFixture(t, filepath.Join(source, "public", "index.html"), "<p>Hello, world!</p>\n")
	writeFixture(t, filepath.Join(prepared, "contract.bsh"), "@effects(\"read\")\n")
	writeFixture(t, filepath.Join(prepared, "public", "index.html"), "<p>Hello, faces!</p>\n")
	run(t, "app", "add", app, "--type", "shaped", "--source", source)
	var candidate struct{ ID, Status string }
	raw = run(t, "shape", "wish", app, wish, "--from", prepared, "--json")
	if err := json.Unmarshal([]byte(raw), &candidate); err != nil || candidate.ID == "" || candidate.Status != "ready" {
		t.Errorf("shape wish did not create a ready candidate: %v\n%s\n%s", err, raw, rerun)
	}

	ui := func(t *testing.T, args []string, flags ...string) string {
		t.Helper()
		return run(t, append(append([]string{"ui"}, args...), flags...)...)
	}
	pages := make(map[string]string)
	var sprintTerminal string
	for _, face := range []struct {
		key          string
		args, values []string
	}{
		{"sprint", []string{"sprint", "board"}, []string{sprintTitle}},
		{"meet", []string{"meet", "list"}, []string{room, alice, bob}},
		{"shape", []string{"shape", "status", "--all"}, []string{app, wish, candidate.ID}},
		{"agent", []string{"agent", "list"}, []string{alice, bob}},
	} {
		terminal := ui(t, face.args)
		page := ui(t, face.args, "--surface=web")
		pages[face.key] = page
		checkHTML(t, face.key, page)
		for _, value := range face.values {
			if !strings.Contains(terminal, value) || !strings.Contains(page, html.EscapeString(value)) {
				t.Errorf("%s face is missing %q (terminal=%t, web=%t). %s", face.key, value,
					strings.Contains(terminal, value), strings.Contains(page, html.EscapeString(value)), rerun)
			}
		}
		assertSchema(t, strings.Join(face.args, " "), ui(t, face.args, "--json"))
		if face.key == "sprint" {
			sprintTerminal = terminal
			if strings.Contains(page, "<b>x</b>") {
				t.Errorf("sprint web face rendered title markup. %s", rerun)
			}
			for surface, output := range map[string]string{"terminal": terminal, "web": html.UnescapeString(page)} {
				_, belowTitle, _ := strings.Cut(output, sprintTitle)
				if !strings.Contains(belowTitle, storyOne) || !strings.Contains(belowTitle, storyTwo) {
					t.Errorf("sprint %s face did not list both stories under %q. Check bashy sprint board --json. %s", surface, sprintTitle, rerun)
				}
			}
		}
	}

	t.Run("shaped override", func(t *testing.T) {
		sprintArgs := []string{"sprint", "board"}
		run(t, "ui", "shape", "sprint", "board", "--set", "hide=uuid")
		for _, surface := range []struct{ flag, original, title string }{
			{"--surface=terminal", sprintTerminal, sprintTitle},
			{"--surface=web", pages["sprint"], html.EscapeString(sprintTitle)},
		} {
			shaped := ui(t, sprintArgs, surface.flag)
			if shaped == surface.original || !strings.Contains(surface.original, sprint.Result.UUID) ||
				strings.Contains(shaped, sprint.Result.UUID) || !strings.Contains(shaped, surface.title) {
				t.Errorf("sprint %s shape failed to hide the UUID while preserving the title. Check bashy ui shape sprint board --show. %s", surface.flag, rerun)
			}
		}
		run(t, "ui", "shape", "sprint", "board", "--undo")
		terminal, page := ui(t, sprintArgs), ui(t, sprintArgs, "--surface=web")
		if terminal != sprintTerminal || page != pages["sprint"] {
			t.Errorf("undo did not restore the original terminal and web bytes. %s", rerun)
		}
	})

	t.Run("realistic default push", func(t *testing.T) {
		started := time.Now()
		openSprints := []string{sprintTitle}
		doneSprints := make([]string, 0, 250)
		for i := 1; i <= 299; i++ {
			column := "done"
			if i > 250 {
				column = "backlog"
				if i%2 == 0 {
					column = "doing"
				}
			}
			title := fmt.Sprintf("Fixture sprint %03d %s", i, column)
			run(t, "sprint", "add", title, "--column", column, "--epic", "Fixture epic", "--primary-goal", "Fixture goal")
			if column == "done" {
				doneSprints = append(doneSprints, title)
			} else {
				openSprints = append(openSprints, title)
			}
		}
		const threadMarker = "Long sprint history entry"
		comment := strings.Repeat(threadMarker+" ", 4200)
		for _, offset := range []int{0, 1, 2, 251} {
			for i := 0; i < 6; i++ {
				run(t, "sprint", "comment", strconv.Itoa(sprint.Result.Number+offset), comment)
			}
		}

		// The certification profile exposes the native JSON envelope before
		// the front door projects it into a graph (which omits the threads).
		cmd := command("sprint", "board", "--json")
		cmd.Env = append(cmd.Env, "VSC_PROFILE=cert")
		full, err := cmd.Output()
		if err != nil || len(full) <= 2<<20 || !bytes.Contains(full, []byte(threadMarker)) {
			t.Fatalf("full sprint board has %d bytes, want over 2 MiB with the thread: %v. %s", len(full), err, rerun)
		}

		openRooms := []string{room}
		abandonedRooms := make([]string, 0, 50)
		for i := 1; i < 60; i++ {
			topic := fmt.Sprintf("Fixture room %03d", i)
			run(t, "meet", "open", "--board", "--topic", topic, "--participant", alice, "--participant", bob)
			if i > 50 {
				openRooms = append(openRooms, topic)
			} else {
				// Abandon archives a room without spawning a secretary.
				run(t, "meet", "abandon", strconv.Itoa(len(openRooms)+1))
				abandonedRooms = append(abandonedRooms, topic)
			}
		}
		t.Logf("seeded 300 sprints and 60 rooms in %s (full sprint board: %d bytes)", time.Since(started).Round(time.Second), len(full))

		var mu sync.Mutex
		var paths []string
		bodies := make(map[string]string)
		hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet && r.URL.Path == "/api/v1/profile" {
				fmt.Fprint(w, `{"id":"faces-person"}`)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			paths = append(paths, r.URL.Path)
			if r.Method != http.MethodPut || r.Header.Get("Authorization") != "Bearer faces-token" ||
				r.Header.Get("Content-Type") != "application/json" {
				t.Errorf("invalid hub request for %s: method=%s, bearer token matched=%t, content type=%q. %s",
					r.URL.Path, r.Method, r.Header.Get("Authorization") == "Bearer faces-token", r.Header.Get("Content-Type"), rerun)
			}
			var payload struct {
				ContentType string `json:"content_type"`
				Body        string `json:"body"`
			}
			key := strings.TrimPrefix(r.URL.Path, "/api/v1/content/view/")
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.ContentType != "text/html" ||
				payload.Body == "" || len(payload.Body) > 262144 {
				t.Errorf("invalid %s push payload: decode=%v, content type=%q, body=%d bytes. %s",
					key, err, payload.ContentType, len(payload.Body), rerun)
			}
			bodies[key] = payload.Body
		}))
		defer hub.Close()
		writeFixture(t, filepath.Join(config, "outpost", "agent.json"),
			fmt.Sprintf(`{"cloudbox":{"portal_url":%q,"token":"faces-token"}}`, hub.URL+"/"))

		// The scheduled push has no explicit user or stamped principal.
		seedEnv := env
		defer func() { env = seedEnv }()
		env = slices.DeleteFunc(slices.Clone(env), func(entry string) bool { return strings.HasPrefix(entry, "BASHY_PRINCIPAL=") })
		want := []string{"sprint-done", "sprint", "meet", "shape"}
		var dry struct {
			Result []struct {
				Key, Status string
				Size        int
			}
		}
		raw := run(t, "ui", "push", "--default", "--dry-run", "--json")
		if err := json.Unmarshal([]byte(raw), &dry); err != nil || len(dry.Result) != len(want) {
			t.Fatalf("invalid default dry run: %v\n%s\n%s", err, raw, rerun)
		}
		for i, page := range dry.Result {
			if page.Key != want[i] || page.Status != "dry-run" || page.Size <= 0 || page.Size >= 262144 {
				t.Errorf("unexpected dry-run page %+v (want %s under 262144 bytes). %s", page, want[i], rerun)
			}
			t.Logf("%s dry run: %d bytes", page.Key, page.Size)
		}
		run(t, "ui", "push", "--default")
		run(t, "ui", "push", "--default")
		sprintWeb := ui(t, []string{"sprint", "board", "--brief", "--column", "doing,backlog"}, "--surface=web")
		if suffix := "view: " + hub.URL + "/view/sprint\n"; !strings.HasSuffix(ui(t, []string{"sprint", "board"}), suffix) {
			t.Errorf("sprint terminal output lacks its final published view link %q. %s", suffix, rerun)
		}
		mu.Lock()
		defer mu.Unlock()
		for i := range want {
			want[i] = "/api/v1/content/view/" + want[i]
		}
		if !slices.Equal(paths, want) {
			t.Errorf("hub requests across dry run, push and digest skip = %q, want %q. %s", paths, want, rerun)
		}
		doneLink := "Done sprints: " + hub.URL + "/view/sprint-done"
		for key, page := range bodies {
			if key == "sprint" {
				// The expected done URL is literal text, with no fetch or script.
				page = strings.Replace(page, "<pre>"+doneLink+"</pre>", "", 1)
			}
			checkHTML(t, key, page)
		}
		if sprintWeb != bodies["sprint"] {
			t.Errorf("published sprint page differs from the web surface. %s", rerun)
		}
		if page := bodies["sprint-done"]; strings.Count(page, `<th scope="col">`) != 1 || !strings.Contains(page, `<th scope="col">title</th>`) {
			t.Errorf("done page must have one title column. %s", rerun)
		}
		checkValues := func(key string, present bool, values ...string) {
			t.Helper()
			for _, value := range values {
				if strings.Contains(bodies[key], html.EscapeString(value)) != present {
					t.Errorf("%s page: want presence of %q to be %t. %s", key, value, present, rerun)
				}
			}
		}
		checkValues("sprint", true, openSprints...)
		checkValues("sprint", true, storyOne, storyTwo, doneLink)
		checkValues("sprint", false, threadMarker, doneSprints[0])
		checkValues("sprint-done", true, doneSprints...)
		checkValues("sprint-done", false, sprintTitle, storyOne, threadMarker, "Fixture epic", "Fixture goal")
		checkValues("meet", true, openRooms...)
		checkValues("meet", false, abandonedRooms...)
		checkValues("shape", true, wish, candidate.ID)
	})

	t.Run("MCP stdio", func(t *testing.T) {
		today := filepath.Join(root, "examples", "today")
		card, err := os.ReadFile(filepath.Join(today, "card.html"))
		if err != nil {
			t.Fatalf("read Today card: %v. %s", err, rerun)
		}
		writeFixture(t, filepath.Join(commands, "card.html"), string(card))
		run(t, "commands", "add", "today", "--set", "exec.0="+bin, "--set", "exec.1=--bashsharp",
			"--set", "exec.2="+filepath.Join(today, "today.bsh"), "--set", "ui=card.html", "--set", "effects.0=read")
		run(t, "commands", "add", "faces-data", "--set", "exec.0="+bin, "--set", "exec.1=shape",
			"--set", "exec.2=status", "--set", "exec.3=--all", "--set", "effects.0=read")
		wantRaw := run(t, "faces-data", "--json")
		checkMCP(t, ctx, command("mcp", "serve", "--tools", "faces-data,today"), wantRaw, string(card))
	})
}

func writeFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("create fixture directory for %s: %v. %s", filepath.Base(path), err, rerun)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write fixture %s: %v. %s", filepath.Base(path), err, rerun)
	}
}

func assertSchema(t *testing.T, label, raw string) {
	t.Helper()
	var doc struct{ Schema string }
	if err := json.Unmarshal([]byte(raw), &doc); err != nil || doc.Schema != viewSchema {
		t.Errorf("%s view schema = %q, want %q (decode: %v). %s", label, doc.Schema, viewSchema, err, rerun)
	}
}

var externalScript = regexp.MustCompile(`<script\b[^>]*\bsrc\s*=`)

func checkHTML(t *testing.T, label, page string) {
	t.Helper()
	lower := strings.ToLower(strings.TrimSpace(page))
	if !strings.HasPrefix(lower, "<!doctype html>") || !strings.HasSuffix(lower, "</html>") ||
		strings.Count(lower, "<!doctype html>") != 1 || strings.Count(lower, "<html") != 1 || strings.Count(lower, "</html>") != 1 {
		t.Errorf("%s web face is not one HTML document. %s", label, rerun)
	}
	if externalScript.MatchString(lower) || strings.Contains(lower, "http://") || strings.Contains(lower, "https://") {
		t.Errorf("%s web face contains an external URL or script source. %s", label, rerun)
	}
}

func checkMCP(t *testing.T, ctx context.Context, cmd *exec.Cmd, wantRaw, todayCard string) {
	t.Helper()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	client := mcp.NewClient(&mcp.Implementation{Name: "faces-e2e", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatalf("connect bashy MCP over stdio: %v\n%s\n%s", err, &stderr, rerun)
	}
	defer session.Close()
	list, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("MCP tools/list: %v. %s", err, rerun)
	}
	uris := make(map[string]string)
	for _, tool := range list.Tools {
		ui, _ := tool.Meta["ui"].(map[string]any)
		uris[tool.Name], _ = ui["resourceUri"].(string)
	}
	for tool, want := range map[string]string{"faces-data": "ui://bashy/view", "today": "ui://bashy/today"} {
		if uris[tool] != want {
			t.Errorf("MCP tool %s resource URI = %q, want %q. %s", tool, uris[tool], want, rerun)
		}
	}
	today, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: "ui://bashy/today"})
	if err != nil || len(today.Contents) != 1 || today.Contents[0].Text != todayCard {
		t.Errorf("MCP today resource did not return its own card (read: %v). %s", err, rerun)
	}

	result, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: "faces-data", Arguments: map[string]any{"args": []string{"--json"}},
	})
	if err != nil || result.IsError {
		t.Fatalf("MCP faces-data --json failed: %v (%+v). %s", err, result, rerun)
	}
	doc, err := json.Marshal(result.Meta[viewSchema])
	if err != nil {
		t.Errorf("encode MCP view metadata: %v. %s", err, rerun)
	}
	assertSchema(t, "MCP faces-data metadata", string(doc))
	if len(result.Content) != 1 {
		t.Errorf("MCP faces-data returned %d content blocks, want one text block. %s", len(result.Content), rerun)
		return
	}
	content, ok := result.Content[0].(*mcp.TextContent)
	// A command without its own UI answers with the command-result
	// envelope, as before the view existed: the CLI's JSON is its stdout.
	var envelope struct {
		Stdout string `json:"stdout"`
	}
	if !ok || json.Unmarshal([]byte(content.Text), &envelope) != nil || envelope.Stdout != wantRaw {
		t.Errorf("MCP faces-data text is not the unchanged command result carrying the CLI JSON as stdout. %s", rerun)
	}
}
