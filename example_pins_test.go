package bashy

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// An example that pins the digest of its own source (server.digest in
// shaped.json) refuses every user when the source changes and the pin does
// not: a version bump or a gofmt is enough. The examples are modules of their
// own, so this check runs here, with the normal tests.
func TestExampleSourceDigestsMatch(t *testing.T) {
	checked := 0
	for _, root := range []string{"bundled", "examples"} {
		if _, err := os.Stat(root); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && (d.Name() == "node_modules" || d.Name() == "testdata") {
				return filepath.SkipDir
			}
			if d.Name() != "shaped.json" {
				return nil
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			var manifest struct {
				Server struct {
					Digest string `json:"digest"`
				} `json:"server"`
			}
			if err := json.Unmarshal(raw, &manifest); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			pinned := manifest.Server.Digest
			if pinned == "" {
				return nil
			}
			checked++
			got, err := exampleSourceDigest(filepath.Dir(path))
			if err != nil {
				return err
			}
			if got == pinned {
				return nil
			}
			if os.Getenv("RENEW_EXAMPLE_PINS") == "1" {
				t.Logf("%s: %s -> %s", path, pinned, got)
				return os.WriteFile(path, bytes.ReplaceAll(raw, []byte(pinned), []byte(got)), 0o644)
			}
			t.Errorf("%s pins %s, its source is %s: every user of this example is refused.\n"+
				"Review what changed in go.mod, go.sum and server/, then renew the pin:\n"+
				"RENEW_EXAMPLE_PINS=1 bashy go test -count=1 -run TestExampleSourceDigestsMatch .", path, pinned, got)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if checked == 0 {
		t.Fatal("no example with a pinned source digest was found; bundled/desk/form has one")
	}
}

// exampleSourceDigest follows examples/desk/form/server/digest.go: go.mod,
// go.sum and every file of server/ without a leading dot, carriage returns
// left out.
func exampleSourceDigest(root string) (string, error) {
	files := []string{"go.mod", "go.sum"}
	err := filepath.WalkDir(filepath.Join(root, "server"), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(files)
	total := sha256.New()
	for _, name := range files {
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if err != nil {
			return "", err
		}
		fmt.Fprintf(total, "%x  %s\n", sha256.Sum256(bytes.ReplaceAll(raw, []byte{'\r'}, nil)), name)
	}
	return fmt.Sprintf("sha256:%x", total.Sum(nil)), nil
}
