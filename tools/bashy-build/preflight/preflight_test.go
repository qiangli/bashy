package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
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
		{"build.sh", "host", []string{"$oci", "build", "--pull=never", "--network=none"}},
		{"build.sh", "image", []string{"tar", "-C", "$go_cache", "-xzf"}},
		{"run.sh", "host", []string{"$oci", "run", "--network=none"}},
		{"Containerfile", "image", []string{"tar", "-C", "/opt", "-xJf"}},
		{"dist.py", "image", []string{"bashy", "git", "show", "-s", "--format=%cI"}},
		{"dist_package.py", "image", []string{"nfpm", "package", "--config"}},
		{"dag.md#build-bashy-scratch", "image", []string{"sed", "-n", "-E"}},
	} {
		if !slices.ContainsFunc(got.calls, func(c invocation) bool {
			return strings.Contains(c.where, want.file+":") && c.venue == want.venue && len(c.argv) >= len(want.args) && slices.Equal(c.argv[:len(want.args)], want.args)
		}) {
			t.Errorf("inventory did not include %s %s %q", want.venue, want.file, want.args)
		}
	}
}

func TestCapabilityGapsAreReportedTogether(t *testing.T) {
	var inv inventory
	inv.shell("build.sh", "image", `install -d -o 10001 -g 10001 target
tar -C target -xJf archive.tar.xz
bashy git checkout -B branch HEAD
printf '%s' "fake-command --fake-flag"
cut -f1 file | cut -c1-12
`, 1)
	inv.python("dist.py", []byte(`import subprocess
GIT = ["bashy", "git"]
subprocess.run([*GIT, "submodule", "update", "--init"], check=True)
`))
	if len(inv.errors) != 0 {
		t.Fatal(inv.errors)
	}
	help := map[string]string{
		"install":       "  -d, --directory\n  -o, --owner string (not supported)\n  -g, --group string (not supported)",
		"tar":           "  -C, --directory string\n  -x, --extract\n  -f, --file string",
		"git checkout":  "Usage:\n  git checkout <branch> [flags]\n  -b, --branch",
		"git submodule": "Usage:\n  git [command]\n",
		"cut":           "  -f, --fields string\n  -c, --characters string",
	}
	raw := `{"commands":[{"name":"install","dispatch_class":"coreutils"},{"name":"tar","dispatch_class":"coreutils"},{"name":"git","dispatch_class":"verb"},{"name":"printf","dispatch_class":"builtin"},{"name":"cut","dispatch_class":"coreutils"}]}`
	var out bytes.Buffer
	r := report{out: &out}
	evaluateCapabilities(&r, raw, capabilityRequests(inv.calls, "image"), func(c *capability) (string, error) {
		return help[c.route], nil
	})
	for _, want := range []string{"install does not support -o", "install does not support -g", "tar does not support -J", "git checkout does not support -B", "git submodule is not a supported command"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in output:\n%s", want, out.String())
		}
	}
	if r.failures != 5 {
		t.Fatalf("got %d failures, want 5:\n%s", r.failures, out.String())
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
python_version=3.12.8
python_release=20250106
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
	writeFixture(t, filepath.Join(c.source, "wrong-python.tar.gz"), "wrong python", 0644)
	originalEnv := c.env
	c.env = func(key string) string {
		if key == "BASHY_PYTHON_TARBALL" {
			return filepath.Join(c.source, "wrong-python.tar.gz")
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
	for _, want := range []string{"BASHY_IMAGE_GO_TARBALL", "wrong-python.tar.gz: sha256", "BASHY_ZIG_TARBALL", "disk ", "source bashy: HEAD", "dirty checkout", "differs from lock", "preloaded cache volume"} {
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
	c.checkImage(&r, func(argv []string) (string, error) {
		if !slices.Equal(argv[1:7], []string{"oci", "run", "--rm", "--init", "--pull=never", "--network=none"}) {
			t.Fatalf("unexpected engine argv: %q", argv[:7])
		}
		if !slices.Contains(argv, "preloaded-cache:/var/cache/bashy-build:ro") ||
			!slices.Contains(argv, c.source+":/work:ro") {
			t.Fatalf("expected read-only source and cache mounts: %q", argv[:len(argv)-1])
		}
		program := argv[len(argv)-1]
		for _, want := range []string{"/work/tools/releaseeligibility", "/work/optional/adapter", `"$go" mod verify`, `"$go" list -mod=readonly -deps`} {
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
				stdout = `{"commands":[{"name":"printf","dispatch_class":"builtin"}]}`
			case strings.Contains(body, "tar -cJf"):
				stdout, status = "unknown flag -J", 2
			case strings.Contains(body, "cc -x c"):
				stdout, status = "compiler can't link", 1
			case strings.Contains(body, `"$go" mod verify`) && strings.Contains(body, "releaseeligibility"):
				stdout, status = "checksum mismatch", 1
			case strings.Contains(body, `"$go" list`) && strings.Contains(body, "adapter"):
				stdout, status = "module lookup disabled by GOPROXY=off", 1
			case strings.Contains(body, "go version"):
				stdout = "go version go1.27.5 linux/amd64"
			case strings.Contains(body, "python_version()"):
				stdout = "3.12.8"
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
	}, lock, nil, sources, true, "")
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
