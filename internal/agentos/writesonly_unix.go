//go:build unix

package agentos

import (
	"os"
	"syscall"
)

// otherNames is how many names the file has.
func otherNames(fi os.FileInfo) int {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return int(st.Nlink)
	}
	return 1
}
