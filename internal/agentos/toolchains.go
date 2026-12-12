package agentos

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/qiangli/bash/pathconv"
	"github.com/qiangli/bash/polyglot"
	"github.com/qiangli/yoke/external/bun"
	"github.com/qiangli/yoke/external/gotoolchain"
	"github.com/qiangli/yoke/external/node"
	"github.com/qiangli/yoke/external/pwsh"
	"github.com/qiangli/yoke/external/python"
	"github.com/qiangli/yoke/external/rust"
	"github.com/qiangli/yoke/external/zigcc"
	"github.com/qiangli/yoke/pkg/binmgr"
)

// islandToolchains is the table behind the fence rule — "a fence never
// resolves its tool from PATH": one row per tool name a Bash# island or the
// Go front end may ask for, each answered by the provisioner the matching
// `bashy <tool>` front door already runs (pinned release, digest-verified,
// cached; download+exec, never bundled). The same request yields the same
// program on every host, which is what makes an island's fingerprint and its
// attestation comparable across machines.
//
// Licenses (of the archive as read, not the badge — docs/fence-toolchain-licenses.md
// is the record): Go BSD-3 · Zig MIT (bundles LGPL-2.1 glibc and ZPL-2.1 mingw-w64
// libc trees as compile-time inputs) · uv MIT/Apache-2.0 + CPython PSF-2.0 (libedit,
// no GNU readline) · Node MIT (bundles npm, Artistic-2.0: permissive, non-copyleft) + typescript Apache-2.0 ·
// Bun: its own code MIT but the binary statically links LGPL-2 JavaScriptCore and
// LGPL-2.1 tinycc, so not permissive as a program (download+exec only, never the
// default) · rustup MIT/Apache-2.0. A row's Ensure is cache-first, so the cost is
// paid once; `bashy check --prepare` pays it ahead of a run.
var islandToolchains = map[string]func(ctx context.Context) (argv []string, why string, err error){
	"go": func(ctx context.Context) ([]string, string, error) {
		return provisionedGo(ctx, gotoolchain.Ensure)
	},
	"cc": provisionedCC,
	// rustc's -C linker= takes one program: a wrapper over zig cc.
	"cc-linker": provisionedLinker,
	"clang":     provisionedCC,
	"c++":       provisionedCXX,
	"clang++":   provisionedCXX,
	"python3": func(ctx context.Context) ([]string, string, error) {
		return provisionedPython(ctx, "")
	},
	"node": func(ctx context.Context) ([]string, string, error) {
		bin, _, err := node.Ensure(ctx, "")
		return single(bin, "selected provisioned node "+node.DefaultVersion, err)
	},
	// bun: the runtime a project selects with a bun lockfile or
	// BASHPP_TYPESCRIPT_RUNTIME=bun (node stays the default).
	"bun": func(ctx context.Context) ([]string, string, error) {
		bin, err := bun.Ensure(ctx, "")
		return single(bin, "selected provisioned "+bun.DefaultVersion, err)
	},
	// The TypeScript island's compiler MODULE (asked for by name when the
	// project carries no typescript of its own): the pinned package dir.
	"typescript": func(ctx context.Context) ([]string, string, error) {
		dir, err := node.EnsureTypeScript(ctx)
		return single(dir, "selected provisioned typescript "+node.DefaultTypeScript, err)
	},
	"rustc": func(ctx context.Context) ([]string, string, error) {
		bin, err := rust.EnsureRustc(ctx)
		return single(bin, "selected provisioned rustc ("+rust.DefaultToolchain+")", err)
	},
	"pwsh": provisionedPwsh,
}

// provisionedGo answers the "go" row and pins GOROOT to the managed
// toolchain's root. The resolver protocol carries argv but not environment,
// and the go command consults an inherited GOROOT before its own location:
// a caller's GOROOT naming another release (`go test` exports its own) made
// the managed driver run that release's compiler ("compile: version go1.27.5
// does not match go tool version go1.27.4"). As with the pwsh row, the pin is
// set on the process before the island snapshots its child environment.
func provisionedGo(ctx context.Context, ensure func(context.Context, string) (string, string, error)) ([]string, string, error) {
	bin, goroot, err := ensure(ctx, "")
	if err != nil {
		return nil, "", err
	}
	if goroot != "" {
		_ = os.Setenv("GOROOT", goroot)
	}
	return single(bin, "selected provisioned go "+gotoolchain.DefaultVersion, nil)
}

func provisionedCC(ctx context.Context) ([]string, string, error) {
	argv, err := zigcc.CC(ctx)
	return argv, "selected provisioned zig cc", err
}

func provisionedCXX(ctx context.Context) ([]string, string, error) {
	argv, err := zigcc.CXX(ctx)
	return argv, "selected provisioned zig c++", err
}

func provisionedPython(ctx context.Context, version string) ([]string, string, error) {
	bin, err := python.EnsureInterpreter(ctx, version)
	label := version
	if label == "" {
		label = python.DefaultPython
	}
	return single(bin, "selected provisioned CPython "+label+" (uv-managed)", err)
}

func provisionedPwsh(ctx context.Context) ([]string, string, error) {
	launch, err := pwsh.Resolve(ctx, os.Getenv("BASHY_PWSH_VERSION"))
	if err != nil {
		return nil, "", err
	}
	// ToolResolver's protocol carries argv but not environment. Set the
	// PowerShell process controls before the island snapshots its child env:
	// telemetry and update checks off, and on a host without glibc (the bashy
	// image) the private runtime library path and invariant globalization.
	for _, kv := range launch.Overrides(os.Environ()) {
		name, value, _ := strings.Cut(kv, "=")
		_ = os.Setenv(name, value)
	}
	return launch.FenceArgv(), "selected provisioned PowerShell " + pwsh.DefaultVersion + " (shared by powershell and csharp)", nil
}

func single(bin, why string, err error) ([]string, string, error) {
	if err != nil {
		return nil, "", err
	}
	return []string{bin}, why, nil
}

// islandToolResolver is polyglot.ToolResolver for bashy: the table above,
// plus "pythonX.Y" for a project-declared version (a .python-version file),
// which uv honours as a managed request. A name with no row is refused with
// the names that have one — the island then fails with that line rather
// than silently reaching for PATH.
func islandToolResolver(name string) ([]string, string, error) {
	ctx := context.Background()
	if row, ok := islandToolchains[name]; ok {
		return row(ctx)
	}
	if version, ok := strings.CutPrefix(name, "python"); ok && version != "" && version[0] >= '0' && version[0] <= '9' {
		return provisionedPython(ctx, version)
	}
	return nil, "", fmt.Errorf("bashy provisions no toolchain named %q (it provisions %s); set BASHPP_* to name a program explicitly", name, strings.Join(islandToolchainNames(), ", "))
}

func islandToolchainNames() []string {
	return append([]string{"go", "cc", "c++", "python3", "node", "bun", "typescript", "rustc", "pwsh"}, fenceTools...)
}

// installIslandToolResolver wires the table into the engine once per process.
// Off under VSC_PROFILE=cert, where the engine keeps its PATH lookup — the
// same exclusion the registered-command ring has. There is no other global
// opt-out: a program that must use a host toolchain names it with the
// matching BASHPP_* variable, visibly and per tool.
func installIslandToolResolver() {
	if certProfile() {
		return
	}
	configureRustProvisionerEnvironment()
	polyglot.ToolResolver = islandToolResolver
}

// configureRustProvisionerEnvironment gives Cargo the native spellings of
// Bashy's owned registry and rustup roots. The shell intentionally exposes
// HOME as an MSYS path on Windows; Cargo appends .cargo using native path
// rules, producing a mixed /c/Users/...\\.cargo source path and panicking
// while resolving dependencies. The provisioner owns these two roots, so set
// them before island planning snapshots its child environment.
func configureRustProvisionerEnvironment() {
	if runtime.GOOS != "windows" {
		return
	}
	cache, err := binmgr.CacheDir()
	if err != nil {
		return
	}
	cargoHome, rustupHome := rustProvisionerHomesMode(cache, true)
	_ = os.Setenv("CARGO_HOME", cargoHome)
	_ = os.Setenv("RUSTUP_HOME", rustupHome)
}

// rustProvisionerHomesMode is split from the process mutation so the Windows
// MSYS-to-native boundary is covered on every host. binmgr.CacheDir normally
// comes from os.UserCacheDir, but BASHY_BIN_CACHE may itself be shell-spelled.
func rustProvisionerHomesMode(cache string, windows bool) (cargoHome, rustupHome string) {
	if !windows {
		root := filepath.Join(filepath.Dir(cache), "rust")
		return filepath.Join(root, "cargo"), filepath.Join(root, "rustup")
	}
	cache = pathconv.ToOSMode("", cache, true)
	cache = strings.TrimRight(cache, `\\/`)
	if i := strings.LastIndexAny(cache, `\\/`); i >= 0 {
		cache = cache[:i]
	}
	root := cache + `\rust`
	return root + `\cargo`, root + `\rustup`
}
