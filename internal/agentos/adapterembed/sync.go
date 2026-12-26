//go:build ignore

// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package main

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/qiangli/bashy/internal/agentos/adapterembed/layout"
)

func main() {
	here, err := os.Getwd()
	if err != nil {
		fatalf("getwd: %v", err)
	}
	repoRoot := filepath.Clean(filepath.Join(here, "..", "..", ".."))
	if _, err := os.Stat(filepath.Join(repoRoot, "go.mod")); err != nil {
		fatalf("cannot locate bashy root at %s: %v", repoRoot, err)
	}

	for _, f := range layout.Folders {
		if err := os.RemoveAll(filepath.Join(here, f)); err != nil {
			fatalf("clean %s: %v", f, err)
		}
	}

	count := 0
	totalBytes := 0
	for _, f := range layout.Folders {
		srcDir := filepath.Join(repoRoot, f)
		if _, err := os.Stat(srcDir); os.IsNotExist(err) && f == "examples" {
			continue
		}
		err := filepath.WalkDir(srcDir, func(p string, d fs.DirEntry, werr error) error {
			if werr != nil {
				return werr
			}
			if d.IsDir() {
				if d.Name() == ".git" || d.Name() == "node_modules" {
					return filepath.SkipDir
				}
				return nil
			}
			rel, err := filepath.Rel(repoRoot, p)
			if err != nil {
				return err
			}
			relSlash := filepath.ToSlash(rel)
			if !layout.ShouldEmbed(relSlash) {
				return nil
			}
			raw, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
			dst := filepath.Join(here, filepath.FromSlash(relSlash))
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(dst, raw, 0o644); err != nil {
				return err
			}
			for _, file := range layout.Companions(relSlash, raw) {
				src := filepath.Join(filepath.Dir(p), filepath.FromSlash(file.Runtime))
				data, err := os.ReadFile(src)
				if os.IsNotExist(err) && file.Optional {
					continue // standard-library-only module
				}
				if err != nil {
					return err
				}
				data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
				companion := filepath.Join(filepath.Dir(dst), filepath.FromSlash(file.Embedded))
				if err := os.MkdirAll(filepath.Dir(companion), 0o755); err != nil {
					return err
				}
				if err := os.WriteFile(companion, data, 0o644); err != nil {
					return err
				}
			}
			count++
			totalBytes += len(raw)
			return nil
		})
		if err != nil {
			fatalf("walk %s: %v", srcDir, err)
		}
	}
	if idx, err := layout.GenerateExamplesIndex(repoRoot); err != nil {
		fatalf("generate examples index: %v", err)
	} else if idx != "" {
		if err := os.WriteFile(filepath.Join(here, "examples-index.txt"), []byte(idx), 0o644); err != nil {
			fatalf("write examples-index.txt: %v", err)
		}
	}
	fmt.Printf("synced %d adapter .bsh scripts (%d bytes)\n", count, totalBytes)
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "adapterembed sync: "+format+"\n", args...)
	os.Exit(1)
}
