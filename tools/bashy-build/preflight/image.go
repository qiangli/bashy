package main

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type probe struct {
	label, body string
	// inspect handles successful stdout, e.g. a version or a hash.
	inspect func(string)
}

func quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}

func shellArgs(args ...string) string {
	words := make([]string, 0, len(args))
	for _, arg := range args {
		words = append(words, quote(arg))
	}
	return strings.Join(words, " ")
}

// Each body runs in a separate shell with errexit enabled. The outer shell
// keeps going, frames stdout/stderr and records even the last probe's status.
func probeScript(probes []probe) (string, string) {
	var script strings.Builder
	var source strings.Builder
	for _, p := range probes {
		source.WriteString(p.body)
		source.WriteByte(0)
	}
	sum := sha256.Sum256([]byte(source.String()))
	marker := "BASHY_PREFLIGHT_" + hex.EncodeToString(sum[:8])
	script.WriteString("set +e\n")
	for index, p := range probes {
		fmt.Fprintf(&script, "printf '\\n%s begin %d\\n'\n", marker, index)
		fmt.Fprintf(&script, "/bashy -ec %s 2>&1\n", quote(p.body))
		fmt.Fprintf(&script, "printf '\\n%s end %d %%s\\n' \"$?\"\n", marker, index)
	}
	return script.String(), marker
}

type probeResult struct {
	out    string
	status int
}

func parseResults(output, marker string) map[int]probeResult {
	results := map[int]probeResult{}
	frame := regexp.MustCompile(`(?m)^\Q` + marker + `\E (begin|end) ([0-9]+)(?: ([0-9]+))?$`)
	start, index := 0, -1
	for _, m := range frame.FindAllStringSubmatchIndex(output, -1) {
		n, _ := strconv.Atoi(output[m[4]:m[5]])
		if output[m[2]:m[3]] == "begin" {
			start, index = m[1], n
			continue
		}
		if n == index && m[6] >= 0 {
			status, _ := strconv.Atoi(output[m[6]:m[7]])
			results[n] = probeResult{strings.TrimSpace(output[start:m[0]]), status}
			index = -1
		}
	}
	return results
}

func (c config) checkImage(r *report, run runner, lock map[string]string, calls []invocation, sources []sourcePin, volumeOK bool, goArchive string) {
	var probes []probe
	add := func(label, body string) {
		probes = append(probes, probe{label: label, body: body})
	}
	atlasIndex := len(probes)
	add("", "/bashy "+shellArgs(atlasArgs("linux")...))
	add("network and Go isolation", `test "$BASHY_OFFLINE" = 1
test "$GOPROXY" = off
test "$GOTOOLCHAIN" = local
# Interfaces other than lo indicate a wired network namespace.
for entry in /sys/class/net/*; do
  [ ! -e "$entry" ] || [ "${entry##*/}" = lo ] || exit 1
done`)
	add("official image shell", `test -n "$BASHY_BUILD_IMAGE"
test "$(readlink -f /bin/sh)" = /bashy
/bin/sh -c 'pwd >/dev/null'`)
	if pin := lock["bashy_sha256"]; sha256Pin.MatchString(pin) {
		add("image bashy payload", "printf '%s  /bashy\\n' "+quote(pin)+" | sha256sum -c -")
	}
	if pin := lock["go_built_from_source"]; pin != "" {
		if !sha256Pin.MatchString(pin) {
			r.fail("invalid Go source digest in image.lock")
		} else {
			add("Go bootstrap fixed point", "cd /usr/local/go && test \"$(cat GO-SOURCE.sha256)\" = "+quote(pin)+" && sha256sum -c GO-FIXED-POINT.sha256")
		}
	}
	add("image temporary disk", "df -Pk /tmp")
	probes[len(probes)-1].inspect = func(out string) { r.disk("image temporary filesystem", out, c.minKiB) }
	if goArchive != "" {
		add("staged Go toolchain", "want="+quote(" go"+lock["go_version"]+" ")+"\n"+`case "$(/usr/local/go/bin/go version)" in
	*"$want"*) exit 0 ;;
esac
mkdir -p /tmp/bashy-preflight-go
tar -C /tmp/bashy-preflight-go -xzf /tmp/bashy-preflight-go.tgz
case "$(/tmp/bashy-preflight-go/go/bin/go version)" in
	*"$want"*) ;;
	*) printf 'staged Go version must match %s\n' "$want" >&2; exit 1 ;;
esac
`)
	}
	for _, item := range []struct{ label, body, version string }{
		{"Go", "/usr/local/go/bin/go version", "go" + lock["go_version"]},
		{"Zig", "/opt/zig/zig version", lock["zig_version"]},
	} {
		item := item
		probes = append(probes, probe{item.label + " toolchain", item.body, func(out string) {
			if item.version == "" || !strings.Contains(" "+out+" ", " "+item.version+" ") {
				// On a roll the previous image is allowed to have an older Go
				// patch. The roll stages the checksum-locked Go tarball.
				if goArchive == "" || item.label != "Go" || !strings.HasPrefix(out, "go version go") {
					r.fail("%s toolchain: %q does not contain pinned version %q", item.label, out, item.version)
				}
			}
		}})
	}
	for _, smoke := range append(fixtureProbes(), argumentProbes(calls, "image")...) {
		probes = append(probes, smoke)
	}
	for _, src := range sources {
		if rel, err := filepath.Rel(c.source, src.path); err == nil && filepath.IsLocal(rel) {
			dir := filepath.ToSlash(filepath.Join("/work", rel))
			probes = append(probes, probe{"source " + src.role + " in image", "/bashy " + shellArgs("git", "-C", dir, "rev-parse", "HEAD"), func(have string) {
				if have != src.commit {
					r.fail("source %s in image: HEAD %q differs from pin %q", src.role, have, src.commit)
				}
			}})
			probes = append(probes, probe{"source " + src.role + " status in image", "/bashy " + shellArgs("git", "-C", dir, "status", "--porcelain"), func(dirty string) {
				if dirty != "" {
					r.fail("source %s in image: dirty checkout: %s", src.role, dirty)
				}
			}})
		}
	}
	if volumeOK {
		probes = append(probes, probe{"cache disk", "df -Pk /var/cache/bashy-build", func(out string) {
			r.disk("cache volume "+c.volume, out, c.minKiB)
		}})
		add("preloaded module cache", `test -n "$GOMODCACHE"
test -d "$GOMODCACHE/cache/download"
test -n "$BASHY_ADAPTER_CACHE"
test -d "$BASHY_ADAPTER_CACHE"`)
		for _, mod := range c.modules(r, sources) {
			prefix := "cd " + quote(mod) + "\n" + moduleEnv
			verify := `"$go" mod verify`
			if c.mode == "dist" {
				if !strings.HasPrefix(mod, c.distSourceDir(sources, "bashy")+"/") && mod != c.distSourceDir(sources, "bash")+"/cmd" {
					// Dist.prepare downloads the four source roots. The nested
					// modules are loaded through their build entry points below.
					add("dist preload "+mod, prefix+`"$go" mod download`)
				}
				verifySource := "/tmp/bashy-dist-verify.go"
				verify = "printf '%s' " + quote(distVerifySource) + " >" + quote(verifySource) + "\n" +
					`cd ` + quote(c.distSourceDir(sources, "bashy")) + "\n" + moduleEnv +
					`"$go" run -mod=readonly ` + quote(verifySource) + ` "$go" ` + quote(c.distSourceDir(sources, "bashy")) + ` ` + quote(mod)
			} else {
				add("module dependencies "+mod, prefix+`"$go" list -mod=readonly -deps ./... >/dev/null`)
			}
			add("module checksums "+mod, prefix+verify)
		}
		if c.mode == "dist" {
			probes = append(probes, c.distProbes(r, sources)...)
		}
	} else {
		r.fail("module and cache disk checks blocked by missing cache volume %s", c.volume)
	}
	program, marker := probeScript(probes)
	argv := []string{c.bashy, "oci", "run", "--rm", "--init", "--pull=never", "--network=none",
		"-e", "BASHY_OFFLINE=1", "-e", "GOTOOLCHAIN=local", "-e", "GOPROXY=off",
		"-v", c.source + ":/work:ro", "-w", "/work", "--entrypoint", "/bin/sh"}
	if volumeOK {
		argv = append(argv, "-v", c.volume+":/var/cache/bashy-build:ro")
	}
	if goArchive != "" {
		argv = append(argv, "-v", goArchive+":/tmp/bashy-preflight-go.tgz:ro")
	}
	argv = append(argv, lock["image"], "-c", `/bashy -c "$1"`, "preflight", program)
	out, err := run(argv)
	if err != nil {
		// Print the engine diagnostic if it failed before any probe ran.
		if !strings.Contains(out, marker) {
			r.fail("target image smoke: %v %s", err, out)
			return
		}
		r.fail("target image smoke: %v", err)
	}
	results := parseResults(out, marker)
	for index, p := range probes {
		if p.label == "" {
			continue
		}
		result, found := results[index]
		switch {
		case !found:
			r.fail("%s: no result from target image", p.label)
		case result.status != 0:
			r.fail("%s: exit %d %s", p.label, result.status, result.out)
		case p.inspect != nil:
			p.inspect(result.out)
		}
	}
	if commands, ok := results[atlasIndex]; ok && commands.status == 0 {
		checkCapabilities(r, commands.out, calls, "image")
	} else {
		r.fail("target image commands atlas unavailable: %s", commands.out)
	}
}

// distverify is compiled inside the target image because the host preflight
// binary may be for a different OS or architecture.
//
//go:embed distverify/main.go
var distVerifySource string

func (c config) distSourceDir(sources []sourcePin, role string) string {
	for _, source := range sources {
		if source.role == role {
			rel, err := filepath.Rel(c.source, source.path)
			if err == nil && filepath.IsLocal(rel) {
				return filepath.ToSlash(filepath.Join("/work", rel))
			}
		}
	}
	return "/work"
}

func (c config) modules(r *report, sources []sourcePin) []string {
	dirs := map[string]bool{}
	for _, src := range sources {
		root := src.path
		if src.role == "yoke" && c.mode == "dist" {
			root = filepath.Join(root, "external", "otel")
		}
		dirs[root] = true
		if c.mode == "dist" {
			switch src.role {
			case "bashy":
				// build-bashy-artifact.sh runs releaseeligibility and dist-image
				// runs the release driver, each a separate module. elfaudit
				// and pkglist are packages in the main module.
				dirs[filepath.Join(root, "tools", "releaseeligibility")] = true
				dirs[filepath.Join(root, filepath.FromSlash(releaseTool))] = true
				dirs[filepath.Join(root, "yoke")] = true // native meet SPA smoke
			case "bash":
				dirs[filepath.Join(root, "cmd")] = true
			}
			continue
		}
		if src.role != "bashy" {
			continue
		}
		for _, sub := range []string{"tools", "optional", "internal/agentos/adapterembed"} {
			tree := filepath.Join(root, sub)
			if _, err := os.Stat(tree); os.IsNotExist(err) {
				continue
			}
			err := filepath.WalkDir(tree, func(path string, entry os.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if entry.IsDir() && (entry.Name() == "testdata" || entry.Name() == "vendor") {
					return filepath.SkipDir
				}
				if entry.Name() == "go.mod" {
					dirs[filepath.Dir(path)] = true
				}
				return nil
			})
			if err != nil {
				r.fail("module inventory %s: %v", tree, err)
			}
		}
	}
	var imageDirs []string
	for _, dir := range sortedKeys(dirs) {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
			r.fail("module %s: %v", dir, err)
			continue
		}
		rel, err := filepath.Rel(c.source, dir)
		if err != nil || !filepath.IsLocal(rel) {
			r.fail("module %s: outside mounted source root", dir)
			continue
		}
		imageDirs = append(imageDirs, filepath.ToSlash(filepath.Join("/work", rel)))
	}
	return imageDirs
}

const moduleEnv = `export GOWORK=off CGO_ENABLED=0 GOFLAGS= GOCACHE=/tmp/preflight-go-build GOTMPDIR=/tmp
go=/usr/local/go/bin/go
if [ -x /tmp/bashy-preflight-go/go/bin/go ]; then go=/tmp/bashy-preflight-go/go/bin/go; fi
`

// The dist driver's pin: `const NfpmVersion = "v2.47.0"` (alone or in a block).
var nfpmPin = regexp.MustCompile(`(?m)^(?:const\s+|var\s+|\s+)NfpmVersion\s*=\s*"(v[0-9]+\.[0-9]+\.[0-9]+)"`)

func (c config) distProbes(r *report, sources []sourcePin) []probe {
	var platforms struct {
		Products []string `json:"platforms"`
		OTel     []string `json:"otel_platforms"`
	}
	root := c.candidateRoot()
	raw, err := os.ReadFile(filepath.Join(root, "release", "platforms.json"))
	if err == nil {
		err = json.Unmarshal(raw, &platforms)
	}
	if err != nil || len(platforms.Products) == 0 {
		r.fail("dist platform inventory: missing platforms: %v", err)
	}
	var result []probe
	for _, pin := range sources {
		rel, err := filepath.Rel(c.source, pin.path)
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		dir := filepath.ToSlash(filepath.Join("/work", rel))
		products := platforms.Products
		var args []string
		switch pin.role {
		case "bashy":
			args = []string{"./cmd/bashy"}
			for _, tool := range []struct{ dir, args string }{
				{dir, "./tools/elfaudit ./tools/pkglist"},
				{dir + "/tools/releaseeligibility", "."},
				{dir + "/" + releaseTool, "."}, // the dist driver itself (go-tool.sh)
				{dir + "/yoke", "./meet"},
			} {
				body := "cd " + quote(tool.dir) + "\n" + moduleEnv +
					`"$go" list -mod=readonly -deps ` + tool.args + " >/dev/null"
				result = append(result, probe{label: "dist tools " + tool.dir + " " + tool.args, body: body})
			}
		case "bash":
			dir += "/cmd"
			args = []string{"./bash", "./sh"}
		case "outpost":
			args = []string{"-tags=fb_archives", "./cmd/outpost"}
		case "yoke":
			products = platforms.OTel
			dir += "/external/otel"
			args = []string{"./cmd/otel"}
		default:
			continue
		}
		for _, platform := range products {
			goos, goarch, ok := strings.Cut(platform, "/")
			if !ok || !artifactVersion.MatchString(goos) || !artifactVersion.MatchString(goarch) {
				r.fail("dist platform inventory: invalid platform %q", platform)
				continue
			}
			body := "cd " + quote(dir) + "\n" + moduleEnv +
				"GOOS=" + quote(goos) + " GOARCH=" + quote(goarch) + ` "$go" list -mod=readonly -deps ` + shellArgs(args...) + " >/dev/null"
			result = append(result, probe{label: "dist dependencies " + pin.role + " " + platform, body: body})
		}
	}
	driver, err := os.ReadFile(filepath.Join(root, releaseTool, "dist.go"))
	pin := nfpmPin.FindSubmatch(driver)
	if err != nil || len(pin) == 0 {
		r.fail("dist nFPM pin missing from %s/dist.go", releaseTool)
	} else {
		result = append(result, probe{label: "cached nFPM", body: `nfpm="${GOCACHE%/*}/dist-tools/nfpm"
if test -d /work/dist-closure; then nfpm=/work/dist-closure/nfpm; fi
test -x "$nfpm"
/usr/local/go/bin/go version -m "$nfpm"`, inspect: func(out string) {
			if !strings.Contains(out, "github.com/goreleaser/nfpm/v2\t"+string(pin[1])+"\t") {
				r.fail("cached nFPM does not match pinned version %s", pin[1])
			}
		}})
	}
	return result
}
