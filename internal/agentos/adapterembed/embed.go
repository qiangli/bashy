// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

// Package adapterembed embeds the Bash# command adapter scripts (.bsh) from
// optional/, toolchain/, yoke/, and examples/ (custom/ is now mechanism-only and embeds no .bsh) into the bashy binary
// as the last-resort fallback in resolveAdapterScript. Go-fence scripts also
// carry their pinned module metadata; standalone adapter Go sources stay external.
//
//go:generate go run ./sync.go
package adapterembed

import "embed"

// The directory patterns include go.mod.embed and go.sum companions. A literal
// go.mod would make go:embed treat its directory as a separate Go module.
//
//go:embed optional toolchain yoke bundled examples
var FS embed.FS
