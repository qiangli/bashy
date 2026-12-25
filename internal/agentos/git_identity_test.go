package agentos

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// Story fb38816864b6: author and committer are separate, for a whole commit
// and for one of some paths, and an amended commit keeps its author.
func TestGitCommitKeepsCommitterApart(t *testing.T) {
	host, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no host git")
	}
	home := t.TempDir()
	for k, v := range map[string]string{
		"HOME": home, "USERPROFILE": home, "XDG_CONFIG_HOME": home, "GIT_CONFIG_NOSYSTEM": "1",
		"GIT_AUTHOR_NAME": "Env", "GIT_AUTHOR_EMAIL": "env@e", "GIT_COMMITTER_NAME": "Com", "GIT_COMMITTER_EMAIL": "com@e",
	} {
		t.Setenv(k, v)
	}
	repo := t.TempDir()
	t.Chdir(repo)
	if out, err := exec.Command(host, "init", "-q", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	step := func(body, want string, args ...string) {
		t.Helper()
		if err := os.WriteFile("a", []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, argv := range [][]string{{"add", "a"}, args} {
			cmd := gitCmd()
			var out bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetErr(&out)
			cmd.SetArgs(argv)
			if err := cmd.Execute(); err != nil {
				t.Fatalf("%v: %v\n%s", argv, err, out.String())
			}
		}
		got, err := exec.Command(host, "log", "-1", "--format=%an <%ae> | %cn <%ce>").Output()
		if err != nil || strings.TrimSpace(string(got)) != want {
			t.Errorf("%v: %q %v, want %q", args, strings.TrimSpace(string(got)), err, want)
		}
	}
	step("1", "Env <env@e> | Com <com@e>", "commit", "-q", "-m", "1")
	step("2", "Env <env@e> | Com <com@e>", "commit", "-q", "-m", "2", "--", "a")
	step("3", "Flag <f@e> | Com <com@e>", "commit", "-q", "--author-name", "Flag", "--author-email", "f@e", "-m", "3", "--", "a")
	step("4", "Flag <f@e> | Com <com@e>", "commit", "-q", "--amend", "-c", "user.name=Conf", "-m", "4")
}
