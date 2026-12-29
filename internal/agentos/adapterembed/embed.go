// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

// Package adapterembed embeds the Bash# command adapter scripts (.bsh) from
// toolchain/, yoke/, and bundled/ (examples/ lives in dhnt/examples and
// optional/ lives in dhnt/optional, both fetched on demand; custom/ is
// mechanism-only) into the bashy binary as the last-resort fallback in
// resolveAdapterScript. Go-fence scripts also carry their pinned module
// metadata; standalone adapter Go sources stay external.
//
//go:generate go run ./sync.go
package adapterembed

import "embed"

// The directory patterns include go.mod.embed and go.sum companions. A literal
// go.mod would make go:embed treat its directory as a separate Go module.
//
//go:embed toolchain yoke bundled examples-index.txt examples-scope.txt
var FS embed.FS
