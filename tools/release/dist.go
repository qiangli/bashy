package main

// Local release build/package entry point. GitHub publication is external.
// (Port of the former scripts/dist.py. build-state.json, failure.json,
// release-assets.json, the nFPM configs and --plan are byte-for-byte what it
// wrote; the builds it drives are the same commands with the same env.)

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// NfpmVersion is qiangli/goreleaser 7af3788/go.mod, same packaging library.
const NfpmVersion = "v2.47.0"

// SourceRoles are the independent checkouts a candidate is built from.
var SourceRoles = []string{"bashy", "bash", "outpost", "yoke"}

// SourceModules names each role's module (kept for the plan's documentation).
var SourceModules = map[string]string{
	"bashy": "github.com/qiangli/bashy", "bash": "github.com/qiangli/bash",
	"outpost": "github.com/qiangli/outpost", "yoke": "github.com/qiangli/yoke",
}

// SignedRunners are the targets that embed the signed ycode runner.
var SignedRunners = map[string]bool{"linux/amd64": true, "linux/arm64": true, "darwin/arm64": true, "windows/amd64": true}

var (
	candidateTag = regexp.MustCompile(`^v\d+\.\d+\.\d+(?:-rc\.\d+)?-dev$`)
	fullCommit   = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// bashyExe is the BASHY the release scripts run under (its coreutils
// in-process), never a host or strict-POSIX /bin/sh; git is bashy's own too
// (Sprint 227: no host git binary in the build image).
func bashyExe() string {
	if v, ok := os.LookupEnv("BASHY"); ok {
		return v
	}
	return "bashy"
}

func gitCommand() []string { return []string{bashyExe(), "git"} }

// VCSStamped are the roles whose main module Go stamps with vcs.revision
// (see Members): their build copies keep .git.
var VCSStamped = map[string]bool{"bashy": true, "bash": true, "outpost": true}

// gitShim answers Go's VCS stamping, which runs `git status --porcelain` and
// `git -c log.showsignature=false log -1 --format=%H:%ct`. The build image has
// no git: bashy git serves both. It refuses the global -c and %ct natively
// (yoke stories in Sprint 847), so this shim drops that one -c (bashy git never
// verifies signatures) and composes %ct from %cI. {exe} is the resolved bashy.
const gitShim = `#!{exe}
PATH=${BASHY_GIT_SHIM_PATH:?}
[ "$1" = -c ] && [ "$2" = log.showsignature=false ] && shift 2
if [ "$*" = "log -1 --format=%H:%ct" ]; then
  h=$({exe} git log -1 --format=%H) && t=$({exe} git log -1 --format=%cI) && s=$({exe} date -d "$t" +%s) || exit 1
  echo "$h:$s"; exit 0
fi
exec {exe} git "$@"
`

// InstallGitShim puts a bashy-served `git` first on env's PATH for Go's VCS
// stamping and returns the shim's path. The shim itself runs with the PATH
// env had before (BASHY_GIT_SHIM_PATH), so it never finds itself.
func InstallGitShim(directory string, env environ) (string, error) {
	if err := os.MkdirAll(directory, 0o777); err != nil {
		return "", err
	}
	path, ok := env["PATH"]
	if !ok {
		return "", keyError{"PATH"}
	}
	name, ok := env["BASHY"]
	if !ok {
		name = bashyExe()
	}
	exe := which(name, path)
	if exe == "" {
		exe = name
	}
	shim := filepath.Join(directory, "git")
	if err := os.WriteFile(shim, []byte(strings.ReplaceAll(gitShim, "{exe}", exe)), 0o755); err != nil {
		return "", err
	}
	if err := os.Chmod(shim, 0o755); err != nil {
		return "", err
	}
	env["BASHY_GIT_SHIM_PATH"] = path
	env["PATH"] = directory + string(os.PathListSeparator) + path
	// A stray __pycache__ in a build copy would read as vcs.modified=true.
	env["PYTHONDONTWRITEBYTECODE"] = "1"
	return shim, nil
}

// ReadLock parses tools/bashy-build/image.lock.
func ReadLock(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	lock := map[string]string{}
	for _, line := range splitLines(string(data)) {
		if line != "" && !strings.HasPrefix(line, "#") && strings.Contains(line, "=") {
			k, v, _ := strings.Cut(line, "=")
			lock[k] = v
		}
	}
	return lock, nil
}

// splitLines is str.splitlines() for the line endings that occur in files.
func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	lines := strings.Split(s, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// resolvePath is pathlib's non-strict Path.resolve().
func resolvePath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real
	}
	parent := filepath.Dir(abs)
	if parent == abs {
		return abs
	}
	return filepath.Join(resolvePath(parent), filepath.Base(abs))
}

// LoadInputs reads dist-inputs.json and resolves each role's checkout.
func LoadInputs(path string) (Object, map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	v, err := Loads(data)
	if err != nil {
		return nil, nil, err
	}
	inputs, err := asObject(v, "inputs")
	if err != nil {
		return nil, nil, err
	}
	tag, _ := inputs.Get("tag")
	if tag == nil {
		tag = ""
	}
	ts, ok := tag.(string)
	if !ok {
		return nil, nil, errors.New("expected string or bytes-like object")
	}
	if !candidateTag.MatchString(ts) {
		return nil, nil, errors.New("an exact -dev candidate tag is required")
	}
	sv, err := inputs.Need("sources")
	if err != nil {
		return nil, nil, err
	}
	sources, err := asObject(sv, "sources")
	if err != nil {
		return nil, nil, err
	}
	roots := map[string]string{}
	seen := map[string]bool{}
	for _, role := range SourceRoles {
		rv, err := sources.Need(role)
		if err != nil {
			return nil, nil, err
		}
		source, err := asObject(rv, role)
		if err != nil {
			return nil, nil, err
		}
		commit, err := needString(source, "commit")
		if err != nil {
			return nil, nil, err
		}
		if !fullCommit.MatchString(commit) {
			return nil, nil, fmt.Errorf("full source commit required: %s", role)
		}
		relative, err := needString(source, "path")
		if err != nil {
			return nil, nil, err
		}
		if filepath.IsAbs(relative) || strings.HasPrefix(relative, "/") || contains(pathParts(relative), "..") {
			return nil, nil, errors.New("source paths must stay within the prepared source root")
		}
		root := resolvePath(filepath.Join(filepath.Dir(path), relative))
		roots[role] = root
		seen[root] = true
	}
	if len(seen) != len(SourceRoles) {
		return nil, nil, errors.New("independent source roles must have independent checkouts")
	}
	return inputs, roots, nil
}

func pathParts(p string) []string {
	return strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == filepath.Separator })
}

func needString(o Object, key string) (string, error) {
	v, err := o.Need(key)
	if err != nil {
		return "", err
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("%s is not a string", key)
	}
	return s, nil
}

// inputCommit is inputs["sources"][role]["commit"] (validated by LoadInputs).
func inputCommit(inputs Object, role string) string {
	sources, _ := inputs.Get("sources")
	source, _ := sources.(Object).Get(role)
	commit, _ := source.(Object).Get("commit")
	return commit.(string)
}

func inputSources(inputs Object) any {
	v, _ := inputs.Get("sources")
	return v
}

func inputTag(inputs Object) string {
	v, _ := inputs.Get("tag")
	return v.(string)
}

// ---- environment and commands ----

type environ map[string]string

func currentEnviron() environ {
	env := environ{}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" {
			env[k] = v
		}
	}
	return env
}

// with is dict(env, **overrides).
func (e environ) with(kv ...string) environ {
	out := environ{}
	for k, v := range e {
		out[k] = v
	}
	for i := 0; i+1 < len(kv); i += 2 {
		out[kv[i]] = kv[i+1]
	}
	return out
}

func (e environ) list() []string {
	out := make([]string, 0, len(e))
	for k, v := range e {
		out = append(out, k+"="+v)
	}
	return out
}

func needEnv(key string) (string, error) {
	v, ok := os.LookupEnv(key)
	if !ok {
		return "", keyError{key}
	}
	return v, nil
}

// which is shutil.which(name, path=pathList).
func which(name, pathList string) string {
	if strings.ContainsRune(name, '/') || strings.ContainsRune(name, filepath.Separator) {
		if isExecutable(name) {
			return name
		}
		return ""
	}
	exts := []string{""}
	if runtime.GOOS == "windows" {
		exts = []string{"", ".exe", ".bat", ".cmd"}
	}
	for _, dir := range filepath.SplitList(pathList) {
		if dir == "" {
			dir = "."
		}
		for _, ext := range exts {
			if p := filepath.Join(dir, name+ext); isExecutable(p) {
				return p
			}
		}
	}
	return ""
}

func isExecutable(p string) bool {
	fi, err := os.Stat(p)
	if err != nil || fi.IsDir() {
		return false
	}
	return runtime.GOOS == "windows" || fi.Mode()&0o111 != 0
}

// command builds argv the way Popen does: a bare program name is looked up
// in the CHILD's PATH (env), or in this process's PATH when env is nil.
func command(argv []string, cwd string, env environ) *exec.Cmd {
	pathList := os.Getenv("PATH")
	if env != nil {
		pathList = env["PATH"]
	}
	cmd := &exec.Cmd{Path: argv[0], Args: argv, Dir: cwd}
	if !strings.ContainsRune(argv[0], '/') && !strings.ContainsRune(argv[0], filepath.Separator) {
		if p := which(argv[0], pathList); p != "" {
			cmd.Path = p
		} else {
			cmd.Err = &exec.Error{Name: argv[0], Err: exec.ErrNotFound}
		}
	}
	if env != nil {
		cmd.Env = env.list()
	}
	return cmd
}

func output(argv []string, cwd string, env environ) (string, error) {
	return checkOutput(command(argv, cwd, env))
}

func cleanSource(path, expected string) error {
	git := gitCommand()
	sha, err := output(append(git, "-C", path, "rev-parse", "HEAD"), "", nil)
	if err != nil {
		return err
	}
	dirty, err := output(append(git, "-C", path, "status", "--porcelain"), "", nil)
	if err != nil {
		return err
	}
	if strings.TrimSpace(sha) != expected || strings.TrimSpace(dirty) != "" {
		return fmt.Errorf("source identity/cleanliness differs: %s", filepath.Base(path))
	}
	return nil
}

const runnerEmbed = "external/ollama/runner_embed"

// IsolatedModcache shares extracted modules for reading and returns the private
// copy of mutable, when requested. Go writes download metadata in the overlay.
func IsolatedModcache(shared, destination, mutable string) (string, error) {
	shared, err := filepath.Abs(shared)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o777); err != nil {
		return "", err
	}
	if err := os.Mkdir(destination, 0o777); err != nil {
		return "", err
	}
	if err := seedModuleDownloads(shared, destination); err != nil {
		return "", err
	}
	var private string
	var walk func(current string) error
	walk = func(current string) error {
		entries, err := os.ReadDir(current)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if current == shared && e.Name() == "cache" {
				continue
			}
			source := filepath.Join(current, e.Name())
			name, version, versioned := strings.Cut(e.Name(), "@")
			if !versioned {
				if e.IsDir() {
					if err := walk(source); err != nil {
						return err
					}
				}
				continue
			}
			if fi, err := os.Stat(source); err != nil || !fi.IsDir() {
				continue
			}
			relative, err := filepath.Rel(shared, source)
			if err != nil {
				return err
			}
			// A download interrupted during extraction must be unpacked by Go
			// in the overlay, even if the shared cache still holds the zip.
			partial := filepath.Join(shared, "cache", "download", filepath.Dir(relative), name, "@v", version+".partial")
			if _, err := os.Stat(partial); !errors.Is(err, fs.ErrNotExist) {
				if err != nil {
					return err
				}
				continue
			}
			target := filepath.Join(destination, relative)
			if err := os.MkdirAll(filepath.Dir(target), 0o777); err != nil {
				return err
			}
			if source == filepath.Clean(mutable) {
				if err := copyRunnerModule(source, target); err != nil {
					return err
				}
				private = target
			} else if err := os.Symlink(source, target); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(shared); err != nil {
		return "", err
	}
	if mutable != "" && private == "" {
		return "", fmt.Errorf("pinned yoke module %q was not copied from module cache %s", mutable, shared)
	}
	return private, nil
}

func copyRunnerModule(source, target string) error {
	if err := copyTree(source, target); err != nil {
		return err
	}
	embed := target
	for _, component := range strings.Split(runnerEmbed, "/") {
		embed = filepath.Join(embed, component)
		info, err := os.Lstat(embed)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("runner embed path is not a private directory: %s", embed)
		}
	}
	if err := os.Chmod(embed, 0o755); err != nil {
		return err
	}
	for _, blob := range []string{"ycode-runner.gz", "ycode-runner.sigstore.json"} {
		if err := os.Remove(filepath.Join(embed, blob)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// Go publishes zip archives by rename. The overlay can read them through
// links while keeping locks, checksums and other writable files private.
func seedModuleDownloads(shared, destination string) error {
	downloads := filepath.Join("cache", "download")
	source := filepath.Join(shared, downloads)
	return filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if path == source && errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		target := filepath.Join(destination, downloads, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if filepath.Base(filepath.Dir(path)) == "@v" {
			switch filepath.Ext(path) {
			case ".zip":
				return os.Symlink(path, target)
			case ".mod", ".info", ".ziphash":
				return CopyFile2(path, target)
			}
			if entry.Name() == "list" {
				return CopyFile2(path, target)
			}
		} else if strings.HasPrefix(rel, "sumdb"+string(filepath.Separator)) && entry.Type().IsRegular() {
			return CopyFile2(path, target)
		}
		return nil
	})
}

// copyTree is shutil.copytree(src, dst, symlinks=True).
func copyTree(src, dst string) error { return copyTreeIgnore(src, dst, nil) }

// copyTreeIgnore is copytree with ignore=: entries whose name ignore accepts
// are left behind at every depth (shutil.ignore_patterns).
func copyTreeIgnore(src, dst string, ignore func(name string) bool) error {
	fi, err := os.Stat(src)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o777); err != nil {
		return err
	}
	if err := os.Mkdir(dst, 0o777); err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		if ignore != nil && ignore(e.Name()) {
			continue
		}
		s, d := filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())
		li, err := os.Lstat(s)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		switch {
		case li.Mode()&os.ModeSymlink != 0:
			link, err := os.Readlink(s)
			if err == nil {
				err = os.Symlink(link, d)
			}
			if err == nil {
				err = lutimes(d, accessTime(li), li.ModTime())
			}
			if err != nil {
				errs = append(errs, err)
			}
		case li.IsDir():
			if err := copyTreeIgnore(s, d, ignore); err != nil {
				errs = append(errs, err)
			}
		default:
			if err := CopyFile2(s, d); err != nil {
				errs = append(errs, err)
			}
		}
	}
	if err := copyStat(dst, fi); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// ---- the driver ----

// Dist is one local release build.
type Dist struct {
	root        string
	inputs      Object
	sources     map[string]string
	destination string
	jobs        int
	budget      int
	startedWall float64
	started     time.Time
	deadline    time.Time
	guard       sync.Mutex
	nativeBin   string
	timings     []any
	platforms   Object
	lock        map[string]string
	env         environ
	tools       string
	toolReceipt any
	cache       string
	moduleCache string
	work        string
	logs        string
	nfpm        string
	mutableYoke string
}

func roundSeconds(d time.Duration) Float {
	return Float(math.Round(d.Seconds()*1000) / 1000)
}

func stringList(o Object, key string) []string {
	v, _ := o.Get(key)
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, x := range list {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func loadJSONObject(path string) (Object, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	v, err := Loads(data)
	if err != nil {
		return nil, err
	}
	return asObject(v, filepath.Base(path))
}

func (d *Dist) requireBuilder() error {
	if os.Getenv("BASHY_BUILD_RUN") != "1" {
		return errors.New("the locked previous-release builder is required")
	}
	sum, err := Digest("/bashy")
	if err != nil {
		return err
	}
	if sum != d.lock["bashy_sha256"] {
		return errors.New("the locked previous-release builder is required")
	}
	return nil
}

// NewDist validates the locked builder and prepares the run's directories.
func NewDist(root string, inputs Object, sources map[string]string, destination string, jobs, budget int) (*Dist, error) {
	now := time.Now()
	d := &Dist{root: root, inputs: inputs, sources: sources, destination: destination, jobs: jobs, budget: budget,
		startedWall: float64(now.UnixNano()) / 1e9, started: now, timings: []any{}}
	d.deadline = d.started.Add(time.Duration(budget) * time.Second)
	var err error
	if d.platforms, err = loadJSONObject(filepath.Join(root, "release/platforms.json")); err != nil {
		return nil, err
	}
	if d.lock, err = ReadLock(filepath.Join(root, "tools/bashy-build/image.lock")); err != nil {
		return nil, err
	}
	if err := d.requireBuilder(); err != nil {
		return nil, err
	}
	d.env = currentEnviron().with("GOWORK", "off", "GOTOOLCHAIN", "local", "CGO_ENABLED", "0", "GOFLAGS", "-p=1",
		"GOMAXPROCS", strconv.Itoa(max(1, 8/jobs)), "GOMEMLIMIT", "2GiB", "BASHY", "/bashy")
	tmp, err := needEnv("GOTMPDIR")
	if err != nil {
		return nil, err
	}
	if d.work, err = os.MkdirTemp(tmp, "dist-"); err != nil {
		return nil, err
	}
	if _, err := InstallGitShim(filepath.Join(d.work, "git-shim"), d.env); err != nil {
		return nil, err
	}
	d.tools = filepath.Join(filepath.Dir(root), "build-tools")
	if fi, err := os.Stat(filepath.Join(d.tools, "bin")); err == nil && fi.IsDir() {
		path, ok := d.env["PATH"]
		if !ok {
			return nil, keyError{"PATH"}
		}
		d.env["PATH"] = filepath.Join(d.tools, "bin") + string(os.PathListSeparator) + path
	}
	if receipt := filepath.Join(d.tools, "tool-receipt.json"); isRegular(receipt) {
		obj, err := loadJSONObject(receipt)
		if err != nil {
			return nil, err
		}
		d.toolReceipt = obj
		hv, err := obj.Need("hashes")
		if err != nil {
			return nil, err
		}
		hashes, err := asObject(hv, "hashes")
		if err != nil {
			return nil, err
		}
		for _, kv := range hashes {
			sum, err := Digest(filepath.Join(d.tools, kv.Key))
			if err != nil {
				return nil, err
			}
			if want, ok := kv.Val.(string); !ok || sum != want {
				return nil, errors.New("qualified build-tool hash differs: " + kv.Key)
			}
		}
	} else {
		d.toolReceipt = nil
	}
	if d.cache, err = needEnv("GOMODCACHE"); err != nil {
		return nil, err
	}
	d.logs = filepath.Join(destination, "logs")
	if err := os.MkdirAll(d.logs, 0o777); err != nil {
		return nil, err
	}
	return d, nil
}

var logName = regexp.MustCompile(`[^a-zA-Z0-9_.-]`)

func (d *Dist) record(name string, elapsed Float, status int) {
	d.guard.Lock()
	d.timings = append(d.timings, Object{{"stage", name}, {"elapsed_seconds", elapsed}, {"exit_code", status}})
	d.guard.Unlock()
	fmt.Printf("dist: %s: %ss\n", name, pyFloat(float64(elapsed)))
}

// Run executes one timed, logged stage inside the remaining budget. cwd ""
// inherits; env nil uses the dist environment.
func (d *Dist) Run(name string, argv []string, cwd string, env environ) (err error) {
	start := time.Now()
	remaining := d.deadline.Sub(start)
	if remaining <= 0 {
		return errors.New("dist budget exhausted before " + name)
	}
	if env == nil {
		env = d.env
	}
	log := filepath.Join(d.logs, logName.ReplaceAllString(name, "_")+".log")
	status := -1
	defer func() { d.record(name, roundSeconds(time.Since(start)), status) }()
	stream, err := os.Create(log)
	if err != nil {
		return err
	}
	defer stream.Close()
	cmd := command(argv, cwd, env)
	cmd.Stdout, cmd.Stderr = stream, stream
	newSession(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	statusOf := func(err error) int {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exitStatus(exit)
		}
		if err != nil {
			return -1
		}
		return 0
	}
	timer := time.NewTimer(remaining)
	defer timer.Stop()
	select {
	case werr := <-done:
		status = statusOf(werr)
	case <-timer.C:
		terminateGroup(cmd)
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			killGroup(cmd)
			<-done
		}
		return errors.New("dist budget exhausted during " + name)
	}
	if status != 0 {
		return fmt.Errorf("%s failed (%d); see %s", name, status, filepath.Base(log))
	}
	return nil
}

// Prepare downloads modules, pins nFPM and warms the signed-runner cache.
func (d *Dist) Prepare() error {
	if err := d.requireBuilder(); err != nil {
		return err
	}
	// rpm file lists are read by tools/pkglist (Go); no rpm binary is staged.
	for _, name := range []string{"tar"} {
		if which(name, d.env["PATH"]) == "" {
			return errors.New("missing package reader " + name + " in the locked build image")
		}
	}
	if err := d.prepareModuleCache(); err != nil {
		return err
	}
	for _, role := range SourceRoles {
		source := d.sources[role]
		if err := cleanSource(source, inputCommit(d.inputs, role)); err != nil {
			return err
		}
		module := source
		if role == "yoke" {
			module = filepath.Join(source, "external/otel")
		}
		if err := d.Run("download-"+role, []string{"go", "mod", "download"}, module, nil); err != nil {
			return err
		}
	}
	dir, err := output([]string{"go", "list", "-mod=readonly", "-m", "-f", "{{.Dir}}", "github.com/qiangli/yoke"}, d.sources["bashy"], d.env)
	if err != nil {
		return err
	}
	d.mutableYoke = strings.TrimSpace(dir)
	if d.mutableYoke == "" {
		return errors.New("pinned yoke module directory is missing")
	}
	checkoutPins, err := os.ReadFile(filepath.Join(d.sources["yoke"], runnerEmbed, "extract.go"))
	if err != nil {
		return err
	}
	modulePins, err := os.ReadFile(filepath.Join(d.mutableYoke, runnerEmbed, "extract.go"))
	if err != nil {
		return err
	}
	if !bytes.Equal(checkoutPins, modulePins) {
		return errors.New("checkout and build module have different runner pins")
	}
	gocache, err := needEnv("GOCACHE")
	if err != nil {
		return err
	}
	d.nfpm = filepath.Join(filepath.Dir(filepath.Clean(gocache)), "dist-tools", "nfpm")
	if d.env["BASHY_OFFLINE"] == "1" {
		if _, err := verifyClosure(closureRoot); err != nil {
			return err
		}
		d.nfpm = closureRoot + "/nfpm"
	} else if !exists(d.nfpm) {
		if err := os.MkdirAll(filepath.Dir(d.nfpm), 0o777); err != nil {
			return err
		}
		if err := d.Run("nfpm-bootstrap", []string{"go", "install", "github.com/goreleaser/nfpm/v2/cmd/nfpm@" + NfpmVersion}, "",
			d.env.with("GOBIN", filepath.Dir(d.nfpm))); err != nil {
			return err
		}
	}
	info, err := output([]string{"go", "version", "-m", d.nfpm}, "", nil)
	if err != nil {
		return err
	}
	if !strings.Contains(info, "github.com/goreleaser/nfpm/v2\t"+NfpmVersion) {
		return errors.New("cached nFPM does not match its pinned version")
	}
	// Stock releases do not embed or download the Ollama runner (S990.1);
	// scripts/build-host-release.sh fetches its own runner when needed.
	return nil
}

func (d *Dist) prepareModuleCache() error {
	d.moduleCache = filepath.Join(d.work, "modules")
	if _, err := IsolatedModcache(d.cache, d.moduleCache, ""); err != nil {
		return err
	}
	d.env = d.env.with("GOMODCACHE", d.moduleCache)
	return nil
}

func (d *Dist) runnerCache() string {
	if d.env["BASHY_OFFLINE"] == "1" {
		return closureRoot + "/signed-runner"
	}
	return filepath.Join(filepath.Dir(d.work), "signed-runner")
}

// Warm the verifier and asset cache without staging into any source tree.
func (d *Dist) warmRunnerCache() error {
	return d.Run("signed-runner-cache", []string{bashyExe(), "scripts/fetch-signed-runner.sh", "linux", "amd64"},
		d.sources["bashy"], d.env.with("SIGNED_RUNNER_CACHE", d.runnerCache(),
			"YOKE_DIR", d.sources["yoke"], "SIGNED_RUNNER_CACHE_ONLY", "1"))
}

func (d *Dist) targetModuleEnv(workspace, goos, arch string) (environ, error) {
	moduleCache := filepath.Join(workspace, "modules")
	privateYoke, err := IsolatedModcache(d.moduleCache, moduleCache, d.mutableYoke)
	if err != nil {
		return nil, err
	}
	return d.env.with("GOOS", goos, "GOARCH", arch, "GOMODCACHE", moduleCache,
		"SIGNED_RUNNER_CACHE", d.runnerCache(),
		"YOKE_DIR", privateYoke, "SIGNED_RUNNER_CACHE_ONLY", "0"), nil
}

func (d *Dist) stageRunner(goos, arch, source string, env environ) error {
	return d.Run(goos+"/"+arch+"-runner", []string{bashyExe(), "scripts/fetch-signed-runner.sh", goos, arch}, source, env)
}

// pinMtimes sets every non-directory under root (symlinks themselves, not
// their targets) to stamp: os.walk + os.utime(follow_symlinks=False).
func pinMtimes(root string, stamp time.Time) error {
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil // os.walk ignores unreadable directories
		}
		if entry.IsDir() {
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			if fi, err := os.Stat(path); err == nil && fi.IsDir() {
				return nil // a link to a directory is a dirname to os.walk
			}
		}
		return lutimes(path, stamp, stamp)
	})
}

// Target builds every product of one GOOS/GOARCH into products/GOOS/GOARCH.
func (d *Dist) Target(target string) error {
	goos, arch, _ := strings.Cut(target, "/")
	workspace := filepath.Join(d.work, goos, arch)
	if err := os.MkdirAll(filepath.Dir(workspace), 0o777); err != nil {
		return err
	}
	if err := os.Mkdir(workspace, 0o777); err != nil {
		return err
	}
	git := gitCommand()
	sources := map[string]string{}
	for _, role := range SourceRoles {
		original := d.sources[role]
		cp := filepath.Join(workspace, role)
		// Each target builds in its own copy of the pinned, clean checkout
		// (a git clone per target cost ~30 s each: bashy git has no
		// --shared). The repositories whose binaries ship are copied whole,
		// .git included, so Go stamps vcs.revision (bashy src fetch reads
		// it) and the copy's git status is exactly the clean original's;
		// yoke's large .git stays behind.
		start := time.Now()
		var ignore func(string) bool
		if !VCSStamped[role] {
			ignore = func(name string) bool { return name == ".git" }
		}
		if err := copyTreeIgnore(original, cp, ignore); err != nil {
			return err
		}
		d.guard.Lock()
		d.timings = append(d.timings, Object{{"stage", target + "-source-" + role}, {"elapsed_seconds", roundSeconds(time.Since(start))}, {"exit_code", 0}})
		d.guard.Unlock()
		// Command adapters judge their cached binary stale by file mtime; pin
		// the copy's mtimes to its commit time so the shared adapter cache
		// stays warm.
		commitTime, err := headCommitTime(original)
		if err != nil {
			return err
		}
		if err := pinMtimes(cp, time.Unix(commitTime.Unix(), 0)); err != nil {
			return err
		}
		sources[role] = cp
	}
	env, err := d.targetModuleEnv(workspace, goos, arch)
	if err != nil {
		return err
	}
	stage := filepath.Join(d.destination, "products", goos, arch)
	if err := os.MkdirAll(filepath.Dir(stage), 0o777); err != nil {
		return err
	}
	if err := os.Mkdir(stage, 0o777); err != nil {
		return err
	}
	suffix := ""
	if goos == "windows" {
		suffix = ".exe"
	}
	base := strings.TrimSuffix(inputTag(d.inputs), "-dev")
	sourceSHA := inputCommit(d.inputs, "bashy")
	pin, err := output([]string{"go", "list", "-m", "-f", "{{.Version}}", "github.com/qiangli/bash"}, sources["bashy"], env)
	if err != nil {
		return err
	}
	pin = strings.TrimSpace(pin)
	rev := pin
	if i := strings.LastIndex(pin, "-"); i >= 0 {
		rev = pin[i+1:]
	}
	runtimeSHA, err := output(append(append([]string{}, git...), "rev-parse", rev), d.sources["bash"], nil)
	if err != nil {
		return err
	}
	runtimeSHA = strings.TrimSpace(runtimeSHA)
	runtimeTime, err := output(append(append([]string{}, git...), "show", "-s", "--format=%cI", runtimeSHA), d.sources["bash"], nil)
	if err != nil {
		return err
	}
	runtimeTime = strings.TrimSpace(runtimeTime)
	strip := ""
	if goos != "linux" {
		// Linux keeps its symbol table so runtime.fwdSig stays present (S990.1).
		strip = "-s "
	}
	flags := fmt.Sprintf("%s-w -X github.com/bashsharp/bashsharp/cli.bashVersion=5.3.0(1)-bashy-%s "+
		"-X github.com/bashsharp/bashsharp/cli.buildID=%s "+
		"-X github.com/bashsharp/bashsharp/transpile.ShellRuntimeCommit=%s "+
		"-X github.com/bashsharp/bashsharp/transpile.ShellRuntimeCommitTime=%s", strip, base, sourceSHA, runtimeSHA, runtimeTime)
	// The stock release ships without the embedded Ollama runner (S990.1).
	// The engines/host build (scripts/build-host-release.sh) keeps embed_runner.
	tags := ""
	bashyBin := filepath.Join(stage, "bashy"+suffix)
	if err := d.Run(target+"-bashy", []string{bashyExe(), "scripts/build-bashy-artifact.sh", bashyBin, flags, tags}, sources["bashy"], env.with("BASHY_EXE", "/bashy")); err != nil {
		return err
	}
	if _, err := checkSizeFile(target, bashyBin); err != nil {
		return err
	}
	hostEnv := env.with()
	delete(hostEnv, "GOOS")
	delete(hostEnv, "GOARCH")
	// The tracked SPA's freshness against its source is a source gate
	// (bashy dag test requires test-meet-spa-fresh), not a release step: the
	// bashy-based build image has no node or pnpm, by design (no package
	// manager in the self-build, Sprint 227). The release checks only that
	// each binary embeds the tracked bundle (-spa below).
	shellSHA := inputCommit(d.inputs, "bash")
	shellTime, err := output(append(append([]string{}, git...), "show", "-s", "--format=%cI", shellSHA), d.sources["bash"], nil)
	if err != nil {
		return err
	}
	shellTime = strings.TrimSpace(shellTime)
	shellFlags := "-s " + strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(flags, sourceSHA, shellSHA), runtimeSHA, shellSHA), runtimeTime, shellTime)
	// The pinned product runtime snapshots inherited signal dispositions.
	// Native and cross builds therefore have the same one-file shell layout.
	for _, shell := range []string{"bash", "sh"} {
		name := shell + suffix
		if err := d.Run(target+"-"+shell, []string{bashyExe(), "../scripts/go-product.sh", "build", "-mod=readonly", "-trimpath", "-ldflags", shellFlags, "-o", filepath.Join(stage, name), "./" + shell},
			filepath.Join(sources["bash"], "cmd"), env.with("BASHY_EXE", "")); err != nil {
			return err
		}
	}
	outpostSHA := inputCommit(d.inputs, "outpost")
	outpostFlags := fmt.Sprintf("-s -w -X github.com/qiangli/outpost/internal/agent.releaseTag=%s -X github.com/qiangli/outpost/internal/agent.ldCommit=%s -X github.com/qiangli/outpost/internal/agent.ldDirty=false", base, outpostSHA)
	if err := d.Run(target+"-outpost", []string{"go", "build", "-mod=readonly", "-trimpath", "-tags", "fb_archives", "-ldflags", outpostFlags, "-o", filepath.Join(stage, "outpost"+suffix), "./cmd/outpost"}, sources["outpost"], env); err != nil {
		return err
	}
	if goos == "linux" {
		if err := d.Run(target+"-scratch", []string{bashyExe(), "scripts/build-bashy-artifact.sh", filepath.Join(stage, "bashy-scratch"), flags, "bashy_scratch"}, sources["bashy"], env.with("BASHY_EXE", "/bashy")); err != nil {
			return err
		}
	}
	if target == runtime.GOOS+"/"+runtime.GOARCH {
		d.guard.Lock()
		d.nativeBin = startupBinary(stage, goos)
		d.guard.Unlock()
	}
	// The SPA runtime smoke runs the native target. The Linux release binary
	// loads glibc (purego) and the bashy-based build image has none, so on
	// Linux the smoke runs this release's static scratch build of the same
	// version: the room is served by the same meet adapter either way.
	spaEnv := hostEnv
	if goos == "linux" {
		spaEnv = hostEnv.with("BASHY_SPA_SMOKE_BINARY", filepath.Join(stage, "bashy-scratch"))
	}
	if err := d.Run(target+"-spa", []string{bashyExe(), "scripts/verify-meet-spa-release.sh", bashyBin, goos + "_" + arch}, sources["bashy"], spaEnv); err != nil {
		return err
	}
	if contains(stringList(d.platforms, "otel_platforms"), target) {
		if err := d.Run(target+"-otel", []string{"go", "build", "-trimpath", "-ldflags=-s -w", "-o", filepath.Join(stage, "otel"+suffix), "./cmd/otel"}, filepath.Join(sources["yoke"], "external/otel"), env); err != nil {
			return err
		}
	}
	sbom := filepath.Join(d.destination, "metadata/sbom")
	if err := os.MkdirAll(sbom, 0o777); err != nil {
		return err
	}
	return d.Run(target+"-sbom", []string{"/bashy", "release", "sbom", "--binary", bashyBin, "--gate", "--os", goos, "--arch", arch, "-o", filepath.Join(sbom, fmt.Sprintf("bashy-%s-%s.spdx.json", goos, arch))}, sources["bashy"], env)
}

// Build prepares, then builds every platform with at most jobs in flight.
// Like the Python pool it lets every started target finish and reports the
// first failure to complete.
func (d *Dist) Build() error {
	if err := d.Prepare(); err != nil {
		return err
	}
	platforms := stringList(d.platforms, "platforms")
	var (
		mu    sync.Mutex
		first error
		wg    sync.WaitGroup
	)
	queue := make(chan string)
	for w := 0; w < d.jobs; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for target := range queue {
				if err := d.Target(target); err != nil {
					mu.Lock()
					if first == nil {
						first = err
					}
					mu.Unlock()
				}
			}
		}()
	}
	for _, target := range platforms {
		queue <- target
	}
	close(queue)
	wg.Wait()
	if first != nil {
		return first
	}
	return d.checkNativeStartup()
}

// startupBinary picks the product whose startup time Build measures. The stock
// Linux binary loads glibc and the FROM-scratch build image has no loader, so
// on Linux it is this release's static scratch build of the same source, as in
// the SPA smoke.
func startupBinary(stage, goos string) string {
	switch goos {
	case "linux":
		return filepath.Join(stage, "bashy-scratch")
	case "windows":
		return filepath.Join(stage, "bashy.exe")
	}
	return filepath.Join(stage, "bashy")
}

// checkNativeStartup enforces the startup limit on the machine that builds.
func (d *Dist) checkNativeStartup() error {
	if d.nativeBin == "" {
		return fmt.Errorf("limits: startup limit not measured: %s/%s is not in release/platforms.json - build the release on a listed platform", runtime.GOOS, runtime.GOARCH)
	}
	_, err := checkStartup(d.nativeBin, []string{"-c", ":"}, startupLimitDelta, startupSampleRuns, startupMaxRounds)
	return err
}

func (d *Dist) timingsCopy() []any {
	d.guard.Lock()
	defer d.guard.Unlock()
	return append([]any{}, d.timings...)
}

// Checkpoint records the built (unsealed) candidate in build-state.json.
func (d *Dist) Checkpoint() error {
	state := Object{{"inputs", d.inputs}, {"started_unix", Float(d.startedWall)}, {"timings", d.timingsCopy()},
		{"jobs", d.jobs}, {"budget", d.budget}, {"nfpm", d.nfpm}, {"complete", false}}
	return os.WriteFile(filepath.Join(d.destination, "build-state.json"), []byte(Indent2(state)+"\n"), 0o666)
}

// Resume reloads build-state.json for a package-only run.
func (d *Dist) Resume() error {
	state, err := loadJSONObject(filepath.Join(d.destination, "build-state.json"))
	if err != nil {
		return err
	}
	inputs, err := state.Need("inputs")
	if err != nil {
		return err
	}
	jobs, err := state.Need("jobs")
	if err != nil {
		return err
	}
	budget, err := state.Need("budget")
	if err != nil {
		return err
	}
	if !pyEqual(inputs, d.inputs) || !pyEqual(jobs, d.jobs) || !pyEqual(budget, d.budget) {
		return errors.New("packaging inputs or limits differ from built candidate")
	}
	sv, err := state.Need("started_unix")
	if err != nil {
		return err
	}
	started, ok := number(sv)
	if !ok {
		return errors.New("started_unix is not a number")
	}
	d.startedWall, _ = started.Float64()
	elapsed := time.Duration((float64(time.Now().UnixNano())/1e9 - d.startedWall) * float64(time.Second))
	d.started = time.Now().Add(-elapsed)
	d.deadline = d.started.Add(time.Duration(d.budget) * time.Second)
	tv, err := state.Need("timings")
	if err != nil {
		return err
	}
	timings, ok := tv.([]any)
	if !ok {
		return errors.New("timings is not a list")
	}
	d.guard.Lock()
	d.timings = timings
	d.guard.Unlock()
	if d.nfpm, err = needString(state, "nfpm"); err != nil {
		return err
	}
	for _, role := range SourceRoles {
		if err := cleanSource(d.sources[role], inputCommit(d.inputs, role)); err != nil {
			return err
		}
	}
	return nil
}

// Seal packages the signed products, checks the Linux packages and writes
// release-assets.json.
func (d *Dist) Seal() error {
	signature := filepath.Join(d.destination, "metadata/signature-status/darwin-arm64.json")
	if !isRegular(signature) {
		return errors.New("native Darwin signing finish/status required before packaging")
	}
	signing, err := loadJSONObject(signature)
	if err != nil {
		return err
	}
	if v, _ := signing.Get("signed"); func() bool { _, ok := v.(bool); return !ok }() {
		return errors.New("invalid native Darwin signing status")
	}
	start := time.Now()
	platforms := stringList(d.platforms, "platforms")
	expected := map[string]string{}
	for _, role := range []string{"bashy", "outpost", "bash", "sh"} {
		source := role
		if role == "bash" || role == "sh" {
			source = "bash"
		}
		expected[role] = inputCommit(d.inputs, source)
	}
	layouts, assets, err := Package(d.sources["bashy"], d.sources["outpost"], filepath.Join(d.destination, "products"), d.destination,
		inputTag(d.inputs), platforms, stringList(d.platforms, "otel_platforms"), d.nfpm, PackageOptions{
			Run:      func(name string, argv []string) error { return d.Run(name, argv, "", nil) },
			Expected: expected,
		})
	if err != nil {
		return err
	}
	if err := d.Run("linux-package-contents", []string{bashyExe(), "scripts/verify-linux-packages.sh", filepath.Join(d.destination, "assets")}, d.sources["bashy"], nil); err != nil {
		return err
	}
	d.guard.Lock()
	d.timings = append(d.timings, Object{{"stage", "package-checksum"}, {"elapsed_seconds", roundSeconds(time.Since(start))}, {"exit_code", 0}})
	d.guard.Unlock()
	elapsed := roundSeconds(time.Since(d.started))
	profiles := Object{}
	for _, target := range platforms {
		profiles = profiles.With(target, "unavailable-no-embed")
	}
	budgetMet := float64(elapsed) <= float64(d.budget)
	report := Object{
		{"schema", "bashy-dist-v1"}, {"source_sha", inputCommit(d.inputs, "bashy")},
		{"tag", inputTag(d.inputs)}, {"sources", inputSources(d.inputs)},
		{"builder", Object{{"version", d.lock["bashy_version"]}, {"image", d.lock["image"]}, {"digest", d.lock["image_digest"]}}},
		{"auxiliary_tool_receipt", d.toolReceipt},
		{"jobs", d.jobs}, {"package_workers", PackageWorkers}, {"cpu_limit", 8}, {"cache", "persistent Go build/download caches; isolated mutable runner modules"},
		{"elapsed_seconds", elapsed}, {"budget_seconds", d.budget}, {"budget_met", budgetMet},
		{"signature_status", Object{{"darwin/arm64", signing}}},
		{"runner_profiles", profiles},
		{"complete", true}, {"assets", assets}, {"layouts", layouts}, {"timings", d.timingsCopy()},
	}
	if err := os.WriteFile(filepath.Join(d.destination, "release-assets.json"), []byte(Indent2(report)+"\n"), 0o666); err != nil {
		return err
	}
	if !budgetMet {
		return errors.New("complete dist exceeded the measured budget; publication is blocked")
	}
	return nil
}

const distUsage = "usage: release dist [-h] [--repo REPO] [--inputs INPUTS] [--dist DIST] [--jobs JOBS] [--budget-seconds BUDGET_SECONDS] [--plan] [--build-only | --package-only]"

// mainDist is the `dist` subcommand (formerly scripts/dist.py).
func mainDist(args []string) int {
	p := newArgParser("release dist", distUsage)
	repo := p.str("--repo", ".")
	inputsFlag := p.str("--inputs", "")
	distFlag := p.str("--dist", "")
	jobsFlag := p.str("--jobs", "2")
	budgetFlag := p.str("--budget-seconds", "300")
	plan := p.flag("--plan")
	buildOnly := p.flag("--build-only")
	packageOnly := p.flag("--package-only")
	if rest, code := p.parse(args); code >= 0 {
		return code
	} else if len(rest) > 0 {
		return p.fail("unrecognized arguments: " + strings.Join(rest, " "))
	}
	if *buildOnly && *packageOnly {
		return p.fail("argument --package-only: not allowed with argument --build-only")
	}
	jobs, err := strconv.Atoi(strings.TrimSpace(*jobsFlag))
	if err != nil {
		return p.fail(fmt.Sprintf("argument --jobs: invalid int value: %s", pyRepr(*jobsFlag)))
	}
	budget, err := strconv.Atoi(strings.TrimSpace(*budgetFlag))
	if err != nil {
		return p.fail(fmt.Sprintf("argument --budget-seconds: invalid int value: %s", pyRepr(*budgetFlag)))
	}
	root := resolvePath(*repo)
	if *inputsFlag == "" {
		*inputsFlag = filepath.Join(filepath.Dir(root), "dist-inputs.json")
	}
	if *distFlag == "" {
		*distFlag = filepath.Join(filepath.Dir(root), "dist")
	}
	// 300 s is the release budget to aim for (recorded in the manifest); a longer explicit
	// cap is allowed for a cold-cache run and is visible in elapsed_seconds.
	if jobs < 1 || jobs > 4 || budget < 1 || budget > 1800 {
		return p.fail("jobs must be 1..4; the release budget must be 1..1800 seconds (300 is the target)")
	}
	inputs, sources, err := LoadInputs(resolvePath(*inputsFlag))
	if err != nil {
		return fail("dist", err)
	}
	if *plan {
		platforms, err := loadJSONObject(filepath.Join(root, "release/platforms.json"))
		if err != nil {
			return fail("dist", err)
		}
		fmt.Println(Indent2(Object{{"tag", inputTag(inputs)}, {"sources", inputSources(inputs)}, {"jobs", jobs},
			{"budget_seconds", budget}, {"platforms", platforms}, {"publication", "external; no GitHub API calls"}}))
		return 0
	}
	destination := *distFlag
	if exists(destination) && !*packageOnly {
		return fail("dist", errors.New("fresh dist destination required"))
	}
	dist, err := NewDist(root, inputs, sources, resolvePath(destination), jobs, budget)
	if err != nil {
		return fail("dist", err)
	}
	if err := dist.drive(*buildOnly, *packageOnly); err != nil {
		failure := Object{{"complete", false}, {"error", err.Error()}, {"timings", dist.timingsCopy()}}
		_ = os.WriteFile(filepath.Join(dist.destination, "failure.json"), []byte(Indent2(failure)), 0o666)
		return fail("dist", err)
	}
	return 0
}

func (d *Dist) drive(buildOnly, packageOnly bool) error {
	if packageOnly {
		if err := d.Resume(); err != nil {
			return err
		}
	} else {
		if err := d.Build(); err != nil {
			return err
		}
		if err := d.Checkpoint(); err != nil {
			return err
		}
	}
	if buildOnly {
		return nil
	}
	signature := filepath.Join(d.destination, "metadata/signature-status/darwin-arm64.json")
	if !exists(signature) && !packageOnly {
		if err := os.MkdirAll(filepath.Dir(signature), 0o777); err != nil {
			return err
		}
		if err := d.Run("darwin-signing-finish", []string{bashyExe(), "scripts/sign-darwin-release.sh",
			filepath.Join(d.destination, "products/darwin/arm64"), signature}, d.sources["bashy"], nil); err != nil {
			return err
		}
	}
	return d.Seal()
}
