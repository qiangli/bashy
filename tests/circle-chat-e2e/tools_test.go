package circlechat

import (
	"os"
	"path/filepath"
	"runtime"

	"github.com/qiangli/yoke/pkg/binmgr"
	"github.com/qiangli/yoke/pkg/feed/gitstore"
)

// The gate runs the tools bashy provisions, never a bare name from PATH: a
// native Windows host has neither go nor git on PATH.

// gitBin is the git the circle store itself runs.
func gitBin() string { return gitstore.Bin() }

// goBin is the go command of the toolchain running this test binary; go test
// exports GOROOT to it.
func goBin() string {
	name := "go"
	if runtime.GOOS == "windows" {
		name = "go.exe"
	}
	if root := os.Getenv("GOROOT"); root != "" {
		if p := filepath.Join(root, "bin", name); fileExists(p) {
			return p
		}
	}
	return "go"
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// hostBinCache is this host's cache of tools bashy provisioned, resolved in
// the gate's own environment before any owner home replaces it.
func hostBinCache() string {
	dir, err := binmgr.CacheDir()
	if err != nil {
		return ""
	}
	return dir
}
