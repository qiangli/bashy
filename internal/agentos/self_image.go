// Copyright (c) 2025 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"errors"
	"fmt"
	"github.com/qiangli/yoke/external/pwsh"
	"github.com/qiangli/yoke/external/python"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/bashsharp/bashsharp/cli"
	"github.com/qiangli/yoke/pkg/artifact"
	"github.com/qiangli/yoke/pkg/binmgr"
)

// `bashy self image` — the offline bashy image, from the release download alone.
//
// The release ships the static `bashy_scratch` linux artifact
// (bashy-scratch-linux-{amd64,arm64}, in checksums.txt). This verb fetches the
// one matching the running version through the same checksum→cache path as
// `self fetch`, writes a FROM-scratch Containerfile around it, and builds
// through `bashy podman` — the engine bashy provisions for itself
// (engines_podman.go). No source checkout, no git, no go, no host engine.
//
//	bashy self image
//	bashy podman run --rm --network=none -v "$PWD:/work" -w /work localhost/bashy:<ver>-linux-<arch> --bashsharp ./script.bsh
//
// Overrides: --version (release tag; default the running version, then its
// -dev prerelease), --arch, --tag, BASHY_SCRATCH_BIN (a local artifact, the
// repo/CI form — `dag build-image`), BASHY_OCI (another engine command).

const scratchAssetPrefix = "bashy-scratch-linux-"

func selfImageCmd() *cobra.Command {
	var version, arch, tag, engine string
	var with []string
	cmd := &cobra.Command{
		Use:   "image",
		Short: "Build the offline FROM-scratch image of a released bashy through bashy podman",
		Long: `bashy self image fetches the static linux artifact of a bashy release
(bashy-scratch-linux-<arch>, checksum-verified into bashy's cache), wraps it in a
FROM-scratch Containerfile and builds localhost/bashy:<version>-linux-<arch>
through bashy's own podman. Run your script offline with:

  bashy podman run --rm --network=none -v "$PWD:/work" -w /work localhost/bashy:<version>-linux-<arch> --bashsharp ./script.bsh

BASHY_SCRATCH_BIN=<path> builds from a local artifact instead of fetching one
(what the repo's dag build-image target does); BASHY_OCI overrides the engine.

--with python,go,pwsh preloads toolchains into their own layer by running
bashy's own provisioning at build time (python: musl's loader, uv and CPython
` + python.DefaultPython + `; go: the Go toolchain; pwsh: PowerShell ` + pwsh.DefaultVersion + ` for the
powershell and csharp fences, with musl's loader and its runtime libraries), so
Bash# fences run offline and without a first-use download. The lean image (no --with) fetches them on
demand instead.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return buildSelfImage(cmd.Context(), cmd.OutOrStdout(), cmd.ErrOrStderr(), version, arch, tag, engine, with)
		},
	}
	cmd.Flags().StringVar(&version, "version", envOr("BASHY_SELF_VERSION", ""), "release tag of the artifact (default: the running version)")
	cmd.Flags().StringVar(&arch, "arch", defaultImageArch(), "image architecture: amd64 or arm64")
	cmd.Flags().StringVar(&tag, "tag", "", "image tag (default localhost/bashy:<version>-linux-<arch>)")
	cmd.Flags().StringVar(&engine, "engine", envOr("BASHY_OCI", ""), "engine command (default: this bashy's podman)")
	cmd.Flags().StringSliceVar(&with, "with", nil, "preload toolchains into the image: go, pwsh, python")
	return cmd
}

// defaultImageArch is the host's arch (the one podman runs natively, including
// inside the macOS/Windows machine); anything else is emulated or refused.
func defaultImageArch() string {
	switch runtime.GOARCH {
	case "arm64":
		return "arm64"
	default:
		return "amd64"
	}
}

func buildSelfImage(ctx context.Context, stdout, stderr io.Writer, version, arch, tag, engine string, with []string) error {
	if arch != "amd64" && arch != "arm64" {
		return fmt.Errorf("self image: --arch must be amd64 or arm64, got %q", arch)
	}
	preload, err := preloadSteps(with)
	if err != nil {
		return err
	}
	sealed := artifact.IsSealed("")
	if sealed && len(with) > 0 {
		prof, pErr := resolveEffectiveOCIProfile("", "")
		if pErr != nil {
			return pErr
		}
		for _, w := range normalizedWith(with) {
			if err := artifact.CheckSandboxPackAllowed(prof, true, w); err != nil {
				return err
			}
		}
	}
	scratchBin, version, err := scratchArtifact(ctx, stderr, version, arch)
	if err != nil {
		return err
	}
	if tag == "" {
		tag = selfImageTag(version, arch, with)
	}
	ctxDir, err := os.MkdirTemp("", "bashy-image-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(ctxDir)
	if err := copyFileMode(scratchBin, filepath.Join(ctxDir, "bashy"), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(ctxDir, "tmp", "bashy"), 0o1777); err != nil {
		return err
	}
	if err := writeScratchEtc(filepath.Join(ctxDir, "etc")); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(ctxDir, "Containerfile"), []byte(scratchContainerfile(version)+preload), 0o644); err != nil {
		return err
	}
	argv, err := engineArgv(engine)
	if err != nil {
		return err
	}
	baseArgv := slices.Clone(argv)
	if sealed {
		argv = append(argv, "build", "--pull=never", "--network=none", "--platform", "linux/"+arch, "-t", tag, ctxDir)
	} else {
		argv = append(argv, "build", "--platform", "linux/"+arch, "-t", tag, ctxDir)
	}
	fmt.Fprintf(stderr, "bashy self image: building %s from %s\n", tag, filepath.Base(scratchBin))
	c := exec.CommandContext(ctx, argv[0], argv[1:]...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, stderr, stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("self image: %s build failed: %w", filepath.Base(argv[0]), err)
	}
	fmt.Fprintln(stdout, tag)
	fmt.Fprintf(stderr, "run a script offline:\n  %s run --rm --network=none -v \"$PWD:/work\" -w /work %s --bashsharp ./script.bsh\n",
		strings.Join(engineDisplay(baseArgv), " "), tag)
	return nil
}

// scratchContainerfile is the whole image: one static binary, a writable /tmp,
// a two-line account database in /etc, /work for the user's mount. HOME is a dir OF its own under /tmp, not /tmp
// itself: Stage 0 output canonicalization rewrites the home prefix to `$HOME`
// on model-visible sinks (output_reduce.go), and an agent reads a container's
// stdout through a pipe — with HOME=/tmp every /tmp path a script printed
// would come out as $HOME.
// Telemetry off — there is nowhere to send it from --network=none.
func scratchContainerfile(version string) string {
	return "FROM scratch\n" +
		"COPY bashy /bashy\n" +
		"COPY tmp /tmp\n" +
		"COPY etc /etc\n" +
		"ENV HOME=/tmp/bashy PATH=/ OTEL_TRACES_EXPORTER=none BASHY_TELEMETRY_QUIET=1\n" +
		"WORKDIR /work\n" +
		"LABEL org.opencontainers.image.title=\"bashy\" org.opencontainers.image.version=\"" + version + "\" org.opencontainers.image.source=\"https://github.com/" + bashyReleaseRepo + "\"\n" +
		"ENTRYPOINT [\"/bashy\"]\n"
}

// scratchPasswd and scratchGroup are the image's account database: root and
// nobody, nothing else. Programs bashy runs as separate processes look their
// own user up through libc, and a missing /etc/passwd is an error rather than
// "no such user" there: PowerShell (musl getpwuid_r, ENOENT) refuses to start
// without it. Root's home is HOME's.
const (
	scratchPasswd = "root:x:0:0:root:/tmp/bashy:/bashy\nnobody:x:65534:65534:nobody:/nonexistent:/bashy\n"
	scratchGroup  = "root:x:0:\nnobody:x:65534:\n"
)

func writeScratchEtc(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "passwd"), []byte(scratchPasswd), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "group"), []byte(scratchGroup), 0o644)
}

// scratchArtifact returns the static linux artifact to put in the image and
// the version it belongs to: $BASHY_SCRATCH_BIN when set (local build), else
// the release asset for version (default: the running version, falling back
// to its -dev prerelease while a release is still on its candidate tag).
func scratchArtifact(ctx context.Context, stderr io.Writer, version, arch string) (string, string, error) {
	if local := strings.TrimSpace(os.Getenv("BASHY_SCRATCH_BIN")); local != "" {
		// A linux binary bound for the image, never run here: on Windows it
		// has no execute bit to check, so it only has to be a file.
		if info, err := os.Stat(local); err != nil || !info.Mode().IsRegular() {
			return "", "", fmt.Errorf("self image: BASHY_SCRATCH_BIN=%s is not a file", local)
		}
		if version == "" {
			version = firstNonEmpty(cli.BashyVersion(), "dev")
		}
		return local, version, nil
	}
	candidates := []string{version}
	if version == "" {
		v := cli.BashyVersion()
		if v == "" {
			return "", "", fmt.Errorf("self image: this bashy has no release version stamp; pass --version or BASHY_SCRATCH_BIN")
		}
		candidates = []string{v, v + "-dev"}
	}
	scratchName := "bashy-scratch-" + arch
	sealed := artifact.IsSealed("")
	if sealed {
		if cacheRoot, cErr := binmgr.CacheDir(); cErr == nil {
			for _, v := range candidates {
				if v == "" || v == "latest" {
					continue
				}
				cached := filepath.Join(cacheRoot, scratchName, v, binmgr.BinaryName(scratchName))
				if info, sErr := os.Stat(cached); sErr == nil && info.Mode().IsRegular() {
					return cached, v, nil
				}
			}
		}
	}
	var lastErr error
	for _, v := range candidates {
		tool, err := binmgr.ResolveGitHub(ctx, binmgr.GitHubSpec{
			Name:    scratchName,
			Repo:    bashyReleaseRepo,
			Version: v,
			AssetMatch: func(name, _, _ string) bool {
				return strings.EqualFold(name, scratchAssetPrefix+arch)
			},
		})
		if err != nil {
			lastErr = err
			continue
		}
		fmt.Fprintf(stderr, "bashy self image: artifact %s@%s\n", scratchAssetPrefix+arch, tool.Version)
		p, err := binmgr.Ensure(ctx, tool)
		if err != nil {
			if sealed && !errors.Is(err, artifact.ErrSealedNetworkDenied) {
				return "", "", fmt.Errorf("%w: %v", artifact.ErrSealedNetworkDenied, err)
			}
			return "", "", err
		}
		return p, tool.Version, nil
	}
	if sealed && lastErr != nil && !errors.Is(lastErr, artifact.ErrSealedNetworkDenied) {
		return "", "", fmt.Errorf("%w: self image: no %s%s asset for %s: %v", artifact.ErrSealedNetworkDenied, scratchAssetPrefix, arch, strings.Join(candidates, " / "), lastErr)
	}
	return "", "", fmt.Errorf("self image: no %s%s asset for %s: %w", scratchAssetPrefix, arch, strings.Join(candidates, " / "), lastErr)
}

// engineArgv is the build engine: BASHY_OCI/--engine split into words, else
// this very executable + "podman" (never a stale bashy elsewhere on PATH).
func engineArgv(engine string) ([]string, error) {
	if f := strings.Fields(engine); len(f) > 0 {
		return f, nil
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return []string{self, "podman"}, nil
}

// engineDisplay shortens the self-exec argv for the printed one-liner.
func engineDisplay(argv []string) []string {
	if len(argv) == 2 && argv[1] == "podman" {
		return []string{"bashy", "podman"}
	}
	return argv
}

func copyFileMode(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// preloadToolchains maps a --with name to the build step that provisions it,
// in exec form (the image has no /bin/sh). Each step is bashy's own
// provisioning — the same code a fence triggers on first use — so the variant
// holds exactly what the lean image would fetch. The toolchains live under
// /opt/bashy, outside /tmp, so a --read-only --tmpfs /tmp run still sees them.
var preloadToolchains = map[string]string{
	"python": `RUN ["/bashy", "uv", "python", "install", "` + python.DefaultPython + `"]`,
	"go":     `RUN ["/bashy", "go", "version"]`,
	// pwsh: the PowerShell runtime both the powershell and csharp fences use,
	// with musl's loader and the runtime libraries it needs (yoke
	// external/pwsh/musl.go). Starting it once also proves it runs.
	"pwsh": `RUN ["/bashy", "pwsh", "-NonInteractive", "-Command", "$PSVersionTable.PSVersion.ToString()"]`,
}

// selfImageTag is the default tag of `bashy self image`:
// localhost/bashy:<version>-linux-<arch>[-with-<toolchains>].
func selfImageTag(version, arch string, with []string) string {
	tag := "localhost/bashy:" + strings.TrimPrefix(version, "v") + "-linux-" + arch
	if len(with) > 0 {
		tag += "-with-" + strings.Join(normalizedWith(with), "-")
	}
	return tag
}

func normalizedWith(with []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, w := range with {
		w = strings.ToLower(strings.TrimSpace(w))
		if w != "" && !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	sort.Strings(out)
	return out
}

// preloadSteps is the Containerfile tail for --with: the cache locations the
// provisioners honour, then one RUN per toolchain.
func preloadSteps(with []string) (string, error) {
	names := normalizedWith(with)
	if len(names) == 0 {
		return "", nil
	}
	var b strings.Builder
	b.WriteString("ENV BASHY_BIN_CACHE=/opt/bashy/bin UV_PYTHON_INSTALL_DIR=/opt/bashy/python UV_PYTHON_PREFERENCE=only-managed\n")
	for _, name := range names {
		step, ok := preloadToolchains[name]
		if !ok {
			return "", fmt.Errorf("self image: --with %s is not supported (supported: go, pwsh, python)", name)
		}
		b.WriteString(step + "\n")
	}
	return b.String(), nil
}
