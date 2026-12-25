//go:build !windows

package todayfront

import (
	"debug/buildinfo"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise the checkout adapters even on hosts where the default would
// be the embedded script's in-process fallback.
func front(t *testing.T) (string, string) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	tmp, err := os.MkdirTemp("/tmp", "front-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	for _, k := range []string{"GOCACHE", "GOMODCACHE"} {
		b, err := exec.Command("go", "env", k).Output()
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv(k, strings.TrimSpace(string(b)))
	}
	for _, item := range os.Environ() {
		k, _, _ := strings.Cut(item, "=")
		if strings.HasPrefix(k, "BASHY_") || strings.HasPrefix(k, "WEAVE_") || strings.HasPrefix(k, "XDG_") {
			t.Setenv(k, "")
		}
	}
	t.Setenv("HOME", tmp)
	t.Setenv("GOWORK", "off")
	t.Setenv("CGO_ENABLED", "0")
	t.Setenv("BASHY_ADAPTERS_ROOT", root)
	cache := filepath.Join(tmp, "adapters")
	t.Setenv("BASHY_ADAPTER_CACHE", cache)
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", tmp+":"+filepath.Dir(goBin)+":/usr/bin:/bin")
	t.Setenv("BASHY_FLEET_SEEDS", "off")
	build := exec.Command("go", "build", "-mod=readonly", "-o", filepath.Join(tmp, "bashy"), "./cmd/bashy")
	build.Dir = root
	if b, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, b)
	}
	return root, cache
}

func yokeVersion(t *testing.T, bin string) string {
	t.Helper()
	info, err := buildinfo.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	for _, dep := range info.Deps {
		if dep.Path == "github.com/qiangli/yoke" && dep.Replace == nil && dep.Version != "" {
			return dep.Version
		}
	}
	t.Fatal("no pinned yoke in ", bin)
	return ""
}

func TestTodayAdapterCommands(t *testing.T) {
	_, cache := front(t)
	bin, err := exec.LookPath("bashy")
	if err != nil {
		t.Fatal(err)
	}
	want := yokeVersion(t, bin)
	for _, name := range []string{"sprint", "chat"} {
		out, err := exec.Command("bashy", name, "--help").CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v %s", name, err, out)
		}
		if name == "sprint" {
			for _, cmd := range []string{"reviewer-session", "transfer"} {
				if !strings.Contains(string(out), "\n  "+cmd+" ") {
					t.Error("missing", cmd)
				}
			}
		}
		if got := yokeVersion(t, filepath.Join(cache, "yoke", name)); got != want {
			t.Errorf("%s uses %s, want %s", name, got, want)
		}
	}
}
