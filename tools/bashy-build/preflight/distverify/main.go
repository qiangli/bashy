// Command distverify runs Go's module-cache verification while allowing the
// two generated runner files that dist deliberately isolates from the shared
// yoke module directory.
package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/mod/sumdb/dirhash"
)

const yokeModule = "github.com/qiangli/yoke"

var runnerFiles = map[string]bool{
	"external/ollama/runner_embed/ycode-runner.gz":            true,
	"external/ollama/runner_embed/ycode-runner.sigstore.json": true,
}

func normalizedYokeHash(module, version, directory string) (string, error) {
	prefix := module + "@" + version + "/"
	var files []string
	err := filepath.WalkDir(directory, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(directory, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if runnerFiles[rel] {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("unexpected module cache entry: %s", path)
		}
		files = append(files, prefix+rel)
		return nil
	})
	if err != nil {
		return "", err
	}
	return dirhash.Hash1(files, func(name string) (io.ReadCloser, error) {
		if !strings.HasPrefix(name, prefix) {
			return nil, fmt.Errorf("unexpected module hash path: %s", name)
		}
		return os.Open(filepath.Join(directory, filepath.FromSlash(strings.TrimPrefix(name, prefix))))
	})
}

func commandOutput(command *exec.Cmd, stderr io.Writer) (string, error) {
	var stdout strings.Builder
	command.Stdout = &stdout
	command.Stderr = stderr
	err := command.Run()
	return stdout.String(), err
}

func exitCode(err error) int {
	if status, ok := err.(*exec.ExitError); ok {
		return status.ExitCode()
	}
	return 1
}

func verify(goBinary, bashySource, moduleDir string) int {
	command := exec.Command(goBinary, "mod", "verify")
	command.Dir = moduleDir
	rawOutput, err := command.CombinedOutput()
	output := string(rawOutput)
	if err == nil {
		fmt.Print(output)
		return 0
	}
	status := exitCode(err)

	pin := exec.Command(goBinary, "-C", bashySource, "list", "-mod=readonly", "-m", "-f", "{{.Version}}\n{{.Dir}}", yokeModule)
	pinOutput, pinErr := commandOutput(pin, io.Discard)
	lines := strings.Split(strings.TrimSpace(pinOutput), "\n")
	if pinErr != nil || len(lines) != 2 {
		fmt.Print(output)
		return status
	}
	version, location := lines[0], lines[1]
	changed := fmt.Sprintf("%s %s: dir has been modified (%s)", yokeModule, version, location)
	messages := strings.Split(strings.TrimRight(output, "\n"), "\n")
	if !contains(messages, changed) {
		fmt.Print(output)
		return status
	}

	cache := os.Getenv("GOMODCACHE")
	wantLocation := filepath.Join(cache, filepath.FromSlash(yokeModule+"@"+version))
	if cache == "" || filepath.Clean(location) != filepath.Clean(wantLocation) {
		fmt.Print(output)
		return status
	}
	expectedBytes, readErr := os.ReadFile(filepath.Join(cache, "cache", "download", filepath.FromSlash(yokeModule), "@v", version+".ziphash"))
	actual, hashErr := normalizedYokeHash(yokeModule, version, location)
	if readErr != nil || hashErr != nil || actual != strings.TrimSpace(string(expectedBytes)) {
		fmt.Print(output)
		return status
	}

	remaining := make([]string, 0, len(messages)-1)
	for _, message := range messages {
		if message != changed {
			remaining = append(remaining, message)
		}
	}
	if len(remaining) == 0 {
		fmt.Println("all modules verified (excluding generated yoke runner files)")
		return 0
	}
	fmt.Println(strings.Join(remaining, "\n"))
	return status
}

func contains(lines []string, want string) bool {
	for _, line := range lines {
		if line == want {
			return true
		}
	}
	return false
}

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: distverify GO BASHY_SOURCE MODULE_DIR")
		os.Exit(2)
	}
	os.Exit(verify(os.Args[1], os.Args[2], os.Args[3]))
}
