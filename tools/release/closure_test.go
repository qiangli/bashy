package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDistClosure(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "signed-runner"), 0755); err != nil {
		t.Fatal(err)
	}
	write := func(file, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, file), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{"nfpm", "govulncheck", "vulndb.zip", "signed-runner/cosign-linux-arm64", "signed-runner/v1-runner-linux-arm64.gz"} {
		write(file, "fixture")
	}
	write("db.json", `{"modified":"2026-01-01T00:00:00Z"}`)
	now := time.Now().UTC()
	if err := sealClosure(root, now); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyClosure(root); err != nil {
		t.Fatal(err)
	}
	if obs := snapshotObservation(root, now); obs == nil || obs.Year() != 2026 {
		t.Fatal("lost database observation")
	}
	for _, delta := range []time.Duration{-time.Hour, 25 * time.Hour} {
		if snapshotObservation(root, now.Add(delta)) != nil {
			t.Fatal("trusted stale or future upstream observation")
		}
	}
	write("nfpm", "changed")
	if _, err := verifyClosure(root); err == nil {
		t.Fatal("accepted corrupted nfpm")
	}
	write("nfpm", "fixture")
	write("signed-runner/v1-runner-undeclared", "extra")
	if _, err := verifyClosure(root); err == nil {
		t.Fatal("accepted undeclared runner")
	}
	if err := os.Remove(filepath.Join(root, "govulncheck")); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyClosure(root); err == nil {
		t.Fatal("accepted missing scanner")
	}
}

func TestExtractDatabase(t *testing.T) {
	for _, extra := range []string{"ID/GO-2026-0001.json", "../escape", "index/db.json"} {
		t.Run(extra, func(t *testing.T) {
			root := t.TempDir()
			f, err := os.Create(filepath.Join(root, "vulndb.zip"))
			if err != nil {
				t.Fatal(err)
			}
			w := zip.NewWriter(f)
			for _, file := range []string{"index/db.json", "index/vulns.json", "index/modules.json", extra} {
				dst, err := w.Create(file)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = dst.Write([]byte(`{"modified":"2026-01-01T00:00:00Z"}`)); err != nil {
					t.Fatal(err)
				}
			}
			if err = w.Close(); err != nil {
				t.Fatal(err)
			}
			if err = f.Close(); err != nil {
				t.Fatal(err)
			}
			dest := filepath.Join(root, "vulndb")
			index := filepath.Join(root, "db.json")
			if err := os.WriteFile(index, []byte(`{"modified":"2026-01-01T00:00:00Z"}`), 0644); err != nil {
				t.Fatal(err)
			}
			err = prepareDatabase(root, dest)
			if (err == nil) != strings.HasPrefix(extra, "ID/") {
				t.Fatalf("unexpected extraction result: %v", err)
			}
			if err == nil {
				if err := os.WriteFile(index, []byte(`{"modified":"2026-01-02T00:00:00Z"}`), 0644); err != nil {
					t.Fatal(err)
				}
				if err := prepareDatabase(root, filepath.Join(root, "stale")); err == nil {
					t.Fatal("accepted stale snapshot")
				}
			}
			if _, err = os.Stat(filepath.Join(root, "escape")); !os.IsNotExist(err) {
				t.Fatal("zip escaped destination")
			}
		})
	}
}

func TestClosureRequiresOffline(t *testing.T) {
	t.Setenv("BASHY_BUILD_RUN", "1")
	t.Setenv("BASHY_OFFLINE", "1")
	t.Setenv("GOPROXY", "off")
	if err := distClosure([]string{"preload"}); err == nil {
		t.Fatal("preload in sealed image")
	}
	t.Setenv("GOPROXY", "direct")
	if err := distClosure([]string{"receipt"}); err == nil || !strings.Contains(err.Error(), "sealed") {
		t.Fatal(err)
	}
}
