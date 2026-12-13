package main

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// Git runs one git command in dir ("" for none) and returns its trimmed
// stdout. The poller only uses what bashy's native git serves: clone, fetch,
// rev-parse, log --first-parent, reset --hard and status --porcelain.
type Git func(ctx context.Context, dir string, args ...string) (string, error)

// CommandGit runs git as argv followed by the arguments: {"bashy", "git"}
// on the gate host, so no host git is needed.
func CommandGit(argv ...string) Git {
	return func(ctx context.Context, dir string, args ...string) (string, error) {
		full := append([]string{}, argv[1:]...)
		if dir != "" {
			full = append(full, "-C", dir)
		}
		full = append(full, args...)
		cmd := exec.CommandContext(ctx, argv[0], full...)
		// Plain output: no agent hints, no reduced or rewritten paths.
		cmd.Env = append(os.Environ(), "BASHY_HINTS=off", "BASHY_AGENTIC=0", "BASHY_OUTPUT_REDUCE=off", "GIT_TERMINAL_PROMPT=0")
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			detail := strings.TrimSpace(stderr.String())
			if detail == "" {
				detail = strings.TrimSpace(stdout.String())
			}
			return "", fmt.Errorf("%s %s: %w: %s", strings.Join(argv, " "), strings.Join(args, " "), err, detail)
		}
		return strings.TrimSpace(stdout.String()), nil
	}
}

var fullSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

// mirror clones url into dir on first use and fetches origin after that.
func (p *Poller) mirror(ctx context.Context, name, url string) (string, error) {
	dir := filepath.Join(p.Root, "repos", name)
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
			return "", err
		}
		// A failed clone can leave a partial directory that blocks the next one.
		if err := os.RemoveAll(dir); err != nil {
			return "", err
		}
		if _, err := p.Git(ctx, "", "clone", url, dir); err != nil {
			return "", fmt.Errorf("%w\n  fix: check that %s is reachable and readable from this host (network, credentials), or name another URL for %s", err, url, name)
		}
		return dir, nil
	}
	if _, err := p.Git(ctx, dir, "fetch", "origin"); err != nil {
		return "", fmt.Errorf("%w\n  fix: check the network and the credentials for %s; if the mirror is damaged, delete %s and it is cloned again", err, url, dir)
	}
	return dir, nil
}

// checkout makes a fresh working tree of the mirror at commit: a copy of the
// mirror's .git and a hard reset, which needs nothing from the network.
func (p *Poller) checkout(ctx context.Context, mirror, commit, dst string) error {
	if err := copyTree(filepath.Join(mirror, ".git"), filepath.Join(dst, ".git")); err != nil {
		return fmt.Errorf("copy %s: %w\n  fix: free disk space under %s", mirror, err, p.Root)
	}
	if _, err := p.Git(ctx, dst, "reset", "--hard", commit); err != nil {
		return err
	}
	head, err := p.Git(ctx, dst, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if head != commit {
		return fmt.Errorf("checkout %s: HEAD is %s, wanted %s", dst, head, commit)
	}
	dirty, err := p.Git(ctx, dst, "status", "--porcelain")
	if err != nil {
		return err
	}
	if dirty != "" {
		return fmt.Errorf("checkout %s is not clean after reset --hard: %s", dst, dirty)
	}
	return nil
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := entry.Info()
		if err != nil {
			return err
		}
		switch {
		case entry.IsDir():
			return os.MkdirAll(target, 0o755)
		case info.Mode()&fs.ModeSymlink != 0:
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		case !info.Mode().IsRegular():
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		// World-readable: the image's unprivileged user reads the tree.
		return os.WriteFile(target, data, info.Mode().Perm()|0o644)
	})
}

// siblingURL names a sibling repository next to the bashy remote:
// https://github.com/qiangli/bashy -> https://github.com/qiangli/yoke.
func siblingURL(remote, name string) string {
	trimmed := strings.TrimRight(remote, "/")
	suffix := ""
	if strings.HasSuffix(trimmed, ".git") {
		trimmed, suffix = strings.TrimSuffix(trimmed, ".git"), ".git"
	}
	cut := strings.LastIndexAny(trimmed, "/:\\")
	return trimmed[:cut+1] + name + suffix
}

var (
	pseudoVersion = regexp.MustCompile(`[-.][0-9]{14}-([0-9a-f]{12})$`)
	githubRemote  = regexp.MustCompile(`github\.com[:/]+([^/]+)/([^/]+?)(?:\.git)?/?$`)
)

// modulePin reads the version go.mod requires for module and returns the git
// revision it names: the commit prefix of a pseudo-version, else the tag.
func modulePin(gomod, module string) (string, error) {
	for _, line := range strings.Split(gomod, "\n") {
		fields := strings.Fields(strings.TrimPrefix(strings.TrimSpace(line), "require "))
		if len(fields) < 2 || fields[0] != module {
			continue
		}
		version := strings.TrimSuffix(fields[1], "+incompatible")
		if m := pseudoVersion.FindStringSubmatch(version); m != nil {
			return m[1], nil
		}
		return version, nil
	}
	return "", fmt.Errorf("go.mod does not require %s", module)
}
