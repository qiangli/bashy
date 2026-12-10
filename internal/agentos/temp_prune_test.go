// Copyright (c) 2025 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/atlas"
)

func writeAged(t *testing.T, path string, size int, at time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func ageDirs(t *testing.T, root string, at time.Time) {
	t.Helper()
	// Children first so a parent's mtime is not bumped after it is set.
	var dirs []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			dirs = append(dirs, p)
		}
		return nil
	})
	slices.Reverse(dirs)
	for _, d := range dirs {
		if err := os.Chtimes(d, at, at); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPruneIdleTempTrees(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	old := now.Add(-48 * time.Hour)

	// A killed build: every entry two days old -> removed.
	idle := filepath.Join(root, "go-build123")
	writeAged(t, filepath.Join(idle, "b001", "_pkg_.a"), 1000, old)
	ageDirs(t, idle, old)

	// A running build: old top-level dir but a fresh nested file -> kept.
	live := filepath.Join(root, "go-build456")
	writeAged(t, filepath.Join(live, "b001", "old.o"), 10, old)
	writeAged(t, filepath.Join(live, "b002", "deep", "new.o"), 10, now.Add(-time.Minute))
	ageDirs(t, live, old)

	// A killed test's HOME with a read-only Go module cache -> removed.
	home := filepath.Join(root, "coreutils-weave-test-99")
	writeAged(t, filepath.Join(home, "go", "pkg", "mod", "m@v1", "x.go"), 24, old)
	ageDirs(t, home, old)
	if err := os.Chmod(filepath.Join(home, "go", "pkg", "mod", "m@v1"), 0o555); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(home, "go", "pkg", "mod"), 0o555); err != nil {
		t.Fatal(err)
	}

	// Not ours: an old dir with another name -> kept, and not counted.
	other := filepath.Join(root, "someone-else-1")
	writeAged(t, filepath.Join(other, "f"), 5, old)
	ageDirs(t, other, old)

	// A symlink named like a candidate is never followed or removed.
	target := filepath.Join(root, "target")
	writeAged(t, filepath.Join(target, "f"), 5, old)
	ageDirs(t, target, old)
	if err := os.Symlink(target, filepath.Join(root, "go-build-link")); err != nil {
		t.Fatal(err)
	}

	report := pruneIdleTempTrees(t.Context(), root, now, tempPruneIdle)
	if len(report.Errors) != 0 {
		t.Fatalf("errors: %v", report.Errors)
	}
	for _, gone := range []string{idle, home} {
		if _, err := os.Lstat(gone); !os.IsNotExist(err) {
			t.Errorf("%s should be removed (err=%v)", gone, err)
		}
	}
	for _, kept := range []string{filepath.Join(live, "b002", "deep", "new.o"), filepath.Join(other, "f"), filepath.Join(target, "f"), filepath.Join(root, "go-build-link")} {
		if _, err := os.Lstat(kept); err != nil {
			t.Errorf("%s should be kept: %v", kept, err)
		}
	}
	if len(report.Removed) != 2 || report.FreedBytes != 1024 || report.Kept != 1 {
		t.Fatalf("report = %+v, want 2 removed, 1024 bytes freed, 1 kept", report)
	}
}

func TestStewardTempPruneDutyIsScheduledAndReported(t *testing.T) {
	i := slices.IndexFunc(stewardDuties, func(d stewardDuty) bool { return d.Name == "temp-prune" })
	if i < 0 {
		t.Fatal("steward duty catalog has no temp-prune duty")
	}
	if d := stewardDuties[i]; d.Interval > 24*time.Hour || !slices.Contains(d.Effects, atlas.EffWrite) {
		t.Fatalf("temp-prune duty = %+v, want at most daily with a write effect", d)
	}

	state := t.TempDir()
	t.Setenv("BASHY_RESOURCES_DIR", state)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	old := time.Now().Add(-48 * time.Hour)
	idle := filepath.Join(tmp, "go-build777")
	writeAged(t, filepath.Join(idle, "f"), 2048, old)
	ageDirs(t, idle, old)

	var notices bytes.Buffer
	if code := stewardTempPrune(t.Context(), &notices); code != 0 {
		t.Fatalf("stewardTempPrune = %d: %s", code, notices.String())
	}
	cmd := newBashyResourcesCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"temp"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "in 1 tree(s)") || !strings.Contains(out.String(), idle) {
		t.Fatalf("bashy resource temp output:\n%s", out.String())
	}
}

func TestResourceTempWithoutReportNamesTheFix(t *testing.T) {
	t.Setenv("BASHY_RESOURCES_DIR", t.TempDir())
	cmd := newBashyResourcesCmd()
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cmd.SetArgs([]string{"temp"})
	err := cmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "bashy steward start") {
		t.Fatalf("err = %v, want it to name `bashy steward start`", err)
	}
}
