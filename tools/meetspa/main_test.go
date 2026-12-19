package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLockedGraph(t *testing.T) {
	web, cache := t.TempDir(), t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(web, name), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	raw := []byte("source")
	dig := sha512.Sum512(raw)
	sum := base64.StdEncoding.EncodeToString(dig[:])
	write("package.json", `{"devDependencies":{"vite":"^6","typescript":"^5"}}`)
	write("pnpm-lock.yaml", fmt.Sprintf(`lockfileVersion: '9.0'
importers:
  .:
    devDependencies:
      vite: {specifier: ^6, version: 6.0.1(typescript@5.0.1)}
      typescript: {specifier: ^5, version: 5.0.1}
packages:
  vite@6.0.1: {resolution: {integrity: sha512-%[1]s}}
  typescript@5.0.1: {resolution: {integrity: sha512-%[1]s}}
snapshots:
  vite@6.0.1(typescript@5.0.1):
    dependencies:
      typescript: 5.0.1
  typescript@5.0.1: {}
`, sum))
	g, err := readGraph(web)
	if err != nil {
		t.Fatal(err)
	}
	vite := g.links[""]["vite"]
	if g.links[vite]["typescript"] != "typescript@5.0.1" {
		t.Fatal("lost peer dependency")
	}
	a := g.archives[vite]
	t.Setenv("BASHY_OFFLINE", "1")
	if err := g.preload(cache); err == nil {
		t.Fatal("sealed preload accepted")
	}
	if _, err := a.read(cache); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing source: %v", err)
	}
	if err := os.WriteFile(a.file(cache), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := a.read(cache); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a.file(cache), []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := a.read(cache); err == nil || !strings.Contains(err.Error(), "integrity") {
		t.Fatalf("bad source: %v", err)
	}
	write("package.json", `{"devDependencies":{"vite":"^7","typescript":"^5"}}`)
	if _, err := readGraph(web); err == nil {
		t.Fatal("accepted stale lockfile")
	}
}

func TestExtractRejectsUntrustedPaths(t *testing.T) {
	for _, name := range []string{"package/../escape", "package//root", "package/link", "package/index.js"} {
		var b bytes.Buffer
		gz := gzip.NewWriter(&b)
		tw := tar.NewWriter(gz)
		h := tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0644}
		if name == "package/link" {
			h.Typeflag = tar.TypeSymlink
			h.Linkname = "../escape"
		}
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(t.TempDir(), "dep")
		if err := extract(b.Bytes(), dir); (err == nil) != (name == "package/index.js") {
			t.Fatalf("%s: %v", name, err)
		}
	}
}
