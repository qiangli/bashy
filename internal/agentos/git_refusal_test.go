package agentos

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	outgit "github.com/qiangli/yoke/git"
)

type gitEntry struct {
	Mode    fs.FileMode
	Content string
}

// Include empty directories, symlink targets and the entire .git directory,
// even loose objects and lock files which status would miss.
func gitFolder(t *testing.T, root string) map[string]gitEntry {
	t.Helper()
	files := map[string]gitEntry{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		entry := gitEntry{Mode: info.Mode()}
		switch {
		case info.Mode().IsRegular():
			data, e := os.ReadFile(path)
			if e != nil {
				return e
			}
			entry.Content = string(data)
		case info.Mode()&fs.ModeSymlink != 0:
			entry.Content, err = os.Readlink(path)
		}
		files[path] = entry
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestGitRefusalEveryVerb(t *testing.T) {
	// The version probe is handled directly by the root command.
	verbs := append(outgit.ExecCommands(), "version")
	for _, cmd := range gitCmd().Commands() {
		verbs = append(verbs, cmd.Name())
	}
	for verb := range gitRefusalHints {
		verbs = append(verbs, verb)
	}
	slices.Sort(verbs)
	repo := gitGlobalsRepo(t)
	const option = "--unknown-option"
	for _, verb := range slices.Compact(verbs) {
		t.Run(verb, func(t *testing.T) {
			before := gitFolder(t, repo)
			out, msg, code := runGitDoor(t, repo, verb, option)
			if !maps.Equal(before, gitFolder(t, repo)) {
				t.Errorf("repository changed")
			}
			if code == 0 || !strings.Contains(msg, option) || !strings.Contains(msg, "nothing was changed") || !strings.HasSuffix(strings.TrimSpace(msg), externalAdvice) || strings.Contains(msg, "host git") {
				t.Errorf("exit %d stdout %q stderr %q", code, out, msg)
			}
		})
	}
}

func TestGitRefusalHints(t *testing.T) {
	repo := gitGlobalsRepo(t)
	for _, tc := range []struct {
		args         []string
		option, hint string
	}{
		{[]string{"archive", "--format=zip", "HEAD"}, "--format", "bashy git archive --format=tar"},
		{[]string{"commit", "--dry-run", "-a", "-m", "preview"}, "--dry-run", "bashy git add"},
		{[]string{"config", "--local", "user.name", "unused"}, "--local", "bashy git config user.name"},
		{[]string{"config", "--list"}, "--list", "bashy git config -f FILE"},
		{[]string{"commit", "--only"}, "--only", ""},
		{[]string{"commit", "-Z"}, "-Z", ""},
		{[]string{"--namespace=space", "status"}, "--namespace", ""},
		{[]string{"diff", "--word-diff", "HEAD..HEAD"}, "--word-diff", ""},
	} {
		before := gitFolder(t, repo)
		_, msg, code := runGitDoor(t, repo, tc.args...)
		if !maps.Equal(before, gitFolder(t, repo)) || code == 0 || !strings.Contains(msg, tc.option) || !strings.Contains(msg, "nothing was changed") || !strings.Contains(msg, tc.hint) || !strings.HasSuffix(strings.TrimSpace(msg), externalAdvice) {
			t.Errorf("%v: exit %d %q", tc.args, code, msg)
		}
	}
}

const externalAdvice = "git --external=true ... runs the system's git"

func TestGitExternalPlacement(t *testing.T) {
	for _, a := range [][]string{{"--external=true", "version"}, {"version", "--external=true"}} {
		out, msg, code := runGitDoor(t, t.TempDir(), a...)
		if code != 0 || !strings.HasPrefix(out, "git version ") || strings.Contains(out, "bashy") {
			t.Errorf("%v: %d %q %q", a, code, out, msg)
		}
	}
	for _, a := range [][]string{{gitNeverExternal, "unknown"}, {gitNeverExternal, "--external=true", "version"}, {"version", "--external=true", gitNeverExternal}} {
		_, msg, code := runGitDoor(t, t.TempDir(), a...)
		if code == 0 || strings.Contains(msg, externalAdvice) {
			t.Errorf("%v: %d %q", a, code, msg)
		}
	}
}

func TestGitHelpShowsCompatibilityFlag(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"commit", "--help"}, {"status", "--help"}} {
		out, msg, code := runGitDoor(t, t.TempDir(), args...)
		if code != 0 || out == "" || !strings.Contains(out+msg, "--external=true") || !strings.Contains(out+msg, "protections do not apply") {
			t.Errorf("%v: exit %d %q %q", args, code, out, msg)
		}
	}
}

func TestGitNativeVersion(t *testing.T) {
	pipVersion := regexp.MustCompile(`^git version (\d+)\.(\d+)(?:\.(\d+))?.*$`)
	for _, verb := range []string{"--version", "version"} {
		out, msg, code := runGitDoor(t, t.TempDir(), verb)
		if code != 0 || out != "git version 2.0.0 (bashy)\n" {
			t.Errorf("%s: %d %q %q", verb, code, out, msg)
		}
		if strings.Count(out, "\n") != 1 || !pipVersion.MatchString(strings.TrimSuffix(out, "\n")) {
			t.Errorf("%s: expected one version line readable by pip, got %q", verb, out)
		}
	}
}
