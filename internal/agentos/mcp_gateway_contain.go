package agentos

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/qiangli/coreutils/tool"
	"github.com/qiangli/yoke/external/gotoolchain"
	"github.com/qiangli/yoke/external/node"
	"github.com/qiangli/yoke/external/python"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/binmgr"
)

// Toolchain front doors can also be atlas verbs. Always classify them as exec.
func (p *gatewayPlan) external(name string) bool {
	switch name {
	case "go", "cargo", "rustc", "python", "python3", "node", "npm", "npx", "make", "cmake", "cc", "clang", "gcc", "g++", "c++", "uv", "pip", "pip3", "zig", "bun", "yarn", "pnpm":
		return true
	}
	// Preserve the established front doors. Other installed host programs
	// can use this path only under a literal executable name.
	if name == "" || name == "bashy" || strings.HasPrefix(name, "-") || strings.ContainsAny(name, "/\\:*?[]\x00") || tool.Lookup(name) != nil || p.registered(name) != nil || mcpBoundedTool(name, true) {
		return false
	}
	if gatewayVerb(name) {
		return false
	}
	_, err := gatewayExecutable(name)
	return err == nil
}

const gatewaySystemPath = "/opt/homebrew/bin:/usr/local/bin:/usr/local/go/bin:/usr/bin:/bin"

// A versioned installation includes the runtime libraries as well as bin/.
type gatewayProgram struct{ path, bin, root string }

func gatewayExecutable(name string) (gatewayProgram, error) {
	var candidates []gatewayProgram
	tree := func(pattern string) {
		roots, _ := filepath.Glob(pattern)
		for _, root := range roots {
			bin := filepath.Join(root, "bin")
			candidates = append(candidates, gatewayProgram{filepath.Join(bin, name), bin, root})
		}
	}
	cache, err := binmgr.CacheDir()
	if err == nil && filepath.IsAbs(cache) {
		switch name {
		case "go":
			tree(filepath.Join(cache, "go", gotoolchain.DefaultVersion, "go"))
		case "node", "npm", "npx":
			tree(filepath.Join(cache, "node", node.DefaultVersion, "node-v"+node.DefaultVersion+"-"+runtime.GOOS+"-*"))
		case "rustc", "cargo":
			tree(filepath.Join(filepath.Dir(cache), "rust", "rustup", "toolchains", "stable-*"))
		case "python", "python3":
			home, _ := os.UserHomeDir()
			base := os.Getenv("UV_PYTHON_INSTALL_DIR")
			if base == "" {
				base = filepath.Join(home, ".local", "share", "uv", "python")
			}
			tree(filepath.Join(base, "cpython-"+python.DefaultPython+"-*"))
		}
	}
	candidates = append(candidates, gatewayProgram{path: binmgr.CachedBinary(name)})
	names := []string{name}
	if name == "python" {
		names = append(names, "python3")
	}
	for _, n := range names {
		for _, dir := range filepath.SplitList(gatewaySystemPath) {
			candidates = append(candidates, gatewayProgram{path: filepath.Join(dir, n)})
		}
	}
	for _, program := range candidates {
		if !filepath.IsAbs(program.path) {
			continue
		}
		real, err := filepath.EvalSymlinks(program.path)
		if err != nil {
			continue
		}
		if st, err := os.Stat(real); err != nil || !st.Mode().IsRegular() || st.Mode()&0111 == 0 {
			continue
		}
		program.path = real
		if program.bin == "" {
			program.bin = filepath.Dir(real)
		}
		if program.root == "" {
			program.root = real
		}
		return program, nil
	}
	return gatewayProgram{}, fmt.Errorf("gateway tool %q is unavailable; provision the toolchain at the machine", name)
}

func (p *gatewayPlan) runContained(ctx context.Context, in yokemcp.RunToolInput) (string, string, int) {
	dir, err := p.table.Workspace(in.Dir)
	if err != nil {
		return "", err.Error(), 126
	}
	provider := containNative
	if runtime.GOOS == "linux" {
		provider = containImageP
	}
	if _, err := confineBackend(provider); err != nil {
		return "", err.Error() + "; run on a host with file confinement", 125
	}
	program, err := gatewayExecutable(in.Name)
	if err != nil {
		return "", err.Error(), 127
	}
	args := []string{"contain", "--provider", provider, "--net", "deny", "--dir", dir}
	env := []string{"BASHY_GATEWAY_WORKDIR=" + dir, "BASHY_OFFLINE=1", "PATH=" + program.bin + string(os.PathListSeparator) + gatewaySystemPath}
	home, _ := os.UserHomeDir()
	env = append(env, "HOME="+home)
	cache, _ := os.UserCacheDir()
	mod := filepath.Join(home, "go", "pkg", "mod")
	if paths := filepath.SplitList(os.Getenv("GOPATH")); len(paths) > 0 {
		mod = filepath.Join(paths[0], "pkg", "mod")
	}
	cargo := os.Getenv("CARGO_HOME")
	if cargo == "" {
		cargo = filepath.Join(home, ".cargo")
	}
	for _, item := range []struct{ key, path string }{
		{"GOMODCACHE", mod},
		{"npm_config_cache", filepath.Join(home, ".npm")},
		{"PIP_CACHE_DIR", filepath.Join(cache, "pip")},
		{"UV_CACHE_DIR", filepath.Join(cache, "uv")},
		{"", filepath.Join(cargo, "registry")},
		{"", filepath.Join(cargo, "git")},
	} {
		path := item.path
		if v := os.Getenv(item.key); item.key != "" && v != "" {
			path = v
		}
		if !filepath.IsAbs(path) {
			continue
		}
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			continue
		}
		if gatewayPathContains(dir, real) || gatewayPathContains(real, dir) {
			return "", "package cache overlaps writable workspace; select a separate cache directory", 126
		}
		args = append(args, "--ro", real)
		if item.key != "" {
			args = append(args, "--env", item.key)
			env = append(env, item.key+"="+real)
		}
	}
	if cargo != "" {
		args = append(args, "--env", "CARGO_HOME")
		env = append(env, "CARGO_HOME="+cargo)
	}
	args = append(args, "--ro", program.root)
	if runtime.GOOS == "linux" {
		// Require a prepared image; contain's automatic image build could fetch dependencies.
		image, _ := containImage([]string{program.path})
		env = append(env, "BASHY_CONTAIN_IMAGE="+image)
	}
	for _, kv := range []string{"GOPROXY=off", "GOTOOLCHAIN=local", "npm_config_offline=true", "PIP_NO_INDEX=1", "CARGO_NET_OFFLINE=true", "UV_OFFLINE=1"} {
		key, _, _ := strings.Cut(kv, "=")
		args = append(args, "--env", key)
		env = append(env, kv)
	}
	args = append(args, "--", program.path)
	args = append(args, in.Args...)
	cmd := exec.CommandContext(ctx, bashySelfPath(), args...)
	var stdout, stderr bytes.Buffer
	cmd.Env = env
	cmd.Stdin = strings.NewReader(in.Stdin)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	exit := 0
	if err := cmd.Run(); err != nil {
		if cmd.ProcessState == nil {
			return "", err.Error() + "; verify bashy contain at the machine", 125
		}
		exit = cmd.ProcessState.ExitCode()
	}
	return stdout.String(), stderr.String(), exit
}

// Compare directory identities so differently cased paths on macOS agree.
func gatewayPathContains(root, path string) bool {
	st, err := os.Stat(root)
	if err != nil {
		return true
	}
	for {
		ancestor, err := os.Stat(path)
		if err != nil || os.SameFile(ancestor, st) {
			return true
		}
		parent := filepath.Dir(path)
		if parent == path {
			return false
		}
		path = parent
	}
}

func gatewayNeedsNetwork(out yokemcp.RunToolOutput) bool {
	if out.ExitCode == 0 {
		return false
	}
	msg := strings.ToLower(out.Stderr + "\n" + out.Stdout)
	if strings.Contains(msg, "go: downloading ") && strings.Contains(msg, "/cache/download/") {
		return true
	}
	for _, s := range []string{"module lookup disabled by goproxy=off", "enotcached", "offline mode", "--offline", "network is unreachable", "network access is disabled", "no matching distribution found", "dial tcp", "could not resolve host"} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}
