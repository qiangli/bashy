package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type findFixture struct {
	ctx    context.Context
	commit string // the fixture repository's head
	ghLog  string // one line per fake gh call
}

// githubFixture stands in for GitHub, offline: a fake gh on PATH answers the
// search from fixture JSON, a bashy on PATH hands `bashy gh` to it in place of
// the managed download and is the real bashy for everything else, and git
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
		"bin/gh":    "#!/bin/sh\nprintf '%s\\n' \"$*\" >>\"$TOOLBOX_FAKE_GH_LOG\"\ncat \"$TOOLBOX_FAKE_GH_JSON\"\n",
		"bin/bashy": "#!/bin/sh\nif [ \"${1:-}\" = gh ]; then shift; exec gh \"$@\"; fi\nexec '" + bashy + "' \"$@\"\n",
	})
	for _, name := range []string{"gh", "bashy"} {
		if err := os.Chmod(filepath.Join(dir, "bin", name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	fixture := findFixture{ctx: ctx, commit: git("rev-parse", "HEAD"), ghLog: filepath.Join(dir, "gh.log")}
	t.Setenv("PATH", filepath.Join(dir, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("BASHY", filepath.Join(dir, "bin", "bashy"))
	t.Setenv("TOOLBOX_FAKE_GH_JSON", results)
	t.Setenv("TOOLBOX_FAKE_GH_LOG", fixture.ghLog)
	// Approvals: a queue of this test's own, one session for the yield and
	// its resume, and no terminal to ask (the unattended agent's case).
	t.Setenv("BASHY_ASK_DIR", filepath.Join(dir, "ask"))
	t.Setenv("BASHY_SESSION_CLAIM", "toolbox-find-test")
	t.Setenv("BASHY_AGENTIC", "1")
	t.Setenv("BASHY_HINTS", "off")
	return fixture
}

// run returns stdout and the exit status; stderr goes to the test log.
func (f findFixture) run(t *testing.T, name string, args ...string) ([]byte, int) {
	t.Helper()
	cmd := exec.CommandContext(f.ctx, name, args...)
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
	Query      string
	Registered bool
	Approval   struct{ ID, Token, State, Address, Commit, Licence, Kind, Resume string }
}

// yield asks for candidate 1 with nobody to approve it.
func (f findFixture) yield(t *testing.T) pendingAdd {
	t.Helper()
	out, status := f.run(t, "./bin/toolbox", "find", "notion", "--add", "1", "--json")
	var pending pendingAdd
	if err := json.Unmarshal(out, &pending); err != nil || status != 6 {
		t.Fatalf("expected exit 6 and an approval, got exit %d: %v\n%s", status, err, out)
	}
	return pending
}

func (f findFixture) attached(t *testing.T) []detectedTool {
	t.Helper()
	out, status := f.run(t, "./bin/toolbox", "list", "--json")
	var listed struct{ Tools []detectedTool }
	if err := json.Unmarshal(out, &listed); err != nil || status != 0 {
		t.Fatalf("list: exit %d: %v\n%s", status, err, out)
	}
	return listed.Tools
}

func TestFindListsCandidates(t *testing.T) {
	f := githubFixture(t)
	// A misspelt name is searched as typed; GitHub decides what it matches.
	out, status := f.run(t, "./bin/toolbox", "find", "noton", "--json")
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
	if tools := f.attached(t); len(tools) != 0 {
		t.Fatalf("a listing attached %v", tools)
	}
}

func TestFindAddWithoutApprovalAddsNothing(t *testing.T) {
	f := githubFixture(t)
	// Registering toolbox declares its effects to bashy; the add still asks.
	if _, status := f.run(t, "./register.sh"); status != 0 {
		t.Fatalf("register.sh exited %d", status)
	}
	pending := f.yield(t)
	approval := pending.Approval
	if pending.Registered || approval.ID == "" || approval.Token == "" || approval.State != "pending" ||
		approval.Address != "https://github.com/acme/notion-skill" || approval.Commit != f.commit ||
		approval.Licence != "MIT" || approval.Kind != "skill" {
		t.Fatalf("approval: %+v (fixture commit %s)", pending, f.commit)
	}
	// The approval a person reads names the address, commit, licence and kind.
	out, _ := f.run(t, "bashy", "approve", "show", approval.ID, "--json")
	for _, named := range []string{approval.Address, f.commit, "MIT", "skill", approval.Token} {
		if !bytes.Contains(out, []byte(named)) {
			t.Fatalf("the approval does not name %q:\n%s", named, out)
		}
	}
	// Claiming a yes that nobody gave is not an approval.
	if _, status := f.run(t, "./bin/toolbox", "find", "notion", "--add", "1", "--confirm="+approval.Token+":yes", "--json"); status != 6 {
		t.Fatalf("an unapproved resume exited %d, want 6", status)
	}
	if tools := f.attached(t); len(tools) != 0 {
		t.Fatalf("added without an approval: %v", tools)
	}
	// A denial is final: the resume fails and still adds nothing.
	f.run(t, "bashy", "approve", "deny", approval.ID)
	if _, status := f.run(t, "./bin/toolbox", "find", "notion", "--add", "1", "--confirm="+approval.Token+":yes", "--json"); status != 1 {
		t.Fatalf("a denied resume exited %d, want 1", status)
	}
	if tools := f.attached(t); len(tools) != 0 {
		t.Fatalf("added after a denial: %v", tools)
	}
}

func TestFindAddApprovedResumeRegistersPinnedCommit(t *testing.T) {
	f := githubFixture(t)
	approval := f.yield(t).Approval
	if _, status := f.run(t, "bashy", "approve", "allow", approval.ID); status != 0 {
		t.Fatalf("approve allow exited %d", status)
	}
	// The add refuses a repository that is not at the approved commit.
	moved := strings.Repeat("0", 40)
	if _, status := f.run(t, "./bin/toolbox", "add", approval.Address, "--commit", moved, "--json"); status != 1 || len(f.attached(t)) != 0 {
		t.Fatalf("an add at another commit exited %d, want 1 and nothing attached", status)
	}
	resume := []string{"find", "notion", "--add", "1", "--confirm=" + approval.Token + ":yes", "--json"}
	if want := "toolbox " + strings.Join(resume[:len(resume)-1], " "); approval.Resume != want {
		t.Fatalf("resume line %q, want %q", approval.Resume, want)
	}
	out, status := f.run(t, "./bin/toolbox", resume...)
	if status != 0 {
		t.Fatalf("approved resume exited %d\n%s", status, out)
	}
	record := decodeTool(t, out)
	if !record.Registered || record.Granted || record.Name != "notion-skill" || record.Kind != "skill" ||
		record.Address != approval.Address || record.Commit != f.commit || record.Licence != "MIT" {
		t.Fatalf("registered record: %+v (fixture commit %s)", record, f.commit)
	}
	tools := f.attached(t)
	if len(tools) != 1 || tools[0].Name != "notion-skill" || tools[0].Commit != f.commit || tools[0].Granted {
		t.Fatalf("attached: %+v", tools)
	}
	// The allow is spent: the same answer does not run the add a second time.
	if _, status := f.run(t, "./bin/toolbox", resume...); status != 6 {
		t.Fatalf("a spent approval exited %d, want 6", status)
	}
}
