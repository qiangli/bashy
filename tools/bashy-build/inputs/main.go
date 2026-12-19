// Command inputs inventories the prepared image and module closure. It does
// not infer source reproducibility from a successful offline build.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

type input struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Digest  string `json:"digest"`
	Level   string `json:"level"`
}

type report struct {
	Schema    string         `json:"schema"`
	Scope     string         `json:"scope"`
	Candidate string         `json:"candidate"`
	Image     string         `json:"image"`
	Counts    map[string]int `json:"counts"`
	Inputs    []input        `json:"inputs"`
}

var digestRE = regexp.MustCompile(`^(sha256:[a-f0-9]{64}|h1:[a-zA-Z0-9+/]{43}=)$`)
var commitRE = regexp.MustCompile(`^[a-f0-9]{40}$`)

func (r *report) finalize() error {
	if !commitRE.MatchString(r.Candidate) || !strings.HasPrefix(r.Image, "sha256:") || !digestRE.MatchString(r.Image) || len(r.Inputs) == 0 {
		return fmt.Errorf("invalid candidate, image or empty inventory")
	}
	r.Counts = map[string]int{"L1": 0, "L2": 0, "L3": 0}
	sort.Slice(r.Inputs, func(i, j int) bool {
		a, b := r.Inputs[i], r.Inputs[j]
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Version < b.Version
	})
	rows := r.Inputs[:0]
	for _, v := range r.Inputs {
		if _, ok := r.Counts[v.Level]; !ok || v.Name == "" || v.Version == "" || !digestRE.MatchString(v.Digest) {
			return fmt.Errorf("invalid input %+v", v)
		}
		if len(rows) > 0 {
			last := rows[len(rows)-1]
			if last.Name == v.Name && last.Version == v.Version {
				if last != v {
					return fmt.Errorf("conflicting pins for %s %s", v.Name, v.Version)
				}
				continue
			}
		}
		rows = append(rows, v)
		r.Counts[v.Level]++
	}
	r.Inputs = rows
	return nil
}

func readJSON(path string, dst any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(b, dst); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func (r report) compare(path string) error {
	var prev report
	if err := readJSON(path, &prev); err != nil {
		return err
	}
	if prev.Schema != r.Schema || prev.Scope != r.Scope {
		return fmt.Errorf("incompatible baseline %s", path)
	}
	if err := prev.finalize(); err != nil {
		return err
	}
	// A move from L2 to L3 reduces dependence even when L3 itself grows.
	before, now := 0, 0
	for _, level := range []string{"L1", "L2", "L3"} {
		before += prev.Counts[level]
		now += r.Counts[level]
		if now > before {
			return fmt.Errorf("external inputs through %s increased from %d to %d since %s", level, before, now, prev.Candidate)
		}
	}
	return nil
}

func (r *report) image(arch string) error {
	body, err := os.ReadFile("tools/bashy-build/image.lock")
	if err != nil {
		return err
	}
	lock := map[string]string{}
	for _, line := range strings.Split(string(body), "\n") {
		k, v, ok := strings.Cut(line, "=")
		if ok && !strings.HasPrefix(line, "#") {
			lock[k] = v
		}
	}
	r.Image = lock["image_digest"]
	for _, name := range []string{"go", "zig"} {
		if name == "zig" {
			switch lock["image_c_compiler"] {
			case "none":
				continue
			case "", "zig": // Older locks predate the marker and still require both pins.
			default:
				return fmt.Errorf("unknown image C compiler %q", lock["image_c_compiler"])
			}
		}
		if name == "go" && lock["go_built_from_source"] != "" {
			r.Inputs = append(r.Inputs, input{"go-source", lock["go_version"], "sha256:" + lock["go_built_from_source"], "L3"})
			continue
		}
		r.Inputs = append(r.Inputs, input{name + "-linux-" + arch, lock[name+"_version"], "sha256:" + lock[name+"_sha256_"+arch], "L2"})
	}
	// The Linux gate uses the pinned static engine. Read its existing trust
	// root rather than maintaining a second table of release checksums.
	body, err = os.ReadFile("internal/agentos/engines_podman.go")
	if err != nil {
		return err
	}
	version := regexp.MustCompile(`podmanUpstreamVersion\s*=\s*"([^"]+)"`).FindSubmatch(body)
	sum := regexp.MustCompile(`"linux/` + regexp.QuoteMeta(arch) + `":\s*\{podmanUpstreamVersion,\s*ghDownload\(podmanStaticRepo,[^)]*\),\s*"([0-9a-f]+)"`).FindSubmatch(body)
	if version == nil || sum == nil {
		return fmt.Errorf("missing pinned podman-static for linux/%s", arch)
	}
	r.Inputs = append(r.Inputs, input{"podman-static-linux-" + arch, string(version[1]), "sha256:" + string(sum[1]), "L2"})
	return nil
}

// Ask Go for the same module set as warm, including version replacements.
// No cache walking: previous candidates may share this volume.
func (r *report) modules(dir string) error {
	// Go can update go.sum even during inspection. Check a private copy
	// so the candidate stays frozen and a newly introduced sum is visible.
	tmp, err := os.MkdirTemp("", "inventory-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	var original []byte
	for _, name := range []string{"go.mod", "go.sum"} {
		b, e := os.ReadFile(filepath.Join(dir, name))
		if name == "go.sum" && os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return e
		}
		if e = os.WriteFile(filepath.Join(tmp, name), b, 0600); e != nil {
			return e
		}
		if name == "go.sum" {
			original = b
		}
	}
	cmd := exec.Command("go", "mod", "download", "-json", "-modfile="+filepath.Join(tmp, "go.mod"))
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off", "GONOPROXY=none", "GOTOOLCHAIN=local", "GOVCS=*:off")
	cmd.Stderr = os.Stderr
	data, err := cmd.Output()
	dec := json.NewDecoder(bytes.NewReader(data))
	for dec.More() {
		var m struct{ Path, Version, Sum, Error string }
		if e := dec.Decode(&m); e != nil {
			return e
		}
		if m.Error != "" {
			return fmt.Errorf("%s: %s", dir, m.Error)
		}
		r.Inputs = append(r.Inputs, input{"go:" + m.Path, m.Version, m.Sum, "L2"})
	}
	if err != nil {
		return fmt.Errorf("%s: cannot resolve cached modules: %w", dir, err)
	}
	sum, e := os.ReadFile(filepath.Join(tmp, "go.sum"))
	if e != nil && !os.IsNotExist(e) {
		return e
	}
	if !bytes.Equal(original, sum) {
		return fmt.Errorf("%s: module resolution would change go.sum", dir)
	}
	return nil
}

func (r *report) dist(dir string) error {
	var manifest struct {
		Inputs []struct{ Name, Version, SHA256, Path string }
	}
	if err := readJSON(filepath.Join(dir, "manifest.json"), &manifest); err != nil {
		return err
	}
	if len(manifest.Inputs) == 0 {
		return fmt.Errorf("empty distribution closure")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, m := range manifest.Inputs {
		f, err := root.Open(m.Path)
		if err != nil {
			return err
		}
		h := sha256.New()
		_, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return err
		}
		if fmt.Sprintf("%x", h.Sum(nil)) != m.SHA256 {
			return fmt.Errorf("%s: digest mismatch", m.Name)
		}
		r.Inputs = append(r.Inputs, input{"dist:" + m.Name, m.Version, "sha256:" + m.SHA256, "L2"})
	}
	return nil
}

func run(out, baseline string, release bool) error {
	var src struct {
		Sources map[string]struct{ Commit string }
	}
	if err := readJSON("../dist-inputs.json", &src); err != nil {
		return err
	}
	r := report{Schema: "bashy.independence.v1", Scope: "contained", Candidate: src.Sources["bashy"].Commit}
	if err := r.image(runtime.GOARCH); err != nil {
		return err
	}
	dirs := []string{".", "tools/release", "tools/releaseeligibility", "../bash", "../outpost", "../yoke/external/otel"}
	if release {
		r.Scope = "release"
		dirs = append(dirs, "tools/licensegate", "../yoke")
		if err := r.dist("../dist-closure"); err != nil {
			return err
		}
	} else {
		dirs = append(dirs, "tools/mergegate", "yoke", "../bash/cmd")
	}
	for _, dir := range dirs {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); os.IsNotExist(err) && !release && (dir == "yoke" || dir == "../bash/cmd" || dir == "../yoke/external/otel") {
			continue
		}
		if err := r.modules(dir); err != nil {
			return err
		}
	}
	if err := r.finalize(); err != nil {
		return err
	}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err = os.WriteFile(out, append(data, '\n'), 0644); err != nil {
		return err
	}
	fmt.Printf("independence: %s %s L1=%d L2=%d L3=%d sha256:%x\n", r.Scope, r.Candidate, r.Counts["L1"], r.Counts["L2"], r.Counts["L3"], sha256.Sum256(append(data, '\n')))
	// The poller deletes successful workspaces but retains the bounded log.
	if !release {
		fmt.Printf("independence-json: %s\n", data)
	}
	if baseline != "" {
		return r.compare(baseline)
	}
	return nil
}

func main() {
	out := flag.String("out", "", "report file")
	baseline := flag.String("baseline", "", "previous accepted report of the same scope")
	release := flag.Bool("release", false, "include release closure")
	flag.Parse()
	if err := run(*out, *baseline, *release); err != nil {
		fmt.Fprintln(os.Stderr, "independence:", err)
		os.Exit(1)
	}
}
