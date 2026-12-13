package main

// The read-only release preflight (scripts/verify-local-release-gate.sh) runs
// the Go receipt verifier from the candidate checkout. Port of
// test_preflight_offline_approved_note_and_tampering and
// test_preflight_uses_host_tools_despite_agent_shell_shims.

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func copyRepoFile(t *testing.T, from, to string) {
	t.Helper()
	data, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, data, fi.Mode().Perm()); err != nil {
		t.Fatal(err)
	}
}

// The release preflight (scripts/verify-local-release-gate.sh) is documented to
// run on GitHub's Linux runner (release.yml preflight, shell: bash) with the
// host tools: there `git fetch` writes .git/FETCH_HEAD and `git notes show`
// works. A macOS dev box that installed bashy's agent-shell shims
// (`bashy install-agent`) prepends ~/.bashy/shims to every agent session's
// PATH, where `bash` execs bashy in AgentOS mode and the script's `git` calls
// are then served by bashy's in-process pure-Go git engine instead of the host
// git: `git fetch` answers "Already up to date." without writing
// .git/FETCH_HEAD, so `git rev-parse FETCH_HEAD` fails and the gate exits 1
// with "local gate notes differ from manager-approved commit" even for a
// correct, approved candidate. The preflight tests therefore pin the host bash
// and host git of the release runner instead of trusting the caller's PATH.
const releaseHostPath = "/bin:/usr/bin"

// fakeInProcessGit stands in for bashy's in-process pure-Go git engine:
// `rev-parse HEAD` and `status` are served, `fetch` answers without writing
// .git/FETCH_HEAD, and everything else is refused. If the preflight ever
// inherits the caller's PATH again, this fake makes it fail exactly as it
// failed on the macOS dev box.
const fakeInProcessGit = `#!/bin/sh
case "$1" in
    rev-parse)
        if [ "$2" = HEAD ]; then
            echo "$COMMIT"
            exit 0
        fi
        echo "fatal: ambiguous argument '$2': unknown revision or path not in the working tree." >&2
        exit 128
        ;;
    status) exit 0 ;;
    fetch) echo 'Already up to date.'; exit 0 ;;
    *) echo "git $1: not served by the native git engine" >&2; exit 1 ;;
esac
`

// releaseRunnerPath is the runner's host tools plus the Go that builds the
// receipt verifier (scripts/go-tool.sh).
func releaseRunnerPath(t *testing.T) string {
	t.Helper()
	goBinary, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go for the receipt verifier")
	}
	return releaseHostPath + string(os.PathListSeparator) + filepath.Dir(goBinary)
}

// withEnv is dict(env, **overrides) on an os.Environ-style list.
func withEnv(env []string, overrides ...string) []string {
	out := make([]string, 0, len(env)+len(overrides))
	for _, kv := range env {
		key, _, _ := strings.Cut(kv, "=")
		replaced := false
		for _, override := range overrides {
			if strings.HasPrefix(override, key+"=") {
				replaced = true
			}
		}
		if !replaced {
			out = append(out, kv)
		}
	}
	return append(out, overrides...)
}

type preflightFixture struct {
	*receiptFixture
	notesCommit string
}

// newPreflightFixture is a clean candidate checkout carrying the approved
// local-gate note, with origin pointing at itself: the state release.yml
// verifies.
func newPreflightFixture(t *testing.T) *preflightFixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the preflight script runs on the Linux release runner")
	}
	hostGit := which("git", releaseRunnerPath(t))
	if hostGit == "" {
		t.Skip("no host git for the preflight fixture")
	}
	f := newReceiptFixture(t)
	env := withEnv(gitEnv(), "PATH="+releaseRunnerPath(t))
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(hostGit, args...)
		cmd.Dir, cmd.Env = f.root, env
		var stderr strings.Builder
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git %s failed: %v: %s", args[0], err, stderr.String())
		}
		return strings.TrimSpace(string(out))
	}
	repo := repoRoot(t)
	run("init", "-q", "-b", "main")
	// The preflight runs the Go receipt verifier from the candidate checkout.
	for _, name := range []string{"scripts/verify-local-release-gate.sh", "scripts/go-tool.sh"} {
		copyRepoFile(t, filepath.Join(repo, name), filepath.Join(f.root, name))
	}
	entries, err := os.ReadDir(filepath.Join(repo, "tools/release"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			copyRepoFile(t, filepath.Join(repo, "tools/release", e.Name()), filepath.Join(f.root, "tools/release", e.Name()))
		}
	}
	write(t, filepath.Join(f.root, ".gitignore"), "/bin/\n")
	run("add", ".")
	run("commit", "-qm", "fixture candidate")
	f.commit = run("rev-parse", "HEAD")
	f.set([]string{"commit"}, f.commit)
	for _, name := range lockedFiles {
		sum, _ := Digest(filepath.Join(f.root, name))
		f.set([]string{"locks", name}, sum)
	}
	note := filepath.Join(t.TempDir(), "receipt.json")
	write(t, note, MustDumps(f.record, DumpOptions{}))
	run("notes", "--ref=refs/notes/bashy-local-gates", "add", "-F", note, f.commit)
	notesCommit := run("rev-parse", "refs/notes/bashy-local-gates")
	run("remote", "add", "origin", f.root)
	return &preflightFixture{f, notesCommit}
}

// runReleaseGate runs the preflight the way release.yml does: the release
// runner's host bash, and a PATH holding that runner's host tools — never the
// caller's PATH, which may carry bashy's agent-shell shims.
func (f *preflightFixture) runReleaseGate(t *testing.T, ambient []string, evidenceCommit string) (stderr string, err error) {
	t.Helper()
	bash := which("bash", releaseRunnerPath(t))
	if bash == "" {
		t.Skip("no host bash for the preflight")
	}
	cmd := exec.Command(bash, "scripts/verify-local-release-gate.sh")
	cmd.Dir = f.root
	cmd.Env = withEnv(ambient, "PATH="+releaseRunnerPath(t), "COMMIT="+f.commit,
		"LOCAL_GATE_EVIDENCE_COMMIT="+evidenceCommit, "GOWORK=off")
	var captured strings.Builder
	cmd.Stderr = &captured
	_, err = cmd.Output()
	return captured.String(), err
}

func TestPreflightOfflineApprovedNoteAndTampering(t *testing.T) {
	f := newPreflightFixture(t)
	if stderr, err := f.runReleaseGate(t, gitEnv(), f.notesCommit); err != nil {
		t.Fatalf("preflight failed: %v:\n%s", err, stderr)
	}
	stderr, err := f.runReleaseGate(t, gitEnv(), strings.Repeat("f", 40))
	if err == nil {
		t.Fatal("preflight accepted an unapproved notes commit")
	}
	if !strings.Contains(stderr, "local gate notes differ from manager-approved commit") {
		t.Fatalf("tampered preflight failed for another reason:\n%s", stderr)
	}
}

func TestPreflightUsesHostToolsDespiteAgentShellShims(t *testing.T) {
	// The macOS dev box runs agent sessions with ~/.bashy/shims first on
	// PATH: `bash` there execs bashy in AgentOS mode and `git` inside the
	// script is served by the in-process pure-Go engine, which does not
	// write FETCH_HEAD. The preflight must still run under the release
	// runner's host bash and host git.
	f := newPreflightFixture(t)
	shims := t.TempDir()
	write(t, filepath.Join(shims, "bash"), "#!/bin/sh\nexit 127\n")
	write(t, filepath.Join(shims, "git"), fakeInProcessGit)
	for _, name := range []string{"bash", "git"} {
		if err := os.Chmod(filepath.Join(shims, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	ambient := withEnv(gitEnv(), "PATH="+shims+string(os.PathListSeparator)+os.Getenv("PATH"))
	if stderr, err := f.runReleaseGate(t, ambient, f.notesCommit); err != nil {
		t.Fatalf("preflight inherited the caller's PATH shims: %v:\n%s", err, stderr)
	}
}
