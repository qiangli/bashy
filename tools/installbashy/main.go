// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

// Command installbashy installs a freshly built bash/bashy pair without leaving
// an older bashy earlier on PATH. It exists because `go install` always writes
// GOBIN even when `command -v bashy` resolves somewhere else; that split let a
// stale release silently shadow a current developer build.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/qiangli/bashy/internal/installpair"
)

// requiredAgentOSVerbs are the VISIBLE verbs an installable bashy must list —
// a slice of the 1.0.0 core. Nouns are singular (agent/model/skill/tool);
// their plurals are hidden aliases, and the curated experimental verbs
// (judge, …) are hidden by maturity, so both are absent from `commands --json`
// by design and are probed for dispatch below instead.
var requiredAgentOSVerbs = []string{
	"agent",
	"chat",
	"commands",
	"dag",
	"kb",
	"meet",
	"model",
	"skill",
	"sprint",
	"tool",
	"weave",
}

type commandRunner func(exe string, args ...string) ([]byte, error)

func main() {
	var bashSource, bashySource, installDir, manDir, shManDir, coreutilsManDir string
	flag.StringVar(&bashSource, "bash", filepath.Join("bin", executableName("bash")), "freshly built bash binary")
	flag.StringVar(&bashySource, "bashy", filepath.Join("bin", executableName("bashy")), "freshly built bashy binary")
	flag.StringVar(&installDir, "dir", defaultInstallDir(), "installation directory (default: $DHNT_BIN_DIR or ~/.local/bin)")
	flag.StringVar(&manDir, "man-dir", strings.TrimSpace(os.Getenv("DHNT_MAN_DIR")), "manual section-1 directory (default: the installation prefix's share/man/man1)")
	flag.StringVar(&shManDir, "sh-man-dir", filepath.Join("..", "bash", "docs", "man", "man1"), "shell manual-page source directory (the github.com/qiangli/bash engine fork)")
	flag.StringVar(&coreutilsManDir, "coreutils-man-dir", filepath.Join("..", "coreutils", "docs", "man", "man1"), "coreutils manual-page source directory")
	flag.Parse()

	dir, err := filepath.Abs(installDir)
	if err != nil {
		fatal(err)
	}
	bashyTarget := filepath.Join(dir, executableName("bashy"))
	bashTarget := filepath.Join(dir, executableName("bash"))
	if manDir == "" {
		manDir = defaultManDir(dir)
	}
	manDir, err = filepath.Abs(manDir)
	if err != nil {
		fatal(err)
	}

	if err := verifyBashySurface(bashySource, runCommand); err != nil {
		fatal(fmt.Errorf("refusing to install incomplete bashy: %w", err))
	}
	if err := installpair.RefuseCompanion(bashySource); err != nil {
		fatal(err)
	}
	if err := installpair.VerifyOptional(bashSource, installpair.Runner(runCommand)); err != nil {
		fatal(fmt.Errorf("refusing invalid bash launcher/payload pair: %w", err))
	}
	if err := installBash(bashSource, bashTarget); err != nil {
		fatal(fmt.Errorf("install bash: %w", err))
	}
	if err := installExecutable(bashySource, bashyTarget); err != nil {
		fatal(fmt.Errorf("install bashy: %w", err))
	}
	if err := verifyBashySurface(bashyTarget, runCommand); err != nil {
		fatal(fmt.Errorf("installed bashy failed verification: %w", err))
	}
	if err := os.Remove(bashyTarget + ".real"); err != nil && !errors.Is(err, os.ErrNotExist) {
		fatal(fmt.Errorf("remove obsolete Bashy companion: %w", err))
	}
	refreshSourcePin(bashyTarget, runCommand, os.Stdout)
	manualSourceDirs, err := resolveManualSourceDirs(shManDir, coreutilsManDir, downloadModuleDir)
	if err != nil {
		fatal(fmt.Errorf("resolve manual sources: %w", err))
	}
	if err := installManualPages(manualSourceDirs, manDir); err != nil {
		fatal(fmt.Errorf("install manual pages: %w", err))
	}

	fmt.Printf("installed %s and %s (dhnt user bin); POSIX manuals in %s\n", bashTarget, bashyTarget, manDir)
}

// refreshSourcePin has the bashy that was just installed move the source
// checkout in the bashy home to its own commit, as `bashy self install` does.
// Without it the checkout stays where the previous bashy left it, and the
// commands built from that source (sprint and the other adapters) keep the
// previous behaviour. It never fails the install: the installed bashy says
// why it did not move and what to run.
func refreshSourcePin(bashy string, run commandRunner, out io.Writer) {
	text, err := run(bashy, "self", "refresh-src")
	if msg := strings.TrimSpace(string(text)); msg != "" {
		fmt.Fprintln(out, msg)
	}
	if err != nil {
		fmt.Fprintf(out, "source pin: not refreshed (%v); later: %s self refresh-src\n", err, bashy)
	}
}

// installBash accepts previously verified legacy pairs. Retire their payload
// only after the one-file replacement has successfully been installed.
func installBash(src, dst string) error {
	_, err := os.Stat(src + ".real")
	legacy := err == nil
	if legacy {
		if err := installExecutable(src+".real", dst+".real"); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := installExecutable(src, dst); err != nil {
		return err
	}
	if !legacy {
		if err := os.Remove(dst + ".real"); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func executableName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

func defaultInstallDir() string {
	if dir := strings.TrimSpace(os.Getenv("DHNT_BIN_DIR")); dir != "" {
		return dir
	}
	// Compatibility for callers that already supplied the bashy-specific name.
	if dir := strings.TrimSpace(os.Getenv("BASHY_INSTALL_DIR")); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".", ".local", "bin")
	}
	return filepath.Join(home, ".local", "bin")
}

func defaultManDir(binDir string) string {
	return filepath.Join(filepath.Dir(filepath.Clean(binDir)), "share", "man", "man1")
}

var requiredManualPages = []string{
	"alias.1", "bg.1", "cd.1", "command.1", "fc.1", "fg.1", "getopts.1",
	"jobs.1", "unalias.1", "bashy-builtins.1", "mail.1", "mailx.1", "talk.1",
}

const manualPageDir = "docs/man/man1"

type moduleDownloader func(module string) (string, error)

// resolveManualSourceDirs retains the live sibling directories in the dhnt
// umbrella. A standalone checkout has no siblings, so it instead obtains the
// exact versions pinned by this checkout's go.mod from the module cache.
func resolveManualSourceDirs(shDir, coreutilsDir string, download moduleDownloader) ([]string, error) {
	shSource, err := resolveManualSourceDir(shDir, "github.com/qiangli/bash", download)
	if err != nil {
		return nil, err
	}
	coreutilsSource, err := resolveManualSourceDir(coreutilsDir, "github.com/qiangli/coreutils", download)
	if err != nil {
		return nil, err
	}
	return []string{shSource, coreutilsSource}, nil
}

func resolveManualSourceDir(siblingDir, module string, download moduleDownloader) (string, error) {
	if _, err := os.Stat(siblingDir); err == nil {
		return siblingDir, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("inspect sibling manual source %s: %w", siblingDir, err)
	}
	moduleDir, err := download(module)
	if err != nil {
		return "", err
	}
	return filepath.Join(moduleDir, filepath.FromSlash(manualPageDir)), nil
}

func downloadModuleDir(module string) (string, error) {
	cmd := exec.Command("go", "mod", "download", "-json", module)
	cmd.Env = append(os.Environ(), "GOWORK=off")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("download %s: %w: %s", module, err, strings.TrimSpace(string(out)))
	}
	var result struct {
		Dir string
	}
	if err := json.Unmarshal(out, &result); err != nil {
		return "", fmt.Errorf("decode go mod download %s: %w", module, err)
	}
	if result.Dir == "" {
		return "", fmt.Errorf("go mod download %s returned no module directory", module)
	}
	return result.Dir, nil
}

// installManualPages copies the product-owned section-1 manuals into the
// ordinary man hierarchy.  Pages stay in the repositories that implement the
// documented commands; this installer is only the Bashy distribution seam.
func installManualPages(sourceDirs []string, dstDir string) error {
	byName := make(map[string]string)
	for _, dir := range sourceDirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return fmt.Errorf("read manual source %s: %w", dir, err)
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || filepath.Ext(name) != ".1" {
				continue
			}
			if prior := byName[name]; prior != "" {
				return fmt.Errorf("manual %s is owned by both %s and %s", name, prior, dir)
			}
			byName[name] = filepath.Join(dir, name)
		}
	}
	for _, name := range requiredManualPages {
		if byName[name] == "" {
			return fmt.Errorf("required manual page is absent: %s", name)
		}
	}
	for name, src := range byName {
		if err := installRegularFile(src, filepath.Join(dstDir, name), 0o644); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

func runCommand(exe string, args ...string) ([]byte, error) {
	cmd := exec.Command(exe, args...)
	cmd.Env = append(os.Environ(), "BASHY_AGENTIC=1")
	// Keep stderr separate: telemetry diagnostics are legitimate stderr and
	// must not corrupt JSON emitted on stdout by `commands --json`.
	return cmd.Output()
}

func verifyBashySurface(exe string, run commandRunner) error {
	out, err := run(exe, "-c", "-l", "echo ok")
	if err != nil || !strings.Contains(string(out), "ok") {
		return fmt.Errorf("-c -l shell probe failed: %v: %s", err, strings.TrimSpace(string(out)))
	}

	out, err = run(exe, "commands", "--json")
	if err != nil {
		return fmt.Errorf("commands probe failed: %v: %s", err, strings.TrimSpace(string(out)))
	}
	var surface struct {
		Verbs []string `json:"verbs"`
	}
	if err := json.Unmarshal(out, &surface); err != nil {
		return fmt.Errorf("decode commands surface: %w", err)
	}
	have := make(map[string]bool, len(surface.Verbs))
	for _, verb := range surface.Verbs {
		have[verb] = true
	}
	var missing []string
	for _, verb := range requiredAgentOSVerbs {
		if !have[verb] {
			missing = append(missing, verb)
		}
	}
	if len(missing) != 0 {
		return fmt.Errorf("AgentOS command surface is missing: %s", strings.Join(missing, ", "))
	}

	// `agents` is the hidden plural alias of `agent`: an atlas alias row is
	// metadata, only a dispatch arm makes the spelling work, so the alias is
	// probed too — an installed bashy on which `bashy agents` fell through to
	// the shell would break every existing caller at once. `judge` is a
	// curated-hidden (experimental) verb: hidden from the listing, and this
	// probe is the proof that hidden never meant removed.
	for _, verb := range []string{"judge", "agent", "agents"} {
		out, err = run(exe, verb, "--help")
		if err != nil {
			return fmt.Errorf("%s dispatch probe failed: %v: %s", verb, err, strings.TrimSpace(string(out)))
		}
		if strings.Contains(strings.ToLower(string(out)), "command not found") {
			return fmt.Errorf("%s fell through to the shell: %s", verb, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

func installExecutable(src, dst string) error {
	return installRegularFile(src, dst, 0o755)
}

func installRegularFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", src)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, mode); err != nil {
		return err
	}
	if err := os.Rename(tmpName, dst); err == nil {
		return nil
	} else if runtime.GOOS != "windows" {
		return err
	}
	// Windows cannot rename over an existing file. This path is used only when
	// the destination isn't the currently running executable; Windows locks a
	// running image and will correctly reject its replacement.
	if err := os.Remove(dst); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(tmpName, dst)
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "installbashy:", err)
	os.Exit(1)
}
