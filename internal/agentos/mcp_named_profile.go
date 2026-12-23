// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// A trusted launcher selects an immutable list. Never register general shell,
// registry, or gateway tools on this server, even for an empty profile.
var profileName = regexp.MustCompile("^[a-z][a-z0-9_-]{0,63}$")

var profileDescriptions = map[string]string{
	"ls":         "List child names in a workspace directory. Default is the current directory.",
	"cd":         "Change the current directory of this session. Supply a relative path.",
	"pwd":        "Return the current directory relative to the workspace.",
	"cat":        "Read a regular text file of at most 64 KiB.",
	"write_file": "Create a new text file of at most 64 KiB. Existing files are never replaced.",
}

func profilesDir() (string, error) {
	home := os.Getenv("BASHY_HOME")
	if home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		home = filepath.Join(h, ".bashy")
	}
	if !filepath.IsAbs(home) {
		return "", errors.New("profile home must be absolute")
	}
	return filepath.Join(home, "profiles"), nil
}

func loadNamedProfile(name string) ([]string, error) {
	if !profileName.MatchString(name) {
		return nil, errors.New("invalid profile name")
	}
	dir, err := profilesDir()
	if err != nil {
		return nil, err
	}
	file := filepath.Join(dir, name+".json")
	info, err := os.Lstat(file)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > profileLimit {
		return nil, errors.New("invalid profile file")
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var tools []string
	if json.Unmarshal(raw, &tools) != nil || tools == nil {
		return nil, errors.New("expected JSON array of command names")
	}
	if err := validateProfile(name, tools); err != nil {
		return nil, err
	}
	return tools, nil
}

func validateProfile(name string, tools []string) error {
	if !profileName.MatchString(name) || tools == nil {
		return errors.New("invalid profile")
	}
	for i, k := range tools {
		if profileDescriptions[k] == "" || slices.Contains(tools[:i], k) {
			return fmt.Errorf("unknown or duplicate profile command %q", k)
		}
	}
	return nil
}

func profileFlag(arg string) bool {
	name, _, _ := strings.Cut(arg, "=")
	return name == "--root" || name == "--profile"
}

func runNamedProfile(action string, args []string) error {
	if action != "serve" && action != "shell" && action != "tools" {
		return errors.New("unsupported profile route")
	}
	flags := map[string]string{}
	for len(args) > 0 {
		key, v, eq := strings.Cut(args[0], "=")
		args = args[1:]
		if !eq && len(args) > 0 && !strings.HasPrefix(args[0], "--") {
			v, args = args[0], args[1:]
		}
		if (key != "--profile" && !(key == "--root" && (action == "serve" || action == "shell"))) || v == "" || flags[key] != "" {
			return errors.New("expected --profile NAME and, for serve or shell, --root DIR")
		}
		flags[key] = v
	}
	if action == "tools" {
		tools, err := loadNamedProfile(flags["--profile"])
		if err != nil {
			return err
		}

		for _, k := range tools {
			fmt.Println(k)
		}
		return nil
	}
	dir := flags["--root"]
	if !filepath.IsAbs(dir) {
		return errors.New("profile requires absolute --root DIR")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	route := action
	if action == "serve" {
		route = "mcp"
	}
	grant, err := bindProfile(flags["--profile"], root, nil, route)
	if err != nil {
		return err
	}
	if action == "shell" {
		return runProfileShell(grant, os.Stdin, os.Stdout)
	}
	return namedServer(grant).Run(context.Background(), &sdk.StdioTransport{})
}

type namedSession struct {
	grant *profileGrant
	root  *os.Root
	mu    sync.Mutex
	cwd   string
}

type pathArg struct {
	Path string `json:"path"`
}
type listArg struct {
	Path string `json:"path,omitempty"`
}
type createArg struct {
	Path string `json:"path"`
	Text string `json:"text"`
}

func namedServer(grant *profileGrant) *sdk.Server {
	names := grant.tools
	srv := sdk.NewServer(&sdk.Implementation{Name: "bashy-profile", Version: "1"}, nil)
	s := &namedSession{grant: grant, root: grant.root, cwd: "."}
	for _, k := range names {
		t := &sdk.Tool{Name: k, Description: profileDescriptions[k]}
		switch k {
		case "pwd":
			sdk.AddTool(srv, t, func(context.Context, *sdk.CallToolRequest, struct{}) (*sdk.CallToolResult, any, error) {
				return s.run(k, "", "")
			})
		case "ls":
			sdk.AddTool(srv, t, func(_ context.Context, _ *sdk.CallToolRequest, a listArg) (*sdk.CallToolResult, any, error) {
				return s.run(k, a.Path, "")
			})
		case "cd", "cat":
			sdk.AddTool(srv, t, func(_ context.Context, _ *sdk.CallToolRequest, a pathArg) (*sdk.CallToolResult, any, error) {
				return s.run(k, a.Path, "")
			})
		case "write_file":
			sdk.AddTool(srv, t, func(_ context.Context, _ *sdk.CallToolRequest, a createArg) (*sdk.CallToolResult, any, error) {
				return s.run(k, a.Path, a.Text)
			})
		}
	}
	return srv
}

const profileLimit = 64 << 10

func (s *namedSession) run(op, arg, data string) (*sdk.CallToolResult, any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	deny := errors.New("operation outside profile limits or path unavailable")
	if s.grant.checkCurrent() != nil {
		// A session which has observed revocation cannot be resumed.
		s.grant = nil
		return nil, nil, deny
	}
	if !slices.Contains(s.grant.tools, op) {
		return nil, nil, deny
	}
	if arg != "" && (filepath.IsAbs(arg) || filepath.VolumeName(arg) != "" || strings.ContainsAny(arg, "\\:\x00")) {
		return nil, nil, deny
	}
	path := filepath.Join(s.cwd, arg)
	if !filepath.IsLocal(path) {
		return nil, nil, deny
	}
	var value string
	switch op {
	case "pwd":
		value = filepath.ToSlash(s.cwd)
	case "cd":
		info, err := s.root.Stat(path)
		if arg == "" || err != nil || !info.IsDir() {
			return nil, nil, deny
		}
		s.cwd = path
		value = filepath.ToSlash(path)
	case "ls":
		dir, err := s.root.OpenRoot(path)
		if err != nil {
			return nil, nil, deny
		}
		defer dir.Close()
		f, err := dir.Open(".")
		if err != nil {
			return nil, nil, deny
		}
		defer f.Close()
		names, err := f.Readdirnames(1025)
		if (err != nil && err != io.EOF) || len(names) > 1024 {
			return nil, nil, deny
		}
		if names == nil {
			names = []string{}
		}
		slices.Sort(names)
		raw, _ := json.Marshal(names)
		if len(raw) > profileLimit {
			return nil, nil, deny
		}
		value = string(raw)
	case "cat":
		info, err := s.root.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > profileLimit {
			return nil, nil, deny
		}
		f, err := s.root.Open(path)
		if err != nil {
			return nil, nil, deny
		}
		defer f.Close()
		raw, err := io.ReadAll(io.LimitReader(f, profileLimit+1))
		if err != nil || len(raw) > profileLimit {
			return nil, nil, deny
		}
		value = string(raw)
	case "write_file":
		if len(data) > profileLimit {
			return nil, nil, deny
		}
		f, err := s.root.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return nil, nil, deny
		}
		_, writeErr := f.WriteString(data)
		if f.Close() != nil || writeErr != nil {
			return nil, nil, deny
		}
		value = "created"
	default:
		return nil, nil, deny
	}
	return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: value}}}, nil, nil
}
