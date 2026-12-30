package agentos

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"

	"github.com/qiangli/bashy/internal/agentos/adapterembed"
	"github.com/qiangli/bashy/internal/agentos/adapterembed/layout"
)

// embeddedDefaultsDirName returns the content-addressed folder name under an
// embedded-adapters cache root for this binary's bundled defaults.
func embeddedDefaultsDirName() string {
	defaults, err := fs.ReadFile(adapterembed.FS, defaultsScriptRel)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(defaults)
	return "defaults-" + hex.EncodeToString(sum[:16])
}

// materializeEmbeddedDefaults lays out the scripts and their runtime companions
// together, so registrations continue to work after the installer exits.
func materializeEmbeddedDefaults() (string, error) {
	dirName := embeddedDefaultsDirName()
	if dirName == "" {
		return "", fmt.Errorf("read embedded %s: missing", defaultsScriptRel)
	}
	roots := embeddedAdapterCacheRoots()
	roots = roots[:len(roots)-1] // Registrations must never point into the temp fallback.
	if home := os.Getenv("BASHY_HOME"); home != "" {
		roots = append([]string{filepath.Join(home, "cache", "embedded-adapters")}, roots...)
	}
	var lastErr error
	for _, cache := range roots {
		root := filepath.Join(cache, dirName)
		paths := embeddedDefaultCommands()
		paths["bashy-defaults"] = defaultsScriptRel
		var cacheErr error
		for _, rel := range paths {
			rel = layout.ResolveBundledPath(rel)
			data, readErr := fs.ReadFile(adapterembed.FS, rel)
			if readErr != nil {
				if errors.Is(readErr, fs.ErrNotExist) {
					continue // The defaults script skips entries absent from this bundle.
				}
				cacheErr = fmt.Errorf("read embedded %s: %w", rel, readErr)
				break
			}
			missingCompanion := false
			for _, companion := range layout.Companions(rel, data) {
				if companion.Optional {
					continue
				}
				if _, err := fs.ReadFile(adapterembed.FS, path.Join(path.Dir(rel), companion.Embedded)); err != nil {
					if errors.Is(err, fs.ErrNotExist) {
						missingCompanion = true
						break
					}
					cacheErr = err
					break
				}
			}
			if cacheErr != nil {
				break
			}
			if missingCompanion {
				continue
			}
			if _, writeErr := writeEmbeddedCacheFile(filepath.Join(root, filepath.FromSlash(rel)), data, 0o755); writeErr != nil {
				cacheErr = fmt.Errorf("write %s: %w", filepath.Join(root, filepath.FromSlash(rel)), writeErr)
				break
			}
			for _, companion := range layout.Companions(rel, data) {
				name := path.Join(path.Dir(rel), companion.Embedded)
				body, readErr := fs.ReadFile(adapterembed.FS, name)
				if readErr != nil {
					if companion.Optional {
						continue
					}
					cacheErr = fmt.Errorf("read embedded companion %s: %w", name, readErr)
					break
				}
				perm := os.FileMode(0o644)
				if companion.Executable {
					perm = 0o755
				}
				target := filepath.Join(root, filepath.FromSlash(path.Join(path.Dir(rel), companion.Runtime)))
				if _, writeErr := writeEmbeddedCacheFile(target, body, perm); writeErr != nil {
					cacheErr = fmt.Errorf("write %s: %w", target, writeErr)
					break
				}
			}
			if cacheErr != nil {
				break
			}
		}
		if cacheErr == nil {
			return adapterScriptPath(filepath.Join(root, filepath.FromSlash(defaultsScriptRel))), nil
		}
		lastErr = cacheErr
	}
	return "", fmt.Errorf("materialize embedded defaults: %w", lastErr)
}
