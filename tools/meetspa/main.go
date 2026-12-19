// Command meetspa materializes the exact Meet dependency graph from pinned
// registry source archives. Only preload may contact the registry. There is
// no dependency resolution, lifecycle script or package manager at build time.
package main

import (
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/qiangli/yoke/pkg/artifact"
	"gopkg.in/yaml.v3"
)

type pin struct {
	Spec    string `yaml:"specifier"`
	Version string
}
type snapshot struct {
	Dependencies map[string]string
	Optional     map[string]string `yaml:"optionalDependencies"`
}
type pkg struct {
	Resolution struct{ Integrity string }
	CPU, OS    []string
}
type lock struct {
	Version   string `yaml:"lockfileVersion"`
	Importers map[string]struct {
		Dependencies map[string]pin
		Dev          map[string]pin `yaml:"devDependencies"`
	}
	Packages  map[string]pkg
	Snapshots map[string]snapshot
}
type archive struct{ name, version, digest string }
type graph struct {
	links    map[string]map[string]string
	archives map[string]archive
}

var validName = regexp.MustCompile(`^(@[a-zA-Z0-9_~-][a-zA-Z0-9_.~-]*/)?[a-zA-Z0-9_~-][a-zA-Z0-9_.~-]*$`)
var validVersion = regexp.MustCompile(`^[0-9][a-zA-Z0-9.+~-]*$`)

func readGraph(web string) (*graph, error) {
	b, err := os.ReadFile(filepath.Join(web, "pnpm-lock.yaml"))
	if err != nil {
		return nil, err
	}
	var l lock
	if err := yaml.Unmarshal(b, &l); err != nil {
		return nil, err
	}
	if l.Version != "9.0" {
		return nil, fmt.Errorf("unsupported Meet lock version %q", l.Version)
	}
	root, ok := l.Importers["."]
	if !ok {
		return nil, fmt.Errorf("missing root importer")
	}
	var m struct{ Dependencies, DevDependencies map[string]string }
	b, err = os.ReadFile(filepath.Join(web, "package.json"))
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	g := &graph{map[string]map[string]string{"": {}}, map[string]archive{}}
	var visit func(string, string, string, bool) error
	visit = func(parent, name, version string, optional bool) error {
		raw, _, _ := strings.Cut(version, "(")
		if !validName.MatchString(name) || !validVersion.MatchString(raw) {
			return fmt.Errorf("unsupported dependency %s@%s", name, version)
		}
		key := name + "@" + version
		p, ok := l.Packages[name+"@"+raw]
		if !ok {
			return fmt.Errorf("no pin for %s", key)
		}
		cpu := runtime.GOARCH
		if cpu == "amd64" {
			cpu = "x64"
		}
		platform := runtime.GOOS
		if platform == "windows" {
			platform = "win32"
		}
		if (len(p.CPU) > 0 && !slices.Contains(p.CPU, cpu)) || (len(p.OS) > 0 && !slices.Contains(p.OS, platform)) {
			if optional {
				return nil
			}
			return fmt.Errorf("required %s not available on this platform", key)
		}
		g.links[parent][name] = key
		if _, ok := g.links[key]; ok {
			return nil
		}
		s, ok := l.Snapshots[key]
		if !ok {
			return fmt.Errorf("missing snapshot %s", key)
		}
		algo, integrity, _ := strings.Cut(p.Resolution.Integrity, "-")
		digest, err := base64.StdEncoding.DecodeString(integrity)
		if algo != "sha512" || err != nil || len(digest) != sha512.Size {
			return fmt.Errorf("invalid integrity for %s", key)
		}
		g.archives[key] = archive{name, raw, hex.EncodeToString(digest)}
		g.links[key] = map[string]string{}
		for n, v := range s.Dependencies {
			if err := visit(key, n, v, false); err != nil {
				return err
			}
		}
		for n, v := range s.Optional {
			if err := visit(key, n, v, true); err != nil {
				return err
			}
		}
		return nil
	}
	for i, pins := range []map[string]pin{root.Dependencies, root.Dev} {
		want := []map[string]string{m.Dependencies, m.DevDependencies}[i]
		if len(want) != len(pins) {
			return nil, fmt.Errorf("package.json differs from lock")
		}
		for n, x := range pins {
			if expected, ok := want[n]; !ok || expected != x.Spec {
				return nil, fmt.Errorf("%s changed since lock", n)
			}
			if err := visit("", n, x.Version, false); err != nil {
				return nil, err
			}
		}
	}
	for _, n := range []string{"typescript", "vite"} {
		if g.links[""][n] == "" {
			return nil, fmt.Errorf("no %s pin", n)
		}
	}
	return g, nil
}

func (a archive) file(cache string) string { return filepath.Join(cache, a.digest+".tgz") }

func (a archive) read(cache string) ([]byte, error) {
	f, err := os.Open(a.file(cache))
	if err != nil {
		return nil, fmt.Errorf("%s@%s: run Meet preload: %w", a.name, a.version, err)
	}
	defer f.Close()
	return a.verify(f)
}

func (a archive) verify(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, 64<<20))
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", sha512.Sum512(b)) != a.digest {
		return nil, fmt.Errorf("%s@%s failed lock integrity", a.name, a.version)
	}
	return b, nil
}

func (a archive) fetch(cache string) error {
	if _, err := os.Stat(a.file(cache)); err == nil {
		_, err := a.read(cache)
		return err
	}
	url := "https://registry.npmjs.org/" + a.name + "/-/" + path.Base(a.name) + "-" + a.version + ".tgz"
	client := http.Client{Timeout: time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("%s: %s", url, resp.Status)
	}
	b, err := a.verify(resp.Body)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(cache, ".preload-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	ce := f.Close()
	if err != nil {
		return err
	}
	if ce != nil {
		return ce
	}
	return os.Rename(f.Name(), a.file(cache))
}

func (g *graph) preload(cache string) error {
	if artifact.IsSealed("") {
		return fmt.Errorf("Meet preload requires online mode")
	}
	if err := os.MkdirAll(cache, 0700); err != nil {
		return err
	}
	seen := map[string]bool{}
	var all []archive
	for _, a := range g.archives {
		if !seen[a.digest] {
			all = append(all, a)
			seen[a.digest] = true
		}
	}
	var wg sync.WaitGroup
	jobs := make(chan archive, len(all))
	for _, a := range all {
		jobs <- a
	}
	close(jobs)
	errs := make(chan error, len(all))
	for range 5 {
		wg.Go(func() {
			for a := range jobs {
				if err := a.fetch(cache); err != nil {
					errs <- err
				}
			}
		})
	}
	wg.Wait()
	close(errs)
	return <-errs
}

func id(key string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(key))) }

func run() error {
	web := flag.String("web", "", "Meet source")
	cache := flag.String("cache", "", "verified source cache")
	preload := flag.Bool("preload", false, "download integrity-pinned source archives")
	flag.Parse()
	if *web == "" || *cache == "" {
		return fmt.Errorf("set -web and -cache")
	}
	g, err := readGraph(*web)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Meet: %d locked package instances on %s/%s\n", len(g.archives), runtime.GOOS, runtime.GOARCH)
	if *preload {
		// Automatic warm-up may encounter a persistent artifact seal even when
		// BASHY_OFFLINE is unset. Validate the complete local set in that case.
		if artifact.IsSealed("") && os.Getenv("BASHY_OFFLINE") != "1" {
			for _, a := range g.archives {
				if _, err := a.read(*cache); err != nil {
					return err
				}
			}
			return nil
		}
		return g.preload(*cache)
	}
	return g.build(*web, *cache)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "Meet:", err)
		os.Exit(1)
	}
}
