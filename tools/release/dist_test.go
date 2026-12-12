package main

// Offline release fixtures: independent roles, native pairs and asset envelope.
// (Port of scripts/test-dist.py; same fixtures, same assertions.)

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

var fixturePlatforms = []string{"linux/amd64", "linux/arm64", "darwin/arm64", "windows/amd64", "windows/arm64"}
var fixtureOtel = fixturePlatforms[:4]

type distFixture struct {
	root, source, outpost, stage string
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newDistFixture(t *testing.T) *distFixture {
	t.Helper()
	root := t.TempDir()
	f := &distFixture{root: root, source: filepath.Join(root, "bashy"), outpost: filepath.Join(root, "outpost"), stage: filepath.Join(root, "products")}
	for _, source := range []string{f.source, f.outpost} {
		write(t, filepath.Join(source, "LICENSE"), "fixture license")
	}
	write(t, filepath.Join(f.source, "README.md"), "fixture README")
	write(t, filepath.Join(f.source, "scripts/linux-package-postinstall.sh"), "#!/bin/sh\ntrue\n")
	for _, target := range fixturePlatforms {
		goos, arch, _ := strings.Cut(target, "/")
		stage := filepath.Join(f.stage, goos, arch)
		suffix := ""
		if goos == "windows" {
			suffix = ".exe"
		}
		for _, role := range Roles {
			write(t, filepath.Join(stage, role+suffix), role)
		}
		if target == "linux/amd64" {
			for _, role := range []string{"bash", "sh"} {
				write(t, filepath.Join(stage, role+".real"), role)
				write(t, filepath.Join(stage, role), "native launcher")
			}
		}
		if goos == "linux" {
			write(t, filepath.Join(stage, "bashy-scratch"), "separate scratch")
		}
		if contains(fixtureOtel, target) {
			write(t, filepath.Join(stage, "otel"+suffix), "otel")
		}
	}
	return f
}

// inspect stands in for `go version -m`: a fixture product's bytes name its role.
func fixtureInspect(path string) (string, error) {
	role, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	main, ok := MainPackages[string(role)]
	if !ok {
		main = "not-a-go-product"
	}
	return "\tpath\t" + main + "\n", nil
}

func fixtureNfpm(content string) func(string, []string) error {
	return func(_ string, command []string) error {
		return os.WriteFile(command[len(command)-1], []byte(content), 0o644)
	}
}

func assetNames(assets []any) []string {
	var names []string
	for _, a := range assets {
		n, _ := a.(Object).Get("name")
		names = append(names, n.(string))
	}
	return names
}

func tarNames(t *testing.T, path string) []string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	var names []string
	for {
		hdr, err := tr.Next()
		if err != nil {
			break
		}
		names = append(names, hdr.Name)
	}
	sort.Strings(names)
	return names
}

func zipNames(t *testing.T, path string) []string {
	t.Helper()
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	sort.Strings(names)
	return names
}

func sortedCopy(s []string) []string {
	out := append([]string(nil), s...)
	sort.Strings(out)
	return out
}

func TestAssetSetAndActualNativePairs(t *testing.T) {
	f := newDistFixture(t)
	layouts, assets, err := Package(f.source, f.outpost, f.stage, filepath.Join(f.root, "dist"), "v1.0.0-rc.38-dev",
		fixturePlatforms, fixtureOtel, "nfpm", PackageOptions{Inspect: fixtureInspect, Run: fixtureNfpm("package fixture")})
	if err != nil {
		t.Fatal(err)
	}
	if len(assets) != 34 {
		t.Fatalf("assets = %d, want 34", len(assets))
	}
	names := assetNames(assets)
	if !reflect.DeepEqual(names, sortedCopy(names)) {
		t.Fatalf("assets not sorted: %v", names)
	}
	directory := filepath.Join(f.root, "dist/assets")
	data, err := os.ReadFile(filepath.Join(directory, "checksums.txt"))
	if err != nil {
		t.Fatal(err)
	}
	lines := splitLines(string(data))
	if len(lines) != 33 {
		t.Fatalf("checksum lines = %d, want 33", len(lines))
	}
	var listed []string
	for _, line := range lines {
		_, name, _ := strings.Cut(line, "  ")
		listed = append(listed, name)
	}
	if !reflect.DeepEqual(listed, sortedCopy(listed)) {
		t.Fatalf("checksums not sorted: %v", listed)
	}
	if got, want := tarNames(t, filepath.Join(directory, "bashy-linux-amd64.tar.gz")), sortedCopy([]string{"README.md", "LICENSE", "LICENSE.outpost", "bashy", "outpost", "bash", "sh", "bash.real", "sh.real"}); !reflect.DeepEqual(got, want) {
		t.Fatalf("bashy-linux-amd64 members = %v, want %v", got, want)
	}
	if got, want := tarNames(t, filepath.Join(directory, "bash-linux-amd64.tar.gz")), sortedCopy([]string{"README.md", "LICENSE", "bash", "sh", "bash.real", "sh.real"}); !reflect.DeepEqual(got, want) {
		t.Fatalf("bash-linux-amd64 members = %v, want %v", got, want)
	}
	if got, want := zipNames(t, filepath.Join(directory, "bash-windows-arm64.zip")), sortedCopy([]string{"README.md", "LICENSE", "bash.exe", "sh.exe"}); !reflect.DeepEqual(got, want) {
		t.Fatalf("bash-windows-arm64 members = %v, want %v", got, want)
	}
	darwin, _ := layouts.Get("darwin/arm64")
	if contains(darwin.([]string), "bash.real") {
		t.Fatal("darwin/arm64 layout carries bash.real")
	}
	for _, a := range assets {
		name, _ := a.(Object).Get("name")
		sum, _ := a.(Object).Get("sha256")
		if d, _ := Digest(filepath.Join(directory, name.(string))); d != sum {
			t.Fatalf("%s digest differs", name)
		}
	}
	if exists(filepath.Join(directory, "release-assets.json")) {
		t.Fatal("packaging must not write release-assets.json")
	}
}

func TestParallelPackagingIsBoundedAndPublishesOnlyCompletedFiles(t *testing.T) {
	f := newDistFixture(t)
	var mu sync.Mutex
	active, peak := 0, 0
	overlap := make(chan struct{})
	var once sync.Once
	archive := func(destination string, files map[string]string) error {
		mu.Lock()
		active++
		peak = max(peak, active)
		if active >= 2 {
			once.Do(func() { close(overlap) })
		}
		mu.Unlock()
		defer func() { mu.Lock(); active--; mu.Unlock() }()
		select {
		case <-overlap:
		case <-time.After(2 * time.Second):
			return errors.New("independent archives ran serially")
		}
		return Archive(destination, files)
	}
	_, assets, err := Package(f.source, f.outpost, f.stage, filepath.Join(f.root, "parallel"), "v1.0.0-rc.38-dev",
		fixturePlatforms, fixtureOtel, "nfpm", PackageOptions{Inspect: fixtureInspect, Run: fixtureNfpm("complete package fixture"), Archive: archive})
	if err != nil {
		t.Fatal(err)
	}
	if peak < 2 || peak > 4 {
		t.Fatalf("peak concurrency = %d, want 2..4", peak)
	}
	if active != 0 {
		t.Fatalf("active = %d after packaging", active)
	}
	if len(assets) != 34 {
		t.Fatalf("assets = %d, want 34", len(assets))
	}
	for _, a := range assets {
		name, _ := a.(Object).Get("name")
		sum, _ := a.(Object).Get("sha256")
		if d, _ := Digest(filepath.Join(f.root, "parallel/assets", name.(string))); d != sum {
			t.Fatalf("%s digest differs", name)
		}
	}
}

func TestParallelArchiveFailurePreventsChecksumSeal(t *testing.T) {
	f := newDistFixture(t)
	archive := func(string, map[string]string) error { return errors.New("archive fixture failure") }
	_, _, err := Package(f.source, f.outpost, f.stage, filepath.Join(f.root, "failed"), "v1.0.0-rc.38-dev",
		fixturePlatforms, fixtureOtel, "nfpm", PackageOptions{Inspect: fixtureInspect, Run: fixtureNfpm("package fixture"), Archive: archive})
	if err == nil || !strings.Contains(err.Error(), "archive fixture failure") {
		t.Fatalf("err = %v, want archive fixture failure", err)
	}
	if exists(filepath.Join(f.root, "failed/assets/checksums.txt")) {
		t.Fatal("checksums.txt sealed after an archive failure")
	}
}

func wantErr(t *testing.T, err error, fragment string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), fragment) {
		t.Fatalf("err = %v, want one containing %q", err, fragment)
	}
}

func TestRejectsMissingSwappedAndMergedRoles(t *testing.T) {
	f := newDistFixture(t)
	stage := filepath.Join(f.stage, "linux/amd64")
	if err := os.Remove(filepath.Join(stage, "bash.real")); err != nil {
		t.Fatal(err)
	}
	_, err := Members(stage, "linux", fixtureInspect, nil, "")
	wantErr(t, err, "wrong independent")
	write(t, filepath.Join(stage, "bash.real"), "sh")
	_, err = Members(stage, "linux", fixtureInspect, nil, "")
	wantErr(t, err, "wrong independent")
	write(t, filepath.Join(stage, "bash.real"), "bashy")
	_, err = Members(stage, "linux", fixtureInspect, nil, "")
	wantErr(t, err, "wrong independent")
}

func contentDsts(t *testing.T, config Object) (all []string, symlinks []string) {
	t.Helper()
	contents, _ := config.Get("contents")
	for _, e := range contents.([]any) {
		entry := e.(Object)
		dst, _ := entry.Get("dst")
		all = append(all, dst.(string))
		if typ, _ := entry.Get("type"); typ == "symlink" {
			symlinks = append(symlinks, dst.(string))
		}
	}
	return all, symlinks
}

func TestPackagesPrivatePayloadsOnlyFrontendsInPath(t *testing.T) {
	f := newDistFixture(t)
	config, err := NfpmConfig(filepath.Join(f.stage, "linux/amd64"), f.source, f.outpost, "1.0.0-rc.38-dev", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := config.Get("license"); v != "BSD-3-Clause AND MIT" {
		t.Fatalf("license = %v", v)
	}
	all, symlinks := contentDsts(t, config)
	if got := sortedCopy(symlinks); !reflect.DeepEqual(got, []string{"/usr/bin/bashy", "/usr/bin/outpost"}) {
		t.Fatalf("symlinks = %v", got)
	}
	for _, role := range append(append([]string{}, Roles...), "bash.real", "sh.real") {
		if !contains(all, "/usr/lib/bashy/bin/"+role) {
			t.Fatalf("missing /usr/lib/bashy/bin/%s in %v", role, all)
		}
	}
	scripts, _ := config.Get("scripts")
	if post, _ := scripts.(Object).Get("postinstall"); !strings.HasSuffix(post.(string), "scripts/linux-package-postinstall.sh") {
		t.Fatalf("postinstall = %v", post)
	}
	overrides, _ := config.Get("overrides")
	apk, _ := overrides.(Object).Get("apk")
	if deps, _ := apk.(Object).Get("depends"); !reflect.DeepEqual(deps, []any{"gcompat"}) {
		t.Fatalf("apk depends = %v", deps)
	}
}

func writeInputs(t *testing.T, file string, inputs Object) {
	t.Helper()
	write(t, file, Indent2(inputs))
}

func fixtureInputs(paths map[string]string) Object {
	sources := Object{}
	for _, role := range []string{"bashy", "bash", "outpost", "yoke"} {
		sources = append(sources, KV{role, Object{{"path", paths[role]}, {"commit", strings.Repeat("a", 40)}}})
	}
	return Object{{"tag", "v1.0.0-rc.38-dev"}, {"sources", sources}}
}

func TestInputsRequireFrozenIndependentSources(t *testing.T) {
	f := newDistFixture(t)
	file := filepath.Join(f.root, "inputs.json")
	paths := map[string]string{"bashy": "bashy", "bash": "bash", "outpost": "outpost", "yoke": "yoke"}
	writeInputs(t, file, fixtureInputs(paths))
	_, roots, err := LoadInputs(file)
	if err != nil {
		t.Fatal(err)
	}
	if len(roots) != 4 {
		t.Fatalf("roots = %v", roots)
	}
	paths["bash"] = "bashy"
	writeInputs(t, file, fixtureInputs(paths))
	_, _, err = LoadInputs(file)
	wantErr(t, err, "independent")
	paths["bash"] = "../bash"
	writeInputs(t, file, fixtureInputs(paths))
	_, _, err = LoadInputs(file)
	wantErr(t, err, "within")
}

func TestRejectsOtherSourceOrPlatform(t *testing.T) {
	f := newDistFixture(t)
	expected := map[string]string{}
	for _, role := range Roles {
		expected[role] = strings.Repeat("a", 40)
	}
	info := func(path string) (string, error) {
		base, err := fixtureInspect(path)
		return base + "\tbuild\tvcs.revision=" + strings.Repeat("a", 40) + "\n\tbuild\tvcs.modified=false\n\tbuild\tGOOS=linux\n\tbuild\tGOARCH=amd64\n", err
	}
	stage := filepath.Join(f.stage, "linux/amd64")
	if _, err := Members(stage, "linux", info, expected, "amd64"); err != nil {
		t.Fatal(err)
	}
	_, err := Members(stage, "linux", info, expected, "arm64")
	wantErr(t, err, "source/platform")
	expected["bash"] = strings.Repeat("b", 40)
	_, err = Members(stage, "linux", info, expected, "amd64")
	wantErr(t, err, "source/platform")
}

func TestRunnerProfileExcludesOnlyUnavailableArm64(t *testing.T) {
	var missing []string
	for _, target := range fixturePlatforms {
		if !SignedRunners[target] {
			missing = append(missing, target)
		}
	}
	if !reflect.DeepEqual(missing, []string{"windows/arm64"}) {
		t.Fatalf("platforms without a signed runner = %v", missing)
	}
}
