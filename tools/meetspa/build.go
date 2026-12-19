package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func extract(data []byte, dir string) error {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var total int64
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag == tar.TypeDir {
			continue
		}
		prefix, name, ok := strings.Cut(h.Name, "/")
		if !ok || prefix == "" || prefix == ".." || !fs.ValidPath(name) || strings.ContainsAny(name, "\\:") || !filepath.IsLocal(name) || h.Typeflag != tar.TypeReg {
			return fmt.Errorf("invalid source entry %q", h.Name)
		}
		total += h.Size
		if total > 256<<20 {
			return fmt.Errorf("oversize archive")
		}
		dst := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			return err
		}
		f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644|fs.FileMode(h.Mode&0111))
		if err != nil {
			return err
		}
		_, err = io.Copy(f, tr)
		ce := f.Close()
		if err != nil {
			return err
		}
		if ce != nil {
			return ce
		}
	}
}

// Reconstruct peer-specific snapshots in a private tree. No package's
// install scripts run. A package sees its declared dependencies by name.
func (g *graph) materialize(dir, cache string) error {
	modules := func(key string) string {
		if key == "" {
			return filepath.Join(dir, "node_modules")
		}
		return filepath.Join(dir, "node_modules", ".sources", id(key), "node_modules")
	}
	pkgdir := func(key string) string { return filepath.Join(modules(key), g.archives[key].name) }
	for key, a := range g.archives {
		data, err := a.read(cache)
		if err != nil {
			return err
		}
		if err := extract(data, pkgdir(key)); err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
	}
	for key, links := range g.links {
		for name, child := range links {
			link := filepath.Join(modules(key), name)
			if err := os.MkdirAll(filepath.Dir(link), 0755); err != nil {
				return err
			}
			rel, err := filepath.Rel(filepath.Dir(link), pkgdir(child))
			if err != nil {
				return err
			}
			if err := os.Symlink(rel, link); err != nil {
				return err
			}
		}
	}
	return nil
}

func (g *graph) build(web, cache string) error {
	dir, err := os.MkdirTemp("", "meet-spa-build-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	// Tailwind also scans the selectors used by the browser tests.
	if err := os.Mkdir(filepath.Join(dir, "e2e"), 0755); err != nil {
		return err
	}
	for _, name := range []string{"e2e/meet-room.spec.ts", "package.json", "index.html", "tsconfig.json", "tsconfig.app.json", "tsconfig.node.json", "vite.config.ts"} {
		b, err := os.ReadFile(filepath.Join(web, name))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0644); err != nil {
			return err
		}
	}
	if err := os.CopyFS(filepath.Join(dir, "src"), os.DirFS(filepath.Join(web, "src"))); err != nil {
		return err
	}
	if err := g.materialize(dir, cache); err != nil {
		return err
	}
	for _, args := range [][]string{{"node_modules/typescript/bin/tsc", "-b"}, {"node_modules/vite/bin/vite.js", "build"}} {
		node := "node"
		if b := os.Getenv("BASHY_BIN"); b != "" {
			node = b
			args = append([]string{"node"}, args...)
		}
		cmd := exec.Command(node, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "BASHY_OFFLINE=1", "NODE_OPTIONS=", "NODE_PATH=", "ESBUILD_BINARY_PATH=", "npm_config_offline=true")
		cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%s: %w", args, err)
		}
	}
	target := filepath.Join(web, "dist")
	stage, err := os.MkdirTemp(web, ".meet-dist-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err := os.CopyFS(stage, os.DirFS(filepath.Join(dir, "dist"))); err != nil {
		return err
	}
	old := stage + ".old"
	if err := os.Rename(target, old); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(stage, target); err != nil {
		_ = os.Rename(old, target)
		return err
	}
	return os.RemoveAll(old)
}
