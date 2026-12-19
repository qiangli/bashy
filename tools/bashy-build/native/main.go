// Command native is a separately staged, rootless Bashy self-build runner.
// No arbitrary command, mounts, environment forwarding or engine fallback.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

type config struct {
	Source, Bashy, SDK, Modules, Commit, Output, SDKDigest string
}

var sha = regexp.MustCompile("^[0-9a-f]{64}$")
var revision = regexp.MustCompile("^[0-9a-f]{40}$")

func main() {
	var c config
	flag.StringVar(&c.Source, "source", "", "clean Bashy checkout")
	flag.StringVar(&c.Bashy, "bashy", "", "locked bootstrap binary")
	flag.StringVar(&c.SDK, "go", "", "preloaded Go SDK directory")
	flag.StringVar(&c.Modules, "modules", "", "preloaded Go module cache")
	flag.StringVar(&c.Commit, "commit", "", "full candidate SHA")
	flag.StringVar(&c.Output, "out", "", "new artifact path")
	flag.StringVar(&c.SDKDigest, "go-sha256", "", "trusted SDK tree digest")
	measure := flag.String("measure-sdk", "", "print the SDK digest during trusted preload")
	flag.Parse()
	if *measure != "" {
		d, err := treeDigest(*measure)
		if err != nil {
			fail(err)
		}
		fmt.Println(d)
		return
	}
	if err := run(c, flag.Args()); err != nil {
		fail(err)
	}
}

func fail(err error) { fmt.Fprintln(os.Stderr, "native-build:", err); os.Exit(1) }

func fileDigest(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Hash file paths, modes and bytes in lexical order. SDK links or special
// files are not portable inputs. The trusted digest comes from preload.
func treeDigest(root string) (string, error) {
	h := sha256.New()
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("non-regular SDK entry %s", path)
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		sum, err := fileDigest(path)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%q %o %s\n", filepath.ToSlash(rel), info.Mode().Perm(), sum)
		return nil
	})
	return hex.EncodeToString(h.Sum(nil)), err
}

func (c *config) validate() error {
	if !revision.MatchString(c.Commit) || !sha.MatchString(c.SDKDigest) || c.Output == "" {
		return fmt.Errorf("require commit, pinned SDK digest and output")
	}
	for _, p := range []*string{&c.Source, &c.Modules, &c.SDK, &c.Bashy} {
		if *p == "" {
			return fmt.Errorf("require source, modules, go and bashy")
		}
		abs, err := filepath.Abs(*p)
		if err != nil {
			return err
		}
		abs, err = filepath.EvalSymlinks(abs)
		if err != nil {
			return err
		}
		info, err := os.Stat(abs)
		if err != nil {
			return err
		}
		if abs == "/" || (p == &c.Bashy && !info.Mode().IsRegular()) || (p != &c.Bashy && !info.IsDir()) {
			return fmt.Errorf("invalid input %s", abs)
		}
		*p = abs
	}
	if _, err := os.Lstat(c.Output); !os.IsNotExist(err) {
		return fmt.Errorf("output must not exist: %s", c.Output)
	}
	parent, err := filepath.Abs(filepath.Dir(c.Output))
	if err != nil {
		return err
	}
	parent, err = filepath.EvalSymlinks(parent)
	if err != nil {
		return err
	}
	for _, input := range []string{c.Source, c.Modules, c.SDK} {
		rel, e := filepath.Rel(input, parent)
		if e != nil || filepath.IsLocal(rel) {
			return fmt.Errorf("output inside input tree %s", input)
		}
	}
	lock, err := os.ReadFile(filepath.Join(c.Source, "tools/bashy-build/image.lock"))
	if err != nil {
		return err
	}
	sum, err := fileDigest(c.Bashy)
	if err != nil {
		return err
	}
	if !strings.Contains("\n"+string(lock)+"\n", "\nbashy_sha256="+sum+"\n") {
		return fmt.Errorf("Bashy does not match image.lock")
	}
	sum, err = treeDigest(c.SDK)
	if err != nil {
		return err
	}
	if sum != c.SDKDigest {
		return fmt.Errorf("SDK digest mismatch")
	}
	return nil
}

// Only the scratch tree is writable. The build's module selections and
// helper-tool cache use explicit paths outside the frozen checkout.
func environment(commit string) []string {
	return []string{"PATH=/usr/local/go/bin:/bin", "HOME=/tmp/home", "TMPDIR=/tmp", "LANG=C", "TZ=UTC",
		"BASHY=/bashy", "BASHY_OFFLINE=1", "BASHY_BUILD_OFFLINE=1", "BASHY_TOOL_CACHE=/tmp/tools",
		"GOROOT=/usr/local/go", "GO=/usr/local/go/bin/go", "GOMODCACHE=/modules", "GOCACHE=/tmp/build", "GOPATH=/tmp/gopath",
		"GOWORK=off", "GOENV=off", "GOPROXY=off", "GONOPROXY=none", "GOVCS=*:off", "GOTOOLCHAIN=local",
		"GOMAXPROCS=2", "GOFLAGS=-p=2", "CGO_ENABLED=0", "CANDIDATE=" + commit}
}

const buildScript = `set -eu
mkdir -p /tmp/home
test "$(/bashy git rev-parse HEAD)" = "$CANDIDATE"
dirty=$(/bashy git status --porcelain --untracked-files=all)
test -z "$dirty"
/usr/local/go/bin/go mod verify
/usr/local/go/bin/go -C tools/releaseeligibility mod verify
/bashy dag --quiet --no-journal build-bashy-scratch BASHY_SCRATCH_GOARCH=amd64 BASHY_SCRATCH_ARTIFACT=/tmp/bashy-linux-amd64 BUILD_ID="${CANDIDATE:0:7}"
`
