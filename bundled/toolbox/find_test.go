package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type findFixture struct {
	ctx     context.Context
	commit  string // the fixture repository's head
	ghLog   string // one line per fake gh call
	results string
}

// githubFixture stands in for GitHub, offline: a fake gh on PATH answers the
// search from fixture JSON, a bashy on PATH hands `bashy gh` to it in place of
// the managed download and delegates other commands to isolatedToolbox, and git
// resolves https://github.com/acme/ to a local repository holding one skill.
func githubFixture(t *testing.T) findFixture {
	t.Helper()
	ctx := isolatedToolbox(t)
	dir := t.TempDir()
	bashy, err := exec.LookPath("bashy")
	if err != nil {
		t.Skip("bashy is not on PATH")
	}
	repo := filepath.Join(dir, "git", "acme", "notion-skill")
	fixtureFiles(t, repo, map[string]string{
		"SKILL.md": "---\nname: notion-skill\ndescription: Fixture skill.\n---\n",
		"LICENSE":  "MIT\n",
	})
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=fixture", "GIT_AUTHOR_EMAIL=fixture@example.test",
			"GIT_COMMITTER_NAME=fixture", "GIT_COMMITTER_EMAIL=fixture@example.test")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "--quiet")
	git("add", ".")
	git("commit", "--quiet", "-m", "fixture")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url.file://"+filepath.ToSlash(filepath.Join(dir, "git", "acme"))+"/.insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://github.com/acme/")

	results := filepath.Join(dir, "search.json")
	fixtureFiles(t, dir, map[string]string{
		"search.json": `{"total_count":2,"items":[
{"html_url":"https://github.com/acme/notion-skill","owner":{"login":"acme"},"license":{"spdx_id":"MIT"},"pushed_at":"2026-11-20T10:00:00Z","archived":false,"stargazers_count":42},
{"html_url":"https://github.com/acme/old-notion","owner":{"login":"acme"},"license":null,"pushed_at":"2020-01-02T03:04:05Z","archived":true,"stargazers_count":7}]}`,
		"bin/gh":    "#!/bin/sh\nprintf '%s\\n' \"$*\" >>\"$TOOLBOX_FAKE_GH_LOG\"\nif [ \"$1\" = auth ]; then exit \"${TOOLBOX_FAKE_GH_AUTH_STATUS:-0}\"; fi\ncat \"$TOOLBOX_FAKE_GH_JSON\"\n",
		"bin/bashy": "#!/bin/sh\nif [ \"${1:-}\" = gh ]; then shift; exec gh \"$@\"; fi\nexec '" + bashy + "' \"$@\"\n",
	})
	for _, name := range []string{"gh", "bashy"} {
		if err := os.Chmod(filepath.Join(dir, "bin", name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	fixture := findFixture{ctx: ctx, commit: git("rev-parse", "HEAD"), ghLog: filepath.Join(dir, "gh.log"), results: results}
	t.Setenv("PATH", filepath.Join(dir, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("BASHY", filepath.Join(dir, "bin", "bashy"))
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("TOOLBOX_FAKE_GH_AUTH_STATUS", "0")
	t.Setenv("GITHUB_API_URL", "http://127.0.0.1:1")
	t.Setenv("TOOLBOX_FAKE_GH_JSON", results)
	t.Setenv("TOOLBOX_FAKE_GH_LOG", fixture.ghLog)
	return fixture
}

// run returns stdout and the exit status; stderr goes to the test log.
func runFixture(t *testing.T, ctx context.Context, name string, args ...string) ([]byte, int) {
	t.Helper()
	cmd := exec.CommandContext(ctx, name, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	t.Logf("%s %v: %v\n%s%s", name, args, err, out, stderr.Bytes())
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return out, exit.ExitCode()
	}
	if err != nil {
		t.Fatal(err)
	}
	return out, 0
}

type pendingAdd struct {
	Query, Approval, Address, Commit, Licence, Kind string
	Registered                                      bool
}

// yield asks for candidate 1 with nobody to approve it.
func (f findFixture) yield(t *testing.T) pendingAdd {
	t.Helper()
	out, status := runFixture(t, f.ctx, "./bin/toolbox", "find", "notion", "--add", "1", "--json")
	var pending pendingAdd
	if err := json.Unmarshal(out, &pending); err != nil || status != 6 {
		t.Fatalf("expected exit 6 and an approval, got exit %d: %v\n%s", status, err, out)
	}
	return pending
}

func attachedTools(t *testing.T, ctx context.Context) []detectedTool {
	t.Helper()
	out, status := runFixture(t, ctx, "./bin/toolbox", "list", "--json")
	var listed struct{ Tools []detectedTool }
	if err := json.Unmarshal(out, &listed); err != nil || status != 0 {
		t.Fatalf("list: exit %d: %v\n%s", status, err, out)
	}
	return listed.Tools
}

func TestFindListsCandidates(t *testing.T) {
	f := githubFixture(t)
	// A misspelt name is searched as typed; GitHub decides what it matches.
	out, status := runFixture(t, f.ctx, "./bin/toolbox", "find", "noton", "--json")
	var listing struct {
		SchemaVersion string `json:"schema_version"`
		Query         string
		Candidates    []map[string]any
	}
	if err := json.Unmarshal(out, &listing); err != nil || status != 0 {
		t.Fatalf("find: exit %d: %v\n%s", status, err, out)
	}
	if listing.SchemaVersion != "bashy-toolbox-v1" || listing.Query != "noton" || len(listing.Candidates) != 2 {
		t.Fatalf("listing: %s", out)
	}
	want := []map[string]any{
		{"address": "https://github.com/acme/notion-skill", "owner": "acme", "licence": "MIT", "pushed": "2026-11-20T10:00:00Z", "archived": false, "stars": 42.0},
		{"address": "https://github.com/acme/old-notion", "owner": "acme", "licence": "", "pushed": "2020-01-02T03:04:05Z", "archived": true, "stars": 7.0},
	}
	if got, expected := fmt.Sprint(listing.Candidates), fmt.Sprint(want); got != expected {
		t.Fatalf("candidates:\n got %s\nwant %s", got, expected)
	}
	log, err := os.ReadFile(f.ghLog)
	if err != nil || !strings.Contains(string(log), "search/repositories") || !strings.Contains(string(log), "q=noton") {
		t.Fatalf("the search did not go through bashy gh: %v\n%s", err, log)
	}
	if tools := attachedTools(t, f.ctx); len(tools) != 0 {
		t.Fatalf("a listing attached %v", tools)
	}
}

func TestFindWithGitHubToken(t *testing.T) {
	for _, name := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		t.Run(name, func(t *testing.T) {
			f := githubFixture(t)
			t.Setenv(name, "fixture")
			t.Setenv("TOOLBOX_FAKE_GH_AUTH_STATUS", "1")
			toolbox(t, f.ctx, "find", "notion", "--json")
			log, err := os.ReadFile(f.ghLog)
			if err != nil || !strings.HasPrefix(string(log), "api ") || bytes.Contains(log, []byte("auth status")) {
				t.Fatalf("expected one managed gh search: %v\n%s", err, log)
			}
		})
	}
}

func TestFindWithoutGitHubLogin(t *testing.T) {
	f := githubFixture(t)
	t.Setenv("TOOLBOX_FAKE_GH_AUTH_STATUS", "1")
	fixture, err := os.ReadFile(f.results)
	if err != nil {
		t.Fatal(err)
	}
	const query = "notion MCP language:TypeScript"
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/search/repositories" ||
			r.URL.Query().Get("per_page") != "10" || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected public search request: %s %s", r.Method, r.URL)
		}
		switch q := r.URL.Query().Get("q"); q {
		case query:
			w.Write(fixture)
		case "rate limited":
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `{"message":"API rate limit exceeded"}`)
		default:
			t.Errorf("unexpected query %q", q)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(host.Close)
	t.Setenv("GITHUB_API_URL", host.URL)
	public := toolbox(t, f.ctx, "find", query, "--json")
	checkFailure := func(query, message string) {
		t.Helper()
		out, err := exec.CommandContext(f.ctx, "./bin/toolbox", "find", query, "--json").CombinedOutput()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(string(out), message) {
			t.Fatalf("expected exit 1 and %q: %v\n%s", message, err, out)
		}
	}
	checkFailure("rate limited", "error: search GitHub: API rate limit exceeded")
	host.Close()
	checkFailure(query, "error: search GitHub: Get ")
	log, err := os.ReadFile(f.ghLog)
	if err != nil || strings.Count(string(log), "auth status") != 3 || strings.Contains(string(log), "search/repositories") {
		t.Fatalf("unauthenticated search called gh api: %v\n%s", err, log)
	}
	t.Setenv("TOOLBOX_FAKE_GH_AUTH_STATUS", "0")
	if managed := toolbox(t, f.ctx, "find", query, "--json"); !bytes.Equal(public, managed) {
		t.Fatalf("public and managed search differ\npublic: %s\nmanaged: %s", public, managed)
	}
}

func TestFindAddWithoutApprovalAddsNothing(t *testing.T) {
	f := githubFixture(t)
	// Registering toolbox declares its effects to bashy; the add still asks.
	if _, status := runFixture(t, f.ctx, "./register.sh"); status != 0 {
		t.Fatalf("register.sh exited %d", status)
	}
	out, status := runFixture(t, f.ctx, "bashy", "toolbox", "find", "notion", "--add", "1", "--json")
	var pending pendingAdd
	if err := json.Unmarshal(out, &pending); err != nil || status != 6 {
		t.Fatalf("registered toolbox exited %d: %v\n%s", status, err, out)
	}
	if pending.Registered || pending.Approval == "" ||
		pending.Address != "https://github.com/acme/notion-skill" || pending.Commit != f.commit ||
		pending.Licence != "MIT" || pending.Kind != "skill" {
		t.Fatalf("approval: %+v (fixture commit %s)", pending, f.commit)
	}
	checkApproval(t, f.ctx, pending.Approval, "add "+pending.Address,
		[]string{"address:" + pending.Address, "commit:" + f.commit, "licence:MIT", "kind:skill", "effects:read,write,exec,net"}, nil)
	if repeat := f.yield(t); repeat.Approval != pending.Approval {
		t.Fatalf("retry raised another approval: %+v", repeat)
	}
	if tools := attachedTools(t, f.ctx); len(tools) != 0 {
		t.Fatalf("added without an approval: %v", tools)
	}
	decideApproval(t, f.ctx, "deny", pending.Approval)
	if _, status := runFixture(t, f.ctx, "./bin/toolbox", "find", "notion", "--add", "1", "--json"); status != 1 {
		t.Fatalf("a denied retry exited %d, want 1", status)
	}
	if tools := attachedTools(t, f.ctx); len(tools) != 0 {
		t.Fatalf("added after a denial: %v", tools)
	}
}

func TestFindAddRequiresTypedApproval(t *testing.T) {
	f := githubFixture(t)
	checkUnsupportedApproval(t, f.ctx, "find", "notion", "--add", "1", "--json")
	if tools := attachedTools(t, f.ctx); len(tools) != 0 {
		t.Fatalf("older Bashy added %v", tools)
	}
}

func TestFindAddApprovedResumeRegistersPinnedCommit(t *testing.T) {
	f := githubFixture(t)
	pending := f.yield(t)
	decideApproval(t, f.ctx, "allow", pending.Approval)
	// The add refuses a repository that is not at the approved commit.
	moved := strings.Repeat("0", 40)
	if _, status := runFixture(t, f.ctx, "./bin/toolbox", "add", pending.Address, "--commit", moved, "--json"); status != 1 || len(attachedTools(t, f.ctx)) != 0 {
		t.Fatalf("an add at another commit exited %d, want 1 and nothing attached", status)
	}
	resume := []string{"find", "notion", "--add", "1", "--json"}
	out, status := runFixture(t, f.ctx, "./bin/toolbox", resume...)
	if status != 0 {
		t.Fatalf("approved resume exited %d\n%s", status, out)
	}
	record := decodeTool(t, out)
	if !record.Registered || record.Granted || record.Name != "notion-skill" || record.Kind != "skill" ||
		record.Address != pending.Address || record.Commit != f.commit || record.Licence != "MIT" {
		t.Fatalf("registered record: %+v (fixture commit %s)", record, f.commit)
	}
	tools := attachedTools(t, f.ctx)
	if len(tools) != 1 || tools[0].Name != "notion-skill" || tools[0].Commit != f.commit || tools[0].Granted {
		t.Fatalf("attached: %+v", tools)
	}
	// Removing the installed tool does not restore the spent approval.
	toolbox(t, f.ctx, "rm", record.Name)
	if again := f.yield(t); again.Approval == pending.Approval {
		t.Fatal("a second add reused the spent approval")
	}
}
