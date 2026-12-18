package agentos

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Documented git flags agents reached for and bashy git refused (umbrella
// todo bfdd5763, from ~/.bashy/wishes/flags.jsonl): commit -F, config --get,
// merge/pull --ff-only, fetch --tags, push --tags. Each behaves as git's
// documentation says.
func TestGitAgentFlags(t *testing.T) {
	root := t.TempDir()
	origin := filepath.Join(root, "origin")
	clone := filepath.Join(root, "clone")
	run := func(t *testing.T, cwd string, args ...string) (string, error) {
		t.Helper()
		prev, _ := os.Getwd()
		if cwd != "" {
			if err := os.Chdir(cwd); err != nil {
				t.Fatal(err)
			}
		}
		defer func() { _ = os.Chdir(prev) }()
		cmd := gitCmd()
		buf := &bytes.Buffer{}
		cmd.SetOut(buf)
		cmd.SetErr(buf)
		cmd.SetArgs(args)
		err := cmd.Execute()
		return buf.String(), err
	}
	must := func(t *testing.T, cwd string, args ...string) string {
		t.Helper()
		out, err := run(t, cwd, args...)
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return out
	}
	who := []string{"--author-name", "T", "--author-email", "t@example.com"}
	must(t, "", "init", origin)
	if err := os.WriteFile(filepath.Join(origin, "a"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	must(t, origin, "add", "a")

	// commit -F FILE takes the message from the file; -m with -F is refused.
	msg := filepath.Join(root, "msg.txt")
	if err := os.WriteFile(msg, []byte("message from a file\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := run(t, origin, append([]string{"commit", "-m", "x", "-F", msg}, who...)...); err == nil {
		t.Fatalf("-m with -F accepted: %s", out)
	}
	must(t, origin, append([]string{"commit", "-F", msg}, who...)...)
	if log := must(t, origin, "log", "-1"); !strings.Contains(log, "message from a file") {
		t.Fatalf("commit -F message missing: %s", log)
	}

	// config --get KEY reads like config KEY.
	must(t, origin, "config", "user.name", "Agent Example")
	if got := strings.TrimSpace(must(t, origin, "config", "--get", "user.name")); got != "Agent Example" {
		t.Fatalf("config --get: %q", got)
	}

	must(t, origin, "tag", "v1")
	must(t, "", "clone", origin, clone)

	// merge --ff-only fast-forwards; with --no-ff it is refused.
	if err := os.WriteFile(filepath.Join(origin, "b"), []byte("b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	must(t, origin, "add", "b")
	must(t, origin, append([]string{"commit", "-m", "second"}, who...)...)
	must(t, origin, "tag", "v2")
	if out, err := run(t, clone, "merge", "--ff-only", "--no-ff", "origin/main"); err == nil {
		t.Fatalf("--ff-only with --no-ff accepted: %s", out)
	}

	// pull --ff-only and fetch --tags bring the second commit and tag v2.
	must(t, clone, "pull", "--ff-only")
	must(t, clone, "fetch", "--tags")
	if tags := must(t, clone, "tag"); !strings.Contains(tags, "v2") {
		t.Fatalf("fetch --tags did not bring v2: %q", tags)
	}
	if out, err := run(t, clone, "fetch", "--tags", "--no-tags"); err == nil {
		t.Fatalf("--tags with --no-tags accepted: %s", out)
	}

	// push --tags sends a tag made in the clone to the origin.
	must(t, clone, "tag", "v3")
	must(t, clone, "push", "--tags")
	if tags := must(t, origin, "tag"); !strings.Contains(tags, "v3") {
		t.Fatalf("push --tags did not send v3: %q", tags)
	}
}
