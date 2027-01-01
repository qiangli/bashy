// Copyright (c) 2025 qiangli
// See LICENSE for licensing information

//go:build !bashy_engines || bashy_host || (!windows && !cgo && !containers_image_openpgp) || (windows && (!remote || !containers_image_openpgp))

package agentos

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/nfthelper"
	"github.com/qiangli/yoke/pkg/podstore"
)

var hex64 = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Every pinned asset must carry a real sha256 and a tree entrypoint — the
// fail-closed download path refuses anything else, and a typo here would only
// surface on a fresh host.
func TestPodmanPinsComplete(t *testing.T) {
	for plat, a := range podmanAssets {
		if !hex64.MatchString(a.sha256) {
			t.Errorf("%s: sha256 %q is not 64 hex", plat, a.sha256)
		}
		if a.entrypoint == "" || !strings.HasPrefix(a.url, "https://github.com/") {
			t.Errorf("%s: incomplete pin %+v", plat, a)
		}
		if strings.HasPrefix(plat, "windows/") != strings.HasSuffix(a.entrypoint, ".exe") {
			t.Errorf("%s: entrypoint %q has the wrong suffix", plat, a.entrypoint)
		}
	}
	for name, a := range darwinHelperAssets {
		if !hex64.MatchString(a.sha256) || a.entrypoint != "" {
			t.Errorf("darwin helper %s: bad pin %+v", name, a)
		}
	}
	for _, plat := range []string{"linux/amd64", "linux/arm64", "darwin/arm64", "darwin/amd64", "windows/amd64", "windows/arm64"} {
		if _, ok := podmanAssets[plat]; !ok {
			t.Errorf("no podman pin for %s", plat)
		}
	}
}

func TestProvisionPodmanRepairsMissingDarwinHelpersOnCacheHit(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("darwin helper layout")
	}

	cache := t.TempDir()
	t.Setenv("BASHY_BIN_CACHE", cache)
	t.Setenv("CONTAINERS_CONF_OVERRIDE", "")
	writeExecutable := func(p string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("stub"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	podmanAsset := podmanAssets["darwin/"+runtime.GOARCH]
	podman := filepath.Join(cache, "podman", podmanAsset.version, filepath.FromSlash(podmanAsset.entrypoint))
	writeExecutable(podman)
	for name, asset := range darwinHelperAssets {
		writeExecutable(filepath.Join(cache, "podman-"+name, asset.version, "podman-"+name))
		writeExecutable(filepath.Join(cache, name)) // legacy flat helper must survive
	}

	if got := provisionPodman(context.Background()); got != podman {
		t.Fatalf("provisionPodman() = %q, want cached %q", got, podman)
	}
	if err := os.RemoveAll(filepath.Join(cache, podmanHelperDirName)); err != nil {
		t.Fatal(err)
	}
	// Dispatch resolves a flat cached binary without calling provisionPodman.
	applyManagedPodmanEnv(podman, nil)
	for name := range darwinHelperAssets {
		if !isExecutable(filepath.Join(cache, podmanHelperDirName, name)) {
			t.Errorf("missing repaired %s helper", name)
		}
		if !isExecutable(filepath.Join(cache, name)) {
			t.Errorf("legacy flat %s helper was changed", name)
		}
	}
	conf := filepath.Join(cache, podmanHelperDirName, podmanConfOverrideName)
	if got := os.Getenv("CONTAINERS_CONF_OVERRIDE"); got != conf {
		t.Fatalf("CONTAINERS_CONF_OVERRIDE = %q, want %q", got, conf)
	}
	if _, err := os.Stat(conf); err != nil {
		t.Fatalf("repaired helper config: %v", err)
	}
}

func TestManagedPodmanRootLinux(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux layout")
	}
	a := podmanAssets["linux/"+runtime.GOARCH]
	root := filepath.Join("/cache", "podman", a.version, strings.SplitN(a.entrypoint, "/", 2)[0])
	bin := filepath.Join("/cache", "podman", a.version, filepath.FromSlash(a.entrypoint))
	if got := managedPodmanRoot(bin); got != root {
		t.Fatalf("managedPodmanRoot(%q) = %q, want %q", bin, got, root)
	}
	if managedPodmanRoot("/usr/bin/podman") != "" {
		t.Fatal("a host podman must not be treated as managed")
	}
}

func TestApparmorUsernsHint(t *testing.T) {
	if apparmorUsernsHint(0, "1") != "" || apparmorUsernsHint(1000, "0") != "" || apparmorUsernsHint(1000, "") != "" {
		t.Fatal("hint must only fire for a non-root user on a restricting host")
	}
	if h := apparmorUsernsHint(1000, "1"); !strings.Contains(h, "apparmor_restrict_unprivileged_userns=0") {
		t.Fatalf("hint should name the sysctl: %q", h)
	}
}

func TestPodmanConfOverrideLinuxPaths(t *testing.T) {
	conf := podmanConfOverrideLinux("/c/podman/v6/podman-linux-amd64")
	if want := `helper_binaries_dir = [` + fmt.Sprintf("%q", nfthelper.Dir()) + `, `; !strings.Contains(conf, want) {
		t.Errorf("nft helper must be first in helper_binaries_dir: %s", conf)
	}
	for _, want := range []string{
		`conmon_path = ["/c/podman/v6/podman-linux-amd64/usr/local/lib/podman/conmon"]`,
		`crun = ["/c/podman/v6/podman-linux-amd64/usr/local/bin/crun"]`,
		`network_backend = "netavark"`,
		`cgroup_manager = "cgroupfs"`,
	} {
		if !strings.Contains(conf, want) {
			t.Errorf("override missing %s\n%s", want, conf)
		}
	}
}

func TestManagedPodmanNftHelperOnlyForEmbeddedEngine(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("managed Linux Podman child environment")
	}
	cache := t.TempDir()
	t.Setenv("BASHY_BIN_CACHE", cache)
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv(nfthelper.EnvName, "")
	t.Setenv("CONTAINERS_CONF_OVERRIDE", "")
	a := podmanAssets["linux/"+runtime.GOARCH]
	bin := filepath.Join(cache, "podman", a.version, filepath.FromSlash(a.entrypoint))
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("BASHY_PODMAN_SYSTEM", "1")
	applyManagedPodmanEnv(bin, nil)
	if os.Getenv(nfthelper.EnvName) != "" || strings.Contains(os.Getenv("PATH"), nfthelper.Dir()) {
		t.Fatal("system Podman inherited the private nft helper")
	}
	t.Setenv("BASHY_PODMAN_SYSTEM", "")
	applyManagedPodmanEnv("/usr/bin/podman", nil)
	if os.Getenv(nfthelper.EnvName) != "" || strings.Contains(os.Getenv("PATH"), nfthelper.Dir()) {
		t.Fatal("host Podman inherited the private nft helper")
	}
	applyManagedPodmanEnv(bin, nil)
	if os.Getenv(nfthelper.EnvName) != "1" {
		t.Fatalf("managed Podman missing %s", nfthelper.EnvName)
	}
	if first := strings.Split(os.Getenv("PATH"), string(os.PathListSeparator))[0]; first != nfthelper.Dir() {
		t.Fatalf("first PATH dir = %q, want %q", first, nfthelper.Dir())
	}
	if _, err := os.Lstat(filepath.Join(nfthelper.Dir(), "nft")); err != nil {
		t.Fatalf("nft helper was not staged: %v", err)
	}
	conf, err := os.ReadFile(os.Getenv("CONTAINERS_CONF_OVERRIDE"))
	if err != nil || !strings.Contains(string(conf), `helper_binaries_dir = [`+fmt.Sprintf("%q", nfthelper.Dir())+`, `) {
		t.Fatalf("managed config missing nft helper: %v\n%s", err, conf)
	}
}

func TestPodmanLinuxPathAddsSystemSbinWithoutReordering(t *testing.T) {
	got := strings.Split(podmanLinuxPath("/candidate/bin:/usr/bin:/bin:/usr/sbin"), ":")
	want := []string{"/candidate/bin", "/usr/bin", "/bin", "/usr/sbin", "/usr/local/sbin", "/sbin"}
	if strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("podmanLinuxPath() = %q, want %q", got, want)
	}
}

// One computer, one container store: the pinned engine is started in three
// places (this package, the podman adapter, yoke's engine package). Each must
// take the store and its lock type from podstore.Apply and from nowhere else.
func TestPodmanStoreIsTheSameInEveryPlace(t *testing.T) {
	yokeDir, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/qiangli/yoke").Output()
	if err != nil {
		t.Fatalf("go list -m github.com/qiangli/yoke: %v", err)
	}
	for _, k := range []string{"HOME", "XDG_DATA_HOME", "XDG_RUNTIME_DIR", "XDG_CACHE_HOME", "XDG_CONFIG_HOME"} {
		t.Setenv(k, t.TempDir())
	}
	t.Setenv("CONTAINERS_STORAGE_CONF", "")
	t.Setenv("CONTAINERS_CONF_OVERRIDE", "")
	root := t.TempDir()
	for _, tc := range []struct {
		mode string
		args []string
		own  string // "yes", "no", or "" when the computer's default store decides
	}{
		{"own", []string{"run", "--rm", "x"}, "yes"},
		{"shared", []string{"ps"}, "no"},
		{"own", []string{"--root", "/x", "ps"}, "no"},
		{"own", []string{"ps", "--root", "/x"}, "no"},
		{"", []string{"--log-level", "error", "ps"}, ""},
	} {
		t.Setenv("BASHY_PODMAN_STORE", tc.mode)
		wantArgs, wantConf := podstore.Apply(tc.args, podmanConfOverrideLinux(root))
		p, gotArgs, err := writePodmanConfOverride(root, tc.args)
		if err != nil {
			t.Fatal(err)
		}
		gotConf, _ := os.ReadFile(p)
		own := strings.Contains(wantConf, "lock_type = \"file\"")
		if strings.Join(gotArgs, " ") != strings.Join(wantArgs, " ") || string(gotConf) != wantConf ||
			own != (len(wantArgs) == len(tc.args)+8) || own != (filepath.Base(p) == podmanOwnConfOverrideName) {
			t.Errorf("%q %q: args %q, want %q; file %s:\n%s", tc.mode, tc.args, gotArgs, wantArgs, p, gotConf)
		}
		if tc.own != "" && own != (tc.own == "yes") {
			t.Errorf("%q %q: own store = %v", tc.mode, tc.args, own)
		}
	}
	for _, f := range []string{"engines_podman.go", filepath.Join("..", "..", "yoke", "podman", "podman_runtime.go"),
		filepath.Join(strings.TrimSpace(string(yokeDir)), "external", "podman", "engine", "cli.go")} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		calls := regexp.MustCompile(`podstore\.[A-Z]\w*\(`).FindAllString(src, -1)
		if len(calls) != 1 || !strings.Contains(src, "podstore.Apply(args, ") || strings.Contains(src, "lock_type") || strings.Contains(src, "--runroot") {
			t.Errorf("%s: store and lock type must come from exactly one podstore.Apply(args, ...) call", f)
		}
	}
}
