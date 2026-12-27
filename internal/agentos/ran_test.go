package agentos

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/qiangli/coreutils/pkg/lockfile"
)

func TestRanRetention(t *testing.T) {
	t.Setenv("BASHY_HOME", t.TempDir())
	dir := ranDir()
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	expired := filepath.Join(dir, fmt.Sprintf("%019d-expired.json", now.Add(-ranAge-time.Hour).UnixNano()))
	if err := os.WriteFile(expired, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	oldest := filepath.Join(dir, fmt.Sprintf("%019d-oldest.json", now.Add(-time.Hour).UnixNano()))
	if err := os.WriteFile(oldest, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	for i := range ranCount - 1 {
		file := filepath.Join(dir, fmt.Sprintf("%019d-%d.json", now.Add(-time.Minute).UnixNano(), i))
		if err := os.WriteFile(file, []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	path, rec := startRan([]byte("new body"), dir)
	if path == "" {
		t.Fatal("no record created")
	}
	if n := len(ranFiles(dir)); n != ranCount {
		t.Fatalf("%d records, want %d", n, ranCount)
	}
	for _, file := range []string{expired, oldest} {
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatalf("retained %s: %v", file, err)
		}
	}
	rec.finish(0)
	saveRan(oldest, rec)
	if _, err := os.Stat(oldest); !os.IsNotExist(err) {
		t.Fatalf("evicted record was recreated: %v", err)
	}
	saveRan(path, rec)
	if got := lookupRan([]byte("new body")); !got.clean() {
		t.Fatalf("completed record: %+v", got)
	}
}

func TestRanStoreOptional(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("BASHY_HOME", "")
	for _, home := range []string{"", dir} {
		t.Setenv("HOME", home)
		if path, _ := startRan([]byte(":"), dir); path != "" {
			t.Fatalf("unexpected record %q", path)
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
			t.Fatalf("unexpected files: %v %v", entries, err)
		}
	}
	t.Setenv("BASHY_HOME", dir)
	lock, err := lockfile.Acquire(filepath.Join(ranDir(), ".lock"), lockfile.Holder{})
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	start := time.Now()
	if path, _ := startRan([]byte(":"), dir); path != "" || time.Since(start) > 100*time.Millisecond {
		t.Fatalf("locked store: %q after %v", path, time.Since(start))
	}
}
