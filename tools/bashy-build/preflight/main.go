// Command preflight checks the contained build before dispatching a full run.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

type runner func([]string) (string, error)

func execute(argv []string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	// Inspect the preloaded engine without downloading a replacement.
	cmd.Env = append(os.Environ(), "BASHY_OFFLINE=1", "BASHY_AGENTIC=0", "BASHY_OUTPUT_REDUCE=off")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil || len(out) == 0 {
		out = append(out, stderr.Bytes()...)
	}
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	return strings.TrimSpace(string(out)), err
}

type report struct {
	out      io.Writer
	failures int
}

func (r *report) fail(format string, args ...any) {
	fmt.Fprintf(r.out, "FAIL "+format+"\n", args...)
	r.failures++
}

func (r *report) check(run runner, label string, argv ...string) (string, bool) {
	out, err := run(argv)
	if err != nil {
		r.fail("%s: %v %s", label, err, out)
		return out, false
	}
	return out, true
}

type config struct {
	root, source, lockPath, mode, volume, bashy string
	offline                                     bool
	arch                                        string
	minKiB                                      uint64
	env                                         func(string) string
}

func main() {
	var c config
	flag.StringVar(&c.root, "repo", ".", "checkout containing build scripts")
	flag.StringVar(&c.source, "source", ".", "prepared source tree mounted at /work")
	flag.StringVar(&c.lockPath, "lock", "", "image lock path")
	flag.StringVar(&c.mode, "mode", "roll", "operation: roll, dist, or gate")
	flag.Uint64Var(&c.minKiB, "min-kib", 0, "minimum free KiB on source, temporary and cache filesystems (default depends on lane; BASHY_BUILD_MIN_KIB overrides the default)")
	inventoryOnly := flag.Bool("inventory", false, "print the static inventory without calling the engine")
	flag.Parse()
	if !slices.Contains([]string{"roll", "dist", "gate"}, c.mode) {
		fmt.Fprintf(os.Stderr, "preflight: unknown mode %q\n", c.mode)
		os.Exit(2)
	}
	c.env = os.Getenv
	minKiBExplicit := false
	flag.Visit(func(f *flag.Flag) { minKiBExplicit = minKiBExplicit || f.Name == "min-kib" })
	if !minKiBExplicit {
		c.minKiB = diskFloor(c.mode)
		if value := c.env("BASHY_BUILD_MIN_KIB"); value != "" {
			var err error
			c.minKiB, err = strconv.ParseUint(value, 10, 64)
			if err != nil {
				fmt.Fprintf(os.Stderr, "preflight: invalid BASHY_BUILD_MIN_KIB %q\n", value)
				os.Exit(2)
			}
		}
	}
	c.root, _ = filepath.Abs(c.root)
	c.source, _ = filepath.Abs(c.source)
	c.lockPath = valueOr(c.lockPath, valueOr(c.env("BASHY_BUILD_LOCK"), filepath.Join(c.root, "tools/bashy-build/image.lock")))
	c.volume = valueOr(c.env("BASHY_BUILD_CACHE_VOLUME"), "bashy-build-cache")
	c.bashy = valueOr(c.env("BASHY"), "bashy")
	c.arch = valueOr(c.env("BASHY_GO_ARCH"), runtime.GOARCH)
	c.offline = c.env("BASHY_BUILD_OFFLINE") == "1" || c.env("BASHY_OFFLINE") == "1"
	r := report{out: os.Stdout}
	candidate := c.candidateRoot()
	inv := readInventory(c.root, candidate)
	for _, call := range inv.calls {
		fmt.Fprintf(r.out, "%s %s %q\n", call.venue, call.where, call.argv)
	}
	for _, err := range inv.errors {
		r.fail("inventory: %v", err)
	}
	if !*inventoryOnly {
		network := "runner default"
		if c.offline {
			network = "none"
		}
		fmt.Fprintf(r.out, "preflight: %s network=%s\n", c.mode, network)
		c.verify(&r, execute, activeCalls(inv.calls, c.mode))
	}
	if r.failures > 0 {
		fmt.Fprintf(r.out, "preflight: %d failure(s)\n", r.failures)
		os.Exit(1)
	}
	fmt.Fprintln(r.out, "preflight: PASS")
}

func valueOr(value, fallback string) string {
	if value != "" {
		return value
	}
	return fallback
}

func keyValues(file string) (map[string]string, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	values := map[string]string{}
	var problems []error
	for index, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if _, duplicate := values[key]; !ok || key == "" || duplicate {
			problems = append(problems, fmt.Errorf("%s:%d: malformed or duplicate key %q", file, index+1, key))
			continue
		}
		values[key] = value
	}
	return values, errors.Join(problems...)
}

var (
	sha256Pin       = regexp.MustCompile(`^[0-9a-f]{64}$`)
	commitPin       = regexp.MustCompile(`^[0-9a-f]{40}$`)
	podmanVersion   = regexp.MustCompile(`(?m)^\s*podmanUpstreamVersion\s*=\s*"v([^"]+)"`)
	artifactVersion = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	devTag          = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?-dev$`)
)

func (c config) verify(r *report, run runner, calls []invocation) {
	lock, err := keyValues(c.lockPath)
	if err != nil {
		r.fail("image.lock: %v", err)
	}
	sources := c.sources(r, lock)
	goArchive := c.toolchains(r, lock)
	if !sha256Pin.MatchString(lock["bashy_sha256"]) {
		r.fail("image.lock has invalid bashy_sha256 %q", lock["bashy_sha256"])
	}
	pathOK := c.checkRunner(r)
	host := func(argv []string) (string, error) {
		return run(append([]string{c.bashy}, argv...))
	}
	for _, dir := range []string{c.source, os.TempDir()} {
		out, ok := r.check(host, "disk "+dir, "df", "-Pk", dir)
		if ok {
			r.disk(dir, out, c.minKiB)
		}
	}
	// Check source metadata without starting the engine, even if the image is
	// missing. Check it again in the image using the actual release git applet.
	for _, source := range sources {
		c.checkSource(r, host, source, source.path)
	}
	if !pathOK {
		r.fail("image, cache and smoke checks blocked by the runner configuration")
		checkHostCapabilities(r, host, calls, runtime.GOOS)
		return
	}
	oci := func(argv ...string) []string { return append([]string{c.bashy, "oci"}, argv...) }
	pin := "optional/podman/podman_runtime.go"
	pinFile, err := os.ReadFile(filepath.Join(c.root, pin))
	version := podmanVersion.FindSubmatch(pinFile)
	engineOK := false
	if err != nil || version == nil {
		r.fail("pinned podman: cannot read version from %s", pin)
	} else {
		out, ok := r.check(run, "pinned podman", oci("--version")...)
		pattern := regexp.MustCompile(`\bversion v?` + regexp.QuoteMeta(string(version[1])) + `(?:\s|$)`)
		engineOK = ok && pattern.MatchString(out)
		if ok && !engineOK {
			r.fail("pinned podman: %q, expected version %s", out, version[1])
		}
	}
	image := lock["image"]
	want, prefixed := strings.CutPrefix(lock["image_digest"], "sha256:")
	validName := image != "" && !strings.HasPrefix(image, "-") && !strings.ContainsAny(image, " \t\r\n")
	valid := validName && prefixed && sha256Pin.MatchString(want)
	if !valid {
		r.fail("image.lock must pin a nonempty image and sha256 image_digest")
	}
	imageOK := false
	if validName {
		have, ok := r.check(run, "locked image "+image, oci("image", "inspect", "--format", "{{.Digest}}", image)...)
		imageOK = ok && valid && have == lock["image_digest"]
		if ok && have != lock["image_digest"] {
			r.fail("image %s digest %q differs from lock %q", image, have, lock["image_digest"])
		}
	}
	_, volumeOK := r.check(run, "preloaded cache volume "+c.volume, oci("volume", "exists", c.volume)...)
	checkHostCapabilities(r, host, calls, runtime.GOOS)
	if !imageOK || !engineOK {
		r.fail("target image checks blocked until the locked image and pinned engine both verify")
		return
	}
	c.checkImage(r, run, lock, calls, sources, volumeOK, goArchive)
}

func (c config) checkRunner(r *report) bool {
	start := r.failures
	if engine := c.env("BASHY_OCI"); engine != "" && engine != "bashy oci" && engine != "bashy podman" {
		r.fail("BASHY_OCI overrides bashy's pinned podman")
	}
	for _, key := range []string{"CONTAINER_HOST", "CONTAINER_CONNECTION", "DOCKER_HOST"} {
		if c.env(key) != "" {
			r.fail("%s overrides the default pinned engine connection", key)
		}
	}
	if slices.Contains([]string{"1", "true", "yes", "on"}, strings.ToLower(strings.TrimSpace(c.env("BASHY_PODMAN_SYSTEM")))) {
		r.fail("BASHY_PODMAN_SYSTEM selects the system engine")
	}
	engineSafe := start == r.failures
	for _, key := range []string{"BASHY_BUILD_OFFLINE", "BASHY_OFFLINE"} {
		if value := c.env(key); value != "" && value != "0" && value != "1" {
			r.fail("%s must be 0 or 1, got %q", key, value)
		}
	}
	if c.mode == "gate" && !c.offline {
		r.fail("contained fixed-point gate requires BASHY_BUILD_OFFLINE=1")
	}
	for _, key := range []string{"BASHY_ARTIFACTS_MOUNT", "BASHY_BUILD_OUT"} {
		if dir := c.env(key); dir != "" {
			if info, err := os.Stat(dir); err != nil || !info.IsDir() {
				r.fail("%s is not a directory: %s", key, dir)
			}
		}
	}
	pathDirs := filepath.SplitList(c.env("PATH"))
	if len(pathDirs) == 0 {
		r.fail("runner PATH is empty")
	}
	bashyAt, err := exec.LookPath(c.bashy)
	if err != nil {
		r.fail("runner bashy: %v", err)
	}
	bashyFile, _ := os.Stat(bashyAt)
	foundOnPath := false
	for _, dir := range pathDirs {
		if !filepath.IsAbs(dir) {
			r.fail("runner PATH entry must be absolute: %q", dir)
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			r.fail("runner PATH %s: %v", dir, err)
			continue
		}
		for _, entry := range entries {
			p := filepath.Join(dir, entry.Name())
			info, err := os.Stat(p)
			if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
				continue
			}
			if entry.Name() == "bashy" && bashyFile != nil && os.SameFile(info, bashyFile) {
				foundOnPath = true
			} else {
				r.fail("runner PATH contains executable %s", p)
			}
		}
	}
	if !foundOnPath {
		r.fail("runner PATH does not resolve the selected Bashy executable")
	}
	return engineSafe && bashyFile != nil
}

func diskFloor(mode string) uint64 {
	const gib = 1024 * 1024
	if mode == "dist" {
		// Reserve headroom for the warm-cache dist lane. The runner can
		// require its measured peak when provisioning a cold build.
		return 7 * gib
	}
	return 10 * gib
}

func (r *report) disk(where, output string, minimum uint64) {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	fields := strings.Fields(lines[len(lines)-1])
	if len(fields) < 6 {
		r.fail("disk %s: cannot read available space from df: %q", where, output)
		return
	}
	free, err := strconv.ParseUint(fields[3], 10, 64)
	if err != nil || free < minimum {
		r.fail("disk %s: available %s KiB, need %d KiB", where, fields[3], minimum)
	}
}

func (c config) toolchains(r *report, lock map[string]string) string {
	if c.mode == "roll" && c.arch != "amd64" && c.arch != "x86_64" {
		r.fail("official image requires amd64, got %s (BASHY_GO_ARCH)", c.arch)
	}
	for _, key := range []string{"go_version", "zig_version"} {
		if !artifactVersion.MatchString(lock[key]) {
			r.fail("image.lock has invalid %s %q", key, lock[key])
		}
	}
	type input struct{ key, pathVar, mirrorVar, filename string }
	inputs := []input{
		{"go_source_sha256", "BASHY_GO_SOURCE_TARBALL", "BASHY_GO_DL_BASE", "go" + lock["go_version"] + ".src.tar.gz"},
		{"go_sha256_amd64", "BASHY_IMAGE_GO_TARBALL", "BASHY_GO_DL_BASE", "go" + lock["go_version"] + ".linux-amd64.tar.gz"},
		{"zig_sha256_amd64", "BASHY_ZIG_TARBALL", "BASHY_ZIG_DL_BASE", lock["zig_version"] + "/zig-x86_64-linux-" + lock["zig_version"] + ".tar.xz"},
	}
	if c.env("BASHY_GO_TARBALL") != "" {
		inputs = append(inputs, input{"go_sha256_amd64", "BASHY_GO_TARBALL", "", ""})
	}
	var goArchive string
	for _, in := range inputs {
		file := c.env(in.pathVar)
		if mirror, ok := strings.CutPrefix(c.env(in.mirrorVar), "file://"); file == "" && ok {
			file = filepath.Join(mirror, in.filename)
			if in.key == "go_sha256_amd64" {
				if _, err := os.Stat(file); os.IsNotExist(err) {
					file = ""
				}
			}
		}
		// A roll needs a binary archive only across a Go version change.
		// checkImage rejects a mismatch when there is no staged SDK.
		if file == "" && (c.mode != "roll" || in.key == "go_sha256_amd64") {
			continue // dist and gate use toolchains sealed in their pinned image
		}
		want := lock[in.key]
		if !sha256Pin.MatchString(want) {
			r.fail("image.lock has invalid %s %q", in.key, want)
		}
		if file == "" {
			r.fail("%s: pre-seed the locked tarball or set %s to a file:// mirror", in.pathVar, in.mirrorVar)
		} else if have, err := hashFile(file); err != nil {
			r.fail("%s: %v", in.pathVar, err)
		} else if have != want {
			r.fail("%s %s: sha256 %s differs from %s (%s)", in.pathVar, file, have, in.key, want)
		} else if c.mode == "roll" && in.key == "go_sha256_amd64" {
			var err error
			goArchive, err = filepath.Abs(file)
			if err != nil {
				r.fail("%s: %v", in.pathVar, err)
			}
		}
	}
	return goArchive
}

func hashFile(file string) (string, error) {
	info, err := os.Stat(file)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a regular file", file)
	}
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

type sourcePin struct {
	role, path, commit string
	requireBranch      bool
}

func (c config) sources(r *report, lock map[string]string) []sourcePin {
	var result []sourcePin
	add := func(role, rel, pin string, branch bool) {
		if rel == "" || !filepath.IsLocal(rel) {
			r.fail("source %s: path must stay under source root: %q", role, rel)
			return
		}
		if !commitPin.MatchString(pin) {
			r.fail("source %s: expected a full pinned commit, got %q", role, pin)
		}
		path := filepath.Join(c.source, rel)
		if resolved, err := filepath.EvalSymlinks(path); err != nil {
			r.fail("source %s: %v", role, err)
		} else if root, err := filepath.EvalSymlinks(c.source); err == nil {
			relative, err := filepath.Rel(root, resolved)
			if err != nil || !filepath.IsLocal(relative) {
				r.fail("source %s: symlink leaves the mounted source root", role)
				return
			}
			path = filepath.Join(c.source, relative)
		}
		for _, former := range result {
			if former.path == path {
				r.fail("source %s reuses %s checkout %s", role, former.role, path)
			}
		}
		result = append(result, sourcePin{role, path, pin, branch})
	}
	switch c.mode {
	case "dist":
		inputs, err := c.distInputs()
		if err != nil {
			r.fail("dist-inputs.json: %v", err)
		}
		if !devTag.MatchString(inputs.Tag) {
			r.fail("dist-inputs.json: expected an exact -dev candidate tag, got %q", inputs.Tag)
		}
		for _, role := range []string{"bashy", "bash", "outpost", "yoke"} {
			pin := inputs.Sources[role]
			add(role, pin.Path, pin.Commit, false)
		}
	case "gate":
		pin := lock["source_bashy_commit"]
		path := filepath.Join(c.source, "commits.txt")
		commits, err := keyValues(path)
		if err != nil && !os.IsNotExist(err) {
			r.fail("source pins: %v", err)
		}
		add("bashy", ".", valueOr(commits["bashy_commit"], pin), c.env("BASHY_BUILD_REQUIRE_BRANCH") == "1")
	case "roll":
		commitsPath := filepath.Join(c.source, "commits.txt")
		commits, err := keyValues(commitsPath)
		if err != nil {
			r.fail("source pins: %v", err)
		}
		for _, role := range []string{"bashy", "coreutils", "sh", "readline"} {
			add(role, role, commits[role+"_commit"], role == "bashy" && c.env("BASHY_BUILD_REQUIRE_BRANCH") == "1")
		}
	}
	return result
}

func (c config) checkSource(r *report, bashy runner, pin sourcePin, dir string) {
	label := "source " + pin.role
	have, ok := r.check(bashy, label+" HEAD", "git", "-C", dir, "rev-parse", "HEAD")
	if ok && pin.commit != have {
		r.fail("%s: HEAD %s differs from pin %s", label, have, pin.commit)
	}
	dirty, ok := r.check(bashy, label+" status", "git", "-C", dir, "status", "--porcelain")
	if ok && dirty != "" {
		r.fail("%s: dirty checkout: %s", label, dirty)
	}
	if pin.requireBranch {
		branch, ok := r.check(bashy, label+" branch", "git", "-C", dir, "rev-parse", "--abbrev-ref", "HEAD")
		if ok && (branch == "" || branch == "HEAD") {
			r.fail("%s: HEAD must be attached to a branch", label)
		}
	}
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (c config) candidateRoot() string {
	if c.mode == "dist" {
		inputs, _ := c.distInputs()
		if rel := inputs.Sources["bashy"].Path; rel != "" && filepath.IsLocal(rel) {
			root, err := filepath.EvalSymlinks(c.source)
			candidate, candidateErr := filepath.EvalSymlinks(filepath.Join(c.source, rel))
			if err == nil && candidateErr == nil {
				if relative, err := filepath.Rel(root, candidate); err == nil && filepath.IsLocal(relative) {
					return candidate
				}
			}
		}
	}
	if dir := filepath.Join(c.source, "bashy"); c.mode != "dist" {
		if info, err := os.Stat(filepath.Join(dir, "dag.md")); err == nil && info.Mode().IsRegular() {
			return dir
		}
	}
	if c.mode == "gate" {
		if info, err := os.Stat(filepath.Join(c.source, "dag.md")); err == nil && info.Mode().IsRegular() {
			return c.source
		}
	}
	return c.root
}

type distInputs struct {
	Tag     string
	Sources map[string]struct {
		Path   string
		Commit string
	}
}

func (c config) distInputs() (distInputs, error) {
	var inputs distInputs
	data, err := os.ReadFile(filepath.Join(c.source, "dist-inputs.json"))
	if err == nil {
		err = json.Unmarshal(data, &inputs)
	}
	return inputs, err
}

func activeCalls(calls []invocation, mode string) []invocation {
	var active []invocation
	for _, call := range calls {
		if mode != "roll" && (strings.HasPrefix(call.where, "dag.md#roll") ||
			strings.HasPrefix(call.where, "dag.md#build-bashy-scratch:")) {
			continue
		}
		if mode != "gate" && strings.HasPrefix(call.where, "tools/bashy-build/fixedpoint-offline.sh:") {
			continue
		}
		if strings.Contains(call.where, "dag.md#test-bash-gate:") || call.venue == "darwin signing" {
			// These use separate runtimes and images.
			continue
		}
		if mode != "dist" && (strings.HasPrefix(call.where, releaseTool+"/") ||
			strings.HasPrefix(call.where, "dag.md#dist") ||
			// The per-merge contained gate runs its preflight in mode dist.
			strings.HasPrefix(call.where, "dag.md#contained-gate") ||
			strings.HasPrefix(call.where, "scripts/fetch-signed-runner.sh") ||
			strings.HasPrefix(call.where, "scripts/verify-linux-packages.sh") ||
			strings.HasPrefix(call.where, "scripts/verify-meet-spa-release.sh")) {
			continue
		}
		if strings.HasPrefix(call.where, "dag.md#build-bashy-scratch:") && slices.Contains(call.argv, "--external=true") {
			// The roll passes BUILD_ID from verified commits.txt. The DAG's
			// optional host-git fallback applies to interactive dev builds.
			continue
		}
		active = append(active, call)
	}
	return active
}
