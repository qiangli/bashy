package agentos

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path"
	"path/filepath"

	"github.com/qiangli/bashy/internal/agentos/adapterembed"
	"github.com/qiangli/bashy/internal/agentos/adapterembed/layout"
)

// materializeEmbeddedDefaults lays out the scripts and their runtime companions
// together, so registrations continue to work after the installer exits.
func materializeEmbeddedDefaults() string {
	defaults, err := fs.ReadFile(adapterembed.FS, defaultsScriptRel)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(defaults)
	for _, cache := range embeddedAdapterCacheRoots() {
		root := filepath.Join(cache, "defaults-"+hex.EncodeToString(sum[:16]))
		paths := embeddedDefaultCommands()
		paths["bashy-defaults"] = defaultsScriptRel
		ok := true
		for _, rel := range paths {
			data, readErr := fs.ReadFile(adapterembed.FS, rel)
			if readErr != nil {
				ok = false
				break
			}
			if _, writeErr := writeEmbeddedCacheFile(filepath.Join(root, filepath.FromSlash(rel)), data, 0o755); writeErr != nil {
				ok = false
				break
			}
			for _, companion := range layout.Companions(rel, data) {
				name := path.Join(path.Dir(rel), companion.Embedded)
				body, readErr := fs.ReadFile(adapterembed.FS, name)
				if readErr != nil {
					if companion.Optional {
						continue
					}
					ok = false
					break
				}
				perm := os.FileMode(0o644)
				if companion.Executable {
					perm = 0o755
				}
				target := filepath.Join(root, filepath.FromSlash(path.Join(path.Dir(rel), companion.Runtime)))
				if _, writeErr := writeEmbeddedCacheFile(target, body, perm); writeErr != nil {
					ok = false
					break
				}
			}
			if !ok {
				break
			}
		}
		if ok {
			return adapterScriptPath(filepath.Join(root, filepath.FromSlash(defaultsScriptRel)))
		}
	}
	return ""
}
