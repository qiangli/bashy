package agentos

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
)

func TestGitTagSort(t *testing.T) {
	git := findGitForTagParity()
	dir := t.TempDir()
	t.Chdir(dir)
	repo, err := gogit.PlainInit(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	worktree, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	signature := func(day int) *object.Signature {
		return &object.Signature{
			Name: "Test", Email: "test@example.com",
			When: time.Date(2024, time.January, day, 12, 0, 0, 0, time.UTC),
		}
	}
	const (
		a = "v1.10"
		b = "v1.2"
		c = "v1.2-rc.10"
		d = "v1.2-rc.2"
		e = "v2.0"
		f = "v2.1"
	)
	for _, tag := range []struct {
		name              string
		commitDay, tagDay int
	}{
		{a, 1, 7}, {b, 1, 6}, {c, 4, 0},
		{d, 3, 0}, {e, 4, 0}, {f, 5, 0},
	} {
		hash, err := worktree.Commit(tag.name, &gogit.CommitOptions{
			Author: signature(10 - tag.commitDay), Committer: signature(tag.commitDay),
			AllowEmptyCommits: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		var options *gogit.CreateTagOptions
		if tag.tagDay != 0 {
			options = &gogit.CreateTagOptions{Tagger: signature(tag.tagDay), Message: tag.name}
		}
		if _, err := repo.CreateTag(tag.name, hash, options); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "empty"))
	t.Setenv("GIT_CONFIG_COUNT", "0")

	for _, tc := range []struct {
		name string
		keys []string
		want []string
	}{
		{"refname", []string{"refname"}, []string{a, b, c, d, e, f}},
		{"-refname", []string{"-refname"}, []string{f, e, d, c, b, a}},
		{"version:refname", []string{"version:refname"}, []string{b, d, c, a, e, f}},
		{"-version:refname", []string{"-version:refname"}, []string{f, e, a, c, d, b}},
		{"v:refname", []string{"v:refname"}, []string{b, d, c, a, e, f}},
		{"-v:refname", []string{"-v:refname"}, []string{f, e, a, c, d, b}},
		{"creatordate", []string{"creatordate"}, []string{d, c, e, f, b, a}},
		{"-creatordate", []string{"-creatordate"}, []string{a, b, f, c, e, d}},
		{"taggerdate", []string{"taggerdate"}, []string{c, d, e, f, b, a}},
		{"-taggerdate", []string{"-taggerdate"}, []string{a, b, c, d, e, f}},
		{"committerdate", []string{"committerdate"}, []string{a, b, d, c, e, f}},
		{"-committerdate", []string{"-committerdate"}, []string{f, c, e, d, a, b}},
		{"last-key-primary", []string{"-v:refname", "taggerdate"}, []string{f, e, c, d, b, a}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"tag"}
			for _, key := range tc.keys {
				args = append(args, "--sort="+key)
			}
			checkGitTagSort(t, git, args, args, tc.want)
		})
	}

	// An annotated tag with a newer target still has an empty committerdate.
	head, err := repo.Head()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateTag("v1.0", head.Hash(), &gogit.CreateTagOptions{
		Tagger: signature(2), Message: "newer target",
	}); err != nil {
		t.Fatal(err)
	}
	args := []string{"tag", "--sort=committerdate", "--list=v1.*"}
	gitArgs := []string{"tag", "--sort=committerdate", "--list", "v1.*"}
	want := []string{"v1.0", a, b, d, c}
	t.Run("annotated-target", func(t *testing.T) {
		checkGitTagSort(t, git, args, gitArgs, want)
	})
	t.Run("subdirectory", func(t *testing.T) {
		subdir := filepath.Join(dir, "subdir")
		if err := os.Mkdir(subdir, 0o755); err != nil {
			t.Fatal(err)
		}
		t.Chdir(subdir)
		checkGitTagSort(t, git, args, gitArgs, want)
	})
	t.Run("unsupported-key", func(t *testing.T) {
		cmd := gitCmd()
		cmd.SetOut(&bytes.Buffer{})
		cmd.SetErr(&bytes.Buffer{})
		cmd.SetArgs([]string{"tag", "--sort=x"})
		err := cmd.Execute()
		if err == nil || !strings.Contains(err.Error(), `unsupported sort key "x"; supported: refname, version:refname (v:refname), creatordate, taggerdate, committerdate, each optionally prefixed with -`) {
			t.Fatalf("expected supported sort keys in error, got %v", err)
		}
	})
}

func findGitForTagParity() string {
	tryGit := func(path string) string {
		git, err := exec.LookPath(path)
		if err != nil {
			return ""
		}
		out, err := exec.Command(git, "--version").CombinedOutput()
		if err != nil || strings.Contains(strings.ToLower(string(out)), "bashy") {
			return ""
		}
		return git
	}

	if git := tryGit("/usr/bin/git"); git != "" {
		return git
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		path, err := filepath.Abs(filepath.Join(dir, "git"))
		if err == nil {
			if git := tryGit(path); git != "" {
				return git
			}
		}
	}
	return ""
}

func checkGitTagSort(t *testing.T, git string, args, gitArgs, want []string) {
	t.Helper()
	got := runGitTagSort(t, args)
	if !slices.Equal(got, want) {
		t.Fatalf("bashy git %v = %v, want %v", args, got, want)
	}
	t.Run("git-parity", func(t *testing.T) {
		if git == "" {
			t.Skip("real git executable unavailable")
		}
		out, err := exec.Command(git, gitArgs...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", gitArgs, err, out)
		}
		if real := strings.Fields(string(out)); !slices.Equal(got, real) {
			t.Fatalf("bashy git %v = %v, real git = %v", args, got, real)
		}
	})
}

func runGitTagSort(t *testing.T, args []string) []string {
	t.Helper()
	cmd := gitCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs(args)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("bashy git %v: %v\n%s", args, err, &out)
	}
	return strings.Fields(out.String())
}
