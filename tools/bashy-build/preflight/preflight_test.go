package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	_ "github.com/qiangli/coreutils/cmds/cut"
	_ "github.com/qiangli/coreutils/cmds/install"
	_ "github.com/qiangli/coreutils/cmds/mktemp"
	"github.com/qiangli/coreutils/tool"
	_ "github.com/qiangli/yoke/cmds/tar"
	"golang.org/x/mod/sumdb/dirhash"
)

func TestInventoryReadsBuildSources(t *testing.T) {
	got := readInventory("../../..", "../../..")
	if len(got.errors) != 0 {
		t.Fatal(got.errors)
	}
	for _, want := range []struct {
		file  string
		venue string
		args  []string
	}{
		{"dag.md#roll-images", "host", []string{"$oci", "build", "--pull=never", "--network=none", "-t", "$base_image"}},
		{"dag.md#roll-images", "host", []string{"$oci", "tag", "$image", "$unique"}},
		{"dag.md#roll-smoke", "host", []string{"$oci", "run", "--rm", "--network=none"}},
		{"dag.md#roll-payload", "host", []string{"$BASHY", "dag", "--quiet", "--no-journal", "-f", "$here/../../dag.md", "image-run"}},
		{"dag.md#roll-payload", "image", []string{"tar", "-C", "$go_cache", "-xzf"}},
		{"dag.md#roll-payload", "image", []string{"bashy", "dag", "build-bashy-scratch"}},
		{"dag.md#roll-toolchains", "host", []string{"$BASHY", "fetch", "--fail", "--timeout", "15m", "--output"}},
		{"dag.md#roll-preflight", "host", []string{"$preflight", "-mode", "roll"}},
		{"dag.md#image-run", "host", []string{"$oci", "run", "--rm", "--init", "--pull=never"}},
		{"dag.md#image-run", "host", []string{"$oci", "run", "--network=none", "-e", "BASHY_OFFLINE=1", "-e", "GOTOOLCHAIN=local", "-e", "GOPROXY=off"}},
		{"dag.md#image-run", "host", []string{"$oci", "run", "$run_args", "--entrypoint", "/bin/sh", "$ref"}},
		{"dag.md#image-run", "image", []string{"mkdir", "-p", "$GOMODCACHE", "$GOCACHE", "$GOTMPDIR"}},
		{"dag.md#image-run", "image", []string{"$RUN_CMD"}},
		{"dag.md#dist", "host", []string{"$BASHY", "dag", "--quiet", "--no-journal", "-f", "$here/../../dag.md", "image-run"}},
		{"dag.md#dist", "image", []string{"/bashy", "dag", "dist-image"}},
		{"Containerfile", "image", []string{"tar", "-C", "/opt", "-xJf"}},
		{"tools/release/dist.go", "image", []string{"bashy", "git", "show", "-s", "--format=%cI"}},
		{"tools/release/dist.go", "image", []string{"bashy", "git", "-C", "$value", "show", "-s", "--format=%cI", "HEAD"}},
		{"tools/release/dist.go", "image", []string{"bashy", "scripts/build-bashy-artifact.sh"}},
		{"tools/release/dist.go", "image", []string{"go", "version", "-m"}},
		{"tools/release/dist.go", "image", []string{"bashy", "git", "log", "-1", "--format=%cI"}},
		{"tools/release/dist.go", "image", []string{"bashy", "date", "-d"}},
		{"dag.md#dist-image", "image", []string{"$BASHY", "scripts/go-tool.sh", "release", "dist", "--repo"}},
		{"dag.md#dist-plan", "image", []string{"$BASHY", "scripts/go-tool.sh", "release", "dist", "--plan"}},
		{"tools/release/distpkg.go", "image", []string{"nfpm", "package", "--config"}},
		{"tools/release/distpkg.go", "image", []string{"go", "version", "-m"}},
		{"dag.md#build-bashy-scratch", "image", []string{"sed", "-n", "-E"}},
	} {
		if !slices.ContainsFunc(got.calls, func(c invocation) bool {
			return strings.Contains(c.where, want.file+":") && c.venue == want.venue && len(c.argv) >= len(want.args) && slices.Equal(c.argv[:len(want.args)], want.args)
		}) {
			t.Errorf("inventory did not include %s %s %q", want.venue, want.file, want.args)
		}
	}
}

func TestReleaseArgumentsUseActualParsersInTheirVenue(t *testing.T) {
	inv := readInventory("../../..", "../../..")
	if len(inv.errors) != 0 {
		t.Fatal(inv.errors)
	}
	image := argumentProbes(activeCalls(inv.calls, "dist"), "image")
	for _, want := range []string{
		"'tar' '-C' 'unpack' '-xzf' 'fixture.tar'",
		"'tar' '-C' 'unpack' '-xJf' 'fixture.tar'",
		"'tar' '-tzf' 'fixture.tar'",
		"install '-d' fixture-dir",
		"'mktemp' '-d' fixture.XXXXXX",
		"'cc' '-x' 'c' '-std=c11' '-O2' '-Wall' '-Wextra' '-Werror' '-o' 'launcher'",
	} {
		if !slices.ContainsFunc(image, func(p probe) bool { return strings.Contains(p.body, want) }) {
			t.Errorf("no fixture uses %s", want)
		}
	}
	host := argumentProbes(activeCalls(inv.calls, "dist"), "host")
	for _, p := range host {
		if strings.Contains(p.body, "'tar'") || strings.Contains(p.body, "'cc'") {
			t.Errorf("image command scheduled on host: %s", p.body)
		}
	}
	var updates inventory
	updates.shell("Containerfile", "image", `install -o 10001 -g 10001 target
bashy git checkout -B branch HEAD
bashy git submodule update --init
`, 1)
	gaps := argumentProbes(updates.calls, "image")
	for _, want := range []string{"install '-o'", "install '-g'", "git checkout '-B'", "git 'submodule' 'update' '--init'"} {
		if !slices.ContainsFunc(gaps, func(p probe) bool { return strings.Contains(p.body, want) }) {
			t.Errorf("no fixture executes %s", want)
		}
	}
}

func TestLauncherFixtureProvidesWritableZigCache(t *testing.T) {
	cc := filepath.Join(t.TempDir(), "cc")
	writeFixture(t, cc, `#!/bin/sh
set -eu
test "$ZIG_GLOBAL_CACHE_DIR" != /var/cache/bashy-build/zig
mkdir "$ZIG_GLOBAL_CACHE_DIR" "$ZIG_LOCAL_CACHE_DIR"
touch "$ZIG_GLOBAL_CACHE_DIR/written" "$ZIG_LOCAL_CACHE_DIR/written"
test "$*" = '-x c -std=c11 -O2 -Wall -Wextra -Werror -o launcher main.c'
printf '#!/bin/sh\nexit 0\n' > launcher
chmod +x launcher
`, 0755)
	calls := []invocation{{"tools/release/dist.go:917", "image",
		[]string{"cc", "-x", "c", "-std=c11", "-O2", "-Wall", "-Wextra", "-Werror", "-o", "release", "siglaunch.c.in"}}}
	p := argumentProbes(calls, "image")[0]
	// The preflight runs probe bodies as `/bashy -ec BODY` in the image
	// (image.go). Run the body the same way when the test has a bashy.
	cmd := exec.Command("/bin/sh", "-ec", p.body)
	if b := os.Getenv("BASHY"); b != "" {
		cmd = exec.Command(b, "-ec", p.body)
	}
	// Keep the inherited PATH behind the fixture: in the build image /bin/sh
	// is bashy in strict POSIX mode, where a regular builtin (test, printf)
	// runs only when PATH has an entry of that name, and those entries live
	// in the image's applet directory, not in /bin or /usr/bin.
	cmd.Env = append(os.Environ(), "PATH="+filepath.Dir(cc)+string(os.PathListSeparator)+os.Getenv("PATH"), "ZIG_GLOBAL_CACHE_DIR=/var/cache/bashy-build/zig")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("compiler fixture failed: %v\n%s", err, output)
	}
}

func writeFixture(t *testing.T, name, body string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
}

func fakeConfig(t *testing.T) config {
	t.Helper()
	dir := t.TempDir()
	source := filepath.Join(dir, "source")
	bashy := filepath.Join(dir, "path", "bashy")
	writeFixture(t, bashy, "#!/bin/sh\nexit 1\n", 0755)
	lockPath := filepath.Join(dir, "image.lock")
	writeFixture(t, lockPath, `image=localhost/bashy-build:pinned
image_digest=sha256:`+strings.Repeat("a", 64)+`
bashy_sha256=`+strings.Repeat("b", 64)+`
source_bashy_commit=`+strings.Repeat("c", 40)+`
go_version=1.27.5
zig_version=0.16.0
`, 0644)
	writeFixture(t, filepath.Join(source, "go.mod"), "module example.org/bashy\n", 0644)
	writeFixture(t, filepath.Join(source, "tools", "releaseeligibility", "go.mod"), "module example.org/releaseeligibility\n", 0644)
	writeFixture(t, filepath.Join(source, "optional", "adapter", "go.mod"), "module example.org/adapter\n", 0644)
	return config{
		root: "../../..", source: source, lockPath: lockPath, mode: "gate", volume: "preloaded-cache",
		bashy: bashy, offline: true, arch: "amd64", minKiB: 100,
		env: func(key string) string {
			if key == "PATH" {
				return filepath.Dir(bashy)
			}
			return ""
		},
	}
}

func TestFailedPrerequisitesDoNotLaunchImage(t *testing.T) {
	c := fakeConfig(t)
	c.mode = "roll"
	writeFixture(t, filepath.Join(c.source, "commits.txt"), "bashy_commit="+strings.Repeat("c", 40)+"\n", 0644)
	writeFixture(t, filepath.Join(c.source, "bashy", "go.mod"), "module example.org/bashy\n", 0644)
	writeFixture(t, filepath.Join(c.source, "wrong-zig.tar.xz"), "wrong zig", 0644)
	originalEnv := c.env
	c.env = func(key string) string {
		if key == "BASHY_ZIG_TARBALL" {
			return filepath.Join(c.source, "wrong-zig.tar.xz")
		}
		return originalEnv(key)
	}
	var out bytes.Buffer
	r := report{out: &out}
	c.verify(&r, func(argv []string) (string, error) {
		switch argv[1] {
		case "df":
			return "Filesystem 1024-blocks Used Available Capacity Mounted on\nfixture 100 99 1 99% /test", nil
		case "commands":
			return `{"commands":[{"name":"printf","dispatch_class":"builtin"}]}`, nil
		case "git":
			if argv[4] == "status" {
				return " M go.mod", nil
			}
			return strings.Repeat("d", 40), nil
		case "oci":
			switch argv[2] {
			case "--version":
				return "podman version 6.1.2", nil
			case "image":
				return "sha256:" + strings.Repeat("e", 64), nil
			case "volume":
				return "", errors.New("volume missing")
			case "run":
				t.Fatal("preflight launched a mismatched image")
			}
		}
		t.Fatalf("unexpected command %q", argv)
		return "", nil
	}, nil)
	for _, want := range []string{"BASHY_IMAGE_GO_TARBALL", "wrong-zig.tar.xz: sha256", "disk ", "source bashy: HEAD", "dirty checkout", "differs from lock", "preloaded cache volume"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in output:\n%s", want, out.String())
		}
	}
}

func TestImageSmokeReportsFailureInEachStep(t *testing.T) {
	c := fakeConfig(t)
	lock, err := keyValues(c.lockPath)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	r := report{out: &out}
	sources := c.sources(&r, lock)
	var inv inventory
	inv.shell("Containerfile", "image", `tar -C /opt -xJf zig.tar.xz
/opt/zig/zig version
cc -x c -Wall -Wextra -o launcher main.c
`, 1)
	c.checkImage(&r, func(argv []string) (string, error) {
		if !slices.Equal(argv[1:7], []string{"oci", "run", "--rm", "--init", "--pull=never", "--network=none"}) {
			t.Fatalf("unexpected engine argv: %q", argv[:7])
		}
		if !slices.Contains(argv, "preloaded-cache:/var/cache/bashy-build:ro") ||
			!slices.Contains(argv, c.source+":/work:ro") {
			t.Fatalf("expected read-only source and cache mounts: %q", argv[:len(argv)-1])
		}
		program := argv[len(argv)-1]
		for _, want := range []string{"/work/tools/releaseeligibility", "/work/optional/adapter", `"$go" mod verify`, `"$go" list -mod=readonly -deps`, "/opt/zig/zig version"} {
			if !strings.Contains(program, want) {
				t.Errorf("smoke did not visit %s", want)
			}
		}
		begins := regexp.MustCompile(`(BASHY_PREFLIGHT_[a-f0-9]+) begin ([0-9]+)`).FindAllStringSubmatchIndex(program, -1)
		var response strings.Builder
		for index, match := range begins {
			marker := program[match[2]:match[3]]
			n := program[match[4]:match[5]]
			end := len(program)
			if index+1 < len(begins) {
				end = begins[index+1][0]
			}
			body := program[match[1]:end]
			stdout, status := "", 0
			switch {
			case index == 0:
				stdout = `{"commands":[{"name":"tar","dispatch_class":"coreutils"}]}`
			case strings.Contains(body, "tar -cJf"):
				stdout, status = "unknown flag -J", 2
			case strings.Contains(body, "ZIG_GLOBAL_CACHE_DIR"):
				stdout, status = "compiler can't link", 1
			case strings.Contains(body, `"$go" mod verify`) && strings.Contains(body, "releaseeligibility"):
				stdout, status = "checksum mismatch", 1
			case strings.Contains(body, `"$go" list`) && strings.Contains(body, "adapter"):
				stdout, status = "module lookup disabled by GOPROXY=off", 1
			case strings.Contains(body, "go version"):
				stdout = "go version go1.27.5 linux/amd64"
			case strings.Contains(body, "zig version"):
				stdout = "0.16.0"
			case strings.Contains(body, "rev-parse"):
				stdout = lock["source_bashy_commit"]
			case strings.Contains(body, "df -Pk"):
				stdout = "Filesystem 1024-blocks Used Available Capacity Mounted on\nfixture 2000 1000 1000 50% /cache"
			}
			fmt.Fprintf(&response, "%s begin %s\n%s\n%s end %s %d\n", marker, n, stdout, marker, n, status)
		}
		return response.String(), nil
	}, lock, inv.calls, sources, true, "")
	for _, want := range []string{"unknown flag -J", "compiler can't link", "checksum mismatch", "module lookup disabled by GOPROXY=off"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in output:\n%s", want, out.String())
		}
	}
	if r.failures != 4 {
		t.Fatalf("want 4 independent smoke failures, got %d:\n%s", r.failures, out.String())
	}
}

func TestSmokeScriptKeepsGoingAndRecordsMissingResults(t *testing.T) {
	script, marker := probeScript([]probe{
		{body: "exit 7"},
		{body: "printf ok"},
	})
	if !strings.HasPrefix(script, "set +e") || strings.Count(script, "/bashy -ec ") != 2 {
		t.Fatalf("expected independent commands with outer errexit off:\n%s", script)
	}
	local := strings.ReplaceAll(script, "/bashy -ec", "/bin/sh -ec")
	output, err := exec.Command("/bin/sh", "-c", local).CombinedOutput()
	if err != nil {
		t.Fatalf("smoke driver stopped at the first failure: %v\n%s", err, output)
	}
	results := parseResults(string(output)+marker+" begin 2\ntruncated", marker)
	if len(results) != 2 || results[0] != (probeResult{"", 7}) || results[1] != (probeResult{"ok", 0}) {
		t.Fatalf("unexpected records: %+v", results)
	}
}

func TestDistUsesReleaseModules(t *testing.T) {
	c := fakeConfig(t)
	c.mode = "dist"
	pin := strings.Repeat("c", 40)
	inputs := fmt.Sprintf(`{"tag":"v1.0.0-rc.52-dev","sources":{
		"bashy":{"path":"bashy","commit":%q},"bash":{"path":"bash","commit":%q},
		"outpost":{"path":"outpost","commit":%q},"yoke":{"path":"yoke","commit":%q}}}`, pin, pin, pin, pin)
	writeFixture(t, filepath.Join(c.source, "dist-inputs.json"), inputs, 0644)
	for _, dir := range []string{"bashy", "bashy/tools/releaseeligibility", "bashy/tools/release", "bashy/tools/verifyhost",
		"bashy/optional", "bashy/yoke", "bash", "bash/cmd", "outpost", "yoke/external/otel"} {
		writeFixture(t, filepath.Join(c.source, dir, "go.mod"), "module example.com/module\n", 0644)
	}
	writeFixture(t, filepath.Join(c.source, "bashy", "release", "platforms.json"),
		`{"platforms":["linux/amd64","linux/arm64","darwin/arm64","windows/amd64","windows/arm64"],"otel_platforms":["linux/amd64"]}`, 0644)
	writeFixture(t, filepath.Join(c.source, "bashy", "tools", "release", "dist.go"), "package main\n\nconst NfpmVersion = \"v2.47.0\"\n", 0644)
	var out bytes.Buffer
	r := report{out: &out}
	sources := c.sources(&r, nil)
	modules := c.modules(&r, sources)
	want := []string{"/work/bash", "/work/bash/cmd", "/work/bashy", "/work/bashy/tools/release", "/work/bashy/tools/releaseeligibility", "/work/bashy/yoke", "/work/outpost", "/work/yoke/external/otel"}
	if r.failures != 0 || !slices.Equal(modules, want) {
		t.Fatalf("dist module inventory %q, want %q\n%s", modules, want, out.String())
	}
	dist := c.distProbes(&r, sources)
	if r.failures != 0 {
		t.Fatal(out.String())
	}
	shells := 0
	for _, p := range dist {
		if strings.HasPrefix(p.label, "dist dependencies bash ") {
			shells++
			if !strings.HasPrefix(p.body, "cd '/work/bash/cmd'\n") ||
				!strings.Contains(p.body, "'./bash' './sh'") {
				t.Errorf("Bash release packages use the wrong module: %s", p.body)
			}
		}
	}
	if shells != 5 {
		t.Fatalf("want 5 Bash platform checks, got %d", shells)
	}
}

func TestDiskFloorOnWarmReleaseRunner(t *testing.T) {
	for _, free := range []int{7524268, 7519496, 7519484} {
		var out bytes.Buffer
		r := report{out: &out}
		df := fmt.Sprintf("Filesystem 1024-blocks Used Available Capacity Mounted on\nfixture 30000000 23000000 %d 77%% /cache", free)
		r.disk("rc.52 workspace", df, diskFloor("dist"))
		if r.failures != 0 {
			t.Fatalf("warm dist workspace should qualify: %s", out.String())
		}
		r.disk("cold dist workspace", df, 15*1024*1024)
		if r.failures != 1 || !strings.Contains(out.String(), "FAIL disk cold dist workspace") {
			t.Fatalf("runner override must enforce its floor: %s", out.String())
		}
	}
}

func TestDistCacheVerificationExemptsOnlyStagedRunnerFiles(t *testing.T) {
	goBinary, err := exec.LookPath("go")
	if err != nil {
		t.Skip("Go is needed to test the image checksum verifier")
	}
	verifier := filepath.Join(t.TempDir(), "distverify")
	build := exec.Command(goBinary, "build", "-mod=readonly", "-o", verifier, "./distverify")
	build.Env = append(os.Environ(), "GOWORK=off")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build dist verifier: %v\n%s", err, output)
	}
	cache := t.TempDir()
	const module = "github.com/qiangli/yoke"
	const version = "v0.0.0-20261212140831-d52c6a6b1e4e"
	dir := filepath.Join(cache, module+"@"+version)
	source := filepath.Join(dir, "go.mod")
	writeFixture(t, source, "module github.com/qiangli/yoke\n", 0644)
	writeFixture(t, filepath.Join(dir, "external/ollama/runner_embed/ycode-runner.gz"), "generated runner", 0644)
	writeFixture(t, filepath.Join(dir, "external/ollama/runner_embed/ycode-runner.sigstore.json"), "generated bundle", 0644)
	h, err := dirhash.Hash1([]string{module + "@" + version + "/go.mod"}, func(string) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("module github.com/qiangli/yoke\n")), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(cache, "cache/download", module, "@v", version+".ziphash"), h, 0644)
	fakeGo := filepath.Join(cache, "go")
	writeFixture(t, fakeGo, `#!/bin/sh
if [ "$1" = mod ]; then
  printf '%s %s: dir has been modified (%s)\n' "$TEST_MODULE" "$TEST_VERSION" "$TEST_MOD_DIR"
  if [ -n "${TEST_EXTRA_ERROR:-}" ]; then printf '%s\n' "$TEST_EXTRA_ERROR"; fi
  exit 1
fi
test "$1" = -C && test "$2" = /work/bashy
printf '%s\n%s\n' "$TEST_VERSION" "$TEST_MOD_DIR"
`, 0755)
	for _, tc := range []struct {
		name, extra, want string
		altered, success  bool
	}{
		{name: "rc52 generated runner only", want: "all modules verified", success: true},
		{name: "another module corrupted", extra: "example.com/other v1.0.0: dir has been modified (/cache/other)", want: "example.com/other"},
		{name: "yoke zip corrupted", extra: "github.com/qiangli/yoke: zip has been modified", want: "zip has been modified"},
		{name: "yoke source corrupted", altered: true, want: "dir has been modified"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.altered {
				writeFixture(t, source, "module tampered\n", 0644)
			}
			cmd := exec.Command(verifier, fakeGo, "/work/bashy", dir)
			cmd.Env = append(os.Environ(), "GOMODCACHE="+cache, "TEST_MODULE="+module,
				"GOWORK=off", "TEST_VERSION="+version, "TEST_MOD_DIR="+dir, "TEST_EXTRA_ERROR="+tc.extra)
			output, err := cmd.CombinedOutput()
			if (err == nil) != tc.success || !strings.Contains(string(output), tc.want) {
				t.Fatalf("verification status %v, output %s", err, output)
			}
		})
	}
}

func TestPinnedAppletsAcceptReleaseFlags(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, filepath.Join(dir, "member"), "fixture\n", 0644)
	run := func(name string, args ...string) string {
		t.Helper()
		var out, stderr bytes.Buffer
		ctx := &tool.RunContext{Ctx: context.Background(), Dir: dir, Env: os.Environ(),
			Stdio: tool.Stdio{In: strings.NewReader(""), Out: &out, Err: &stderr}}
		if status := tool.Lookup(name).Run(ctx, args); status != 0 {
			t.Fatalf("%s %q exited %d: %s", name, args, status, &stderr)
		}
		return strings.TrimSpace(out.String())
	}
	tmp := run("mktemp", "-d", "fixture.XXXXXX")
	if info, err := os.Stat(filepath.Join(dir, tmp)); err != nil || !info.IsDir() {
		t.Fatalf("mktemp -d did not create a directory: %q (%v)", tmp, err)
	}
	for _, archive := range []struct{ extension, create, extract string }{
		{"gz", "-czf", "-xzf"}, {"xz", "-cJf", "-xJf"},
	} {
		run("install", "-d", archive.extension)
		name := "fixture.tar." + archive.extension
		run("tar", archive.create, name, "member")
		run("tar", "-C", archive.extension, archive.extract, name)
		content, err := os.ReadFile(filepath.Join(dir, archive.extension, "member"))
		if err != nil || string(content) != "fixture\n" {
			t.Fatalf("tar %s did not extract the member: %q (%v)", archive.extract, content, err)
		}
	}
	if got := run("tar", "-tzf", "fixture.tar.gz"); got != "member" {
		t.Fatalf("tar -tzf listing = %q", got)
	}
}

func TestCoreutilsParserValidatesArgumentsBeforeHelp(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want int
	}{
		{[]string{"--help", "-d", " ", "-f1", "input"}, 0},
		{[]string{"--help", "-d", " ", "-f1", "--unknown-preflight-option"}, 2},
	} {
		ctx := &tool.RunContext{Ctx: context.Background(), Dir: t.TempDir(),
			Stdio: tool.Stdio{In: strings.NewReader(""), Out: io.Discard, Err: io.Discard}}
		if got := tool.Lookup("cut").Run(ctx, tc.args); got != tc.want {
			t.Errorf("cut %q exited %d, want %d", tc.args, got, tc.want)
		}
	}
}

// The dist driver is Go: its command vectors are read from the source, so a
// command the image cannot run is found before the build starts.
func TestGoSourceInventoryResolvesCommandVectors(t *testing.T) {
	var inv inventory
	inv.goSource("tools/release/dist.go", []byte(`package main

const gitShim = `+"`"+`#!{exe}
exec {exe} git "$@"
`+"`"+`

func output(argv []string, cwd string) (string, error) { return checkOutput(command(argv, cwd, nil)) }

func (d *Dist) Target() {
	git := gitCommand()
	output(append(append([]string{}, git...), "show", "-s", ref), "")
	command := []string{nfpm, "package", "--config", config}
	opt.Run("package", command)
	d.Run("build", []string{bashyExe(), "scripts/build.sh", "./" + shell}, "", nil)
	exec.Command("go", "version", "-m", path)
	extra := []string{"-xzf", archive}
	exec.Command(extra[0], extra[1:]...)
	d.Run("tar", append([]string{"tar"}, extra...), "", nil)
	cmd.Run()
	forward := func(name string, argv []string) error { return d.Run(name, argv, "", nil) }
}
`))
	if len(inv.errors) != 0 {
		t.Fatal(inv.errors)
	}
	var got []string
	for _, call := range inv.calls {
		if call.venue != "image" || !strings.HasPrefix(call.where, "tools/release/dist.go:") {
			t.Errorf("call %v is not an image call of the driver", call)
		}
		got = append(got, strings.Join(call.argv, " "))
	}
	want := []string{
		"exec", // the shim's text is shell source
		"bashy git $@",
		"bashy git show -s $value",
		"nfpm package --config $value",
		"bashy scripts/build.sh $value",
		"go version -m $value",
		"-xzf $value",
		"tar -xzf $value",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("inventory:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestGoSourceInventoryRefusesWhatItCannotRead(t *testing.T) {
	for name, source := range map[string]string{
		"unresolved argv": "package main\nfunc f() { d.Run(\"stage\", build(), \"\", nil) }\n",
		"syntax error":    "package main\nfunc f( {\n",
	} {
		var inv inventory
		inv.goSource("tools/release/dist.go", []byte(source))
		if len(inv.errors) == 0 {
			t.Errorf("%s: accepted without an error (calls %v)", name, inv.calls)
		}
	}
}

func TestNfpmPinIsReadFromTheGoDriver(t *testing.T) {
	driver, err := os.ReadFile("../../release/dist.go")
	if err != nil {
		t.Fatal(err)
	}
	if pin := nfpmPin.FindSubmatch(driver); len(pin) != 2 {
		t.Fatal("tools/release/dist.go carries no NfpmVersion pin the preflight can read")
	}
	if nfpmPin.Match([]byte("// NfpmVersion = \"v2.47.0\"\n")) {
		t.Fatal("a comment is not a pin")
	}
}

// The release drivers are dag.md targets; every command their Bash# bodies
// start, on the host and in the image, is one bashy ships for Linux (or a
// toolchain the probes exercise). A body that reaches for something else
// would pass here on a developer host and fail on the scrubbed runner.
func TestDagReleaseTargetsUseOnlyShippedCommands(t *testing.T) {
	bashy, err := exec.LookPath("bashy")
	if err != nil {
		t.Skip("bashy is not on PATH: no commands atlas to check against")
	}
	raw, err := exec.Command(bashy, atlasArgs("linux")...).Output()
	if err != nil {
		t.Fatalf("bashy commands atlas: %v", err)
	}
	inv := readInventory("../../..", "../../..")
	if len(inv.errors) != 0 {
		t.Fatal(inv.errors)
	}
	for _, mode := range []string{"roll", "dist", "gate"} {
		calls := activeCalls(inv.calls, mode)
		for _, venue := range []string{"host", "image"} {
			var out bytes.Buffer
			r := report{out: &out}
			checkCapabilities(&r, string(raw), calls, venue)
			if r.failures != 0 {
				t.Errorf("%s %s:\n%s", mode, venue, out.String())
			}
		}
		// Each lane sees the image runner; only its own lane's targets beyond that.
		for target, want := range map[string]bool{"image-run": true, "roll-images": mode == "roll", "dist": mode == "dist", "dist-image": mode == "dist"} {
			got := slices.ContainsFunc(calls, func(c invocation) bool { return strings.HasPrefix(c.where, "dag.md#"+target+":") })
			if got != want {
				t.Errorf("mode %s: target %s active = %v, want %v", mode, target, got, want)
			}
		}
	}
}

// A release target that disappears from dag.md, or stops being a shell body
// the inventory can read, is reported instead of silently going unchecked.
func TestInventoryReportsMissingReleaseTarget(t *testing.T) {
	var inv inventory
	inv.dag("dag.md", "### image-run\n\n```bsh\nrun_args=(--rm --init)\nbuild_flags=(--pull=never)\n\"${oci[@]}\" build \"${build_flags[@]}\" -t x\n```\n\n### dist\n\n```python\nprint()\n```\n", "host", []string{"image-run", "dist", "roll"})
	var messages []string
	for _, err := range inv.errors {
		messages = append(messages, err.Error())
	}
	if want := []string{"dag.md: no host target dist to inventory", "dag.md: no host target roll to inventory"}; !slices.Equal(messages, want) {
		t.Fatalf("errors = %q, want %q", messages, want)
	}
	for _, want := range [][]string{{"$oci", "run", "--rm", "--init"}, {"$oci", "build", "--pull=never", "-t", "x"}} {
		if !slices.ContainsFunc(inv.calls, func(c invocation) bool { return c.venue == "host" && slices.Equal(c.argv, want) }) {
			t.Errorf("inventory did not read %q from the Bash# body: %v", want, inv.calls)
		}
	}
}
