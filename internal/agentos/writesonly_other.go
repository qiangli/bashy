//go:build !unix

package agentos

import "os"

// otherNames is how many names the file has; it is not told here.
func otherNames(os.FileInfo) int { return 1 }
