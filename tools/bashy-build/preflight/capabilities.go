package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

type atlas struct {
	Commands []struct {
		Name          string
		DispatchClass string `json:"dispatch_class"`
	}
}

type capability struct {
	name, route string
	help        []string
	uses        []invocation
}

func capabilityRequests(calls []invocation, venue string) map[string]*capability {
	requests := map[string]*capability{}
	for _, call := range calls {
		if call.venue != venue {
			continue
		}
		name, routes, _ := call.command()
		switch name {
		case "bashy-build-preflight", "go-tool-output", "pkglist", "shell-argv", "$@":
			continue // repo-built tools and forwarded argv are inventoried at their source
		}
		if strings.HasSuffix(name, ".sh") || strings.HasSuffix(name, ".py") {
			continue
		}
		key := strings.Join(append([]string{name}, routes...), " ")
		req := requests[key]
		if req == nil {
			req = &capability{name: name, route: key}
			switch name {
			case "bashy", "sh":
				req.help = []string{"--help"}
			case "go":
				req.help = append([]string{"go", "help"}, routes...)
			case "nfpm":
				req.help = append([]string{"@tool", name}, append(routes, "--help")...)
			case "cc", "c++", "zig", "python3", "cosign":
				// These are toolchain executables, not Bashy applets.
				req.help = append(append([]string{"@tool", name}, routes...), "--help")
			default:
				req.help = append(append([]string{name}, routes...), "--help")
			}
			requests[key] = req
		}
		req.uses = append(req.uses, call)
	}
	return requests
}

func atlasArgs(goos string) []string {
	return []string{"commands", "--view", "shipped", "--os", goos, "--json"}
}

func checkCapabilities(r *report, bashy runner, calls []invocation, venue, goos string) {
	raw, ok := r.check(bashy, venue+" commands atlas", atlasArgs(goos)...)
	if !ok {
		return
	}
	evaluateCapabilities(r, raw, capabilityRequests(calls, venue), func(req *capability) (string, error) {
		if req.help[0] == "@tool" {
			return "", nil // toolchain binaries are checked inside the pinned image
		}
		if venue == "image" && (req.name == "go" || req.name == "oci") {
			return "", nil // avoid provisioning image toolchains on the host
		}
		return bashy(req.help)
	})
}

// Flag declarations in applet help come from its option table. Some custom
// parsers (notably git) document accepted flags in their Usage and Examples.
var (
	helpFlag     = regexp.MustCompile(`(?:^|[[:space:]|[,(])(-{1,2}[A-Za-z0-9][A-Za-z0-9_-]*)`)
	unsupported  = regexp.MustCompile(`(?i)\b(unsupported|not supported|not implemented)\b`)
	legacyNumber = regexp.MustCompile(`^-[0-9]+$`)
	shortValue   = regexp.MustCompile(`^\s*(-[A-Za-z0-9]),\s+--[A-Za-z0-9-]+[= ]+(string[A-Za-z]*|int[0-9]*|uint[0-9]*|duration|value)\b`)
)

func evaluateCapabilities(r *report, raw string, requests map[string]*capability, help func(*capability) (string, error)) {
	var catalog atlas
	if err := json.Unmarshal([]byte(raw), &catalog); err != nil || len(catalog.Commands) == 0 {
		r.fail("commands atlas: invalid or empty shipped command list: %v", err)
		return
	}
	classes := map[string]string{}
	for _, cmd := range catalog.Commands {
		classes[cmd.Name] = cmd.DispatchClass
	}
	for _, key := range sortedKeys(requests) {
		req := requests[key]
		first := req.uses[0].where
		class := classes[req.name]
		if class == "builtin" || req.name == "sh" {
			continue // syntax belongs to the Bash interpreter, not an applet flag parser
		}
		if class == "" && req.name != "bashy" && req.help[0] != "@tool" {
			r.fail("%s: %s is absent from the shipped commands atlas", first, req.route)
			continue
		}
		if strings.HasPrefix(key, "git ") || strings.HasPrefix(key, "oci ") {
			// Several CLI front doors return root help for an unknown route.
			// Verify the displayed usage names the requested subcommand.
			capHelp, err := help(req)
			if err != nil || !routeUsage(capHelp, req.route) {
				r.fail("%s: %s is not a supported command: %s", first, req.route, capHelp)
				continue
			}
			checkFlags(r, req, capHelp)
			continue
		}
		capHelp, err := help(req)
		if req.name == "go" && (key == "go list" || key == "go run" || key == "go install") {
			// go help for these commands explicitly inherits the build flags.
			buildHelp, _ := help(&capability{name: "go", route: "go build", help: []string{"go", "help", "build"}})
			capHelp += "\n" + buildHelp
		}
		if err != nil && (capHelp == "" || req.help[0] == "@tool") {
			r.fail("%s: cannot read %s flag support: %v %s", first, req.route, err, capHelp)
			continue
		}
		if capHelp != "" {
			checkFlags(r, req, capHelp)
		}
	}
}

func routeUsage(help, route string) bool {
	inUsage := false
	alternate := route
	if strings.HasPrefix(route, "oci ") {
		alternate = "podman " + strings.TrimPrefix(route, "oci ")
	}
	for _, line := range strings.Split(help, "\n") {
		line = strings.TrimSpace(line)
		if prefix, ok := strings.CutPrefix(strings.ToLower(line), "usage:"); ok {
			inUsage = true
			line = strings.TrimSpace(prefix)
			if line == "" {
				continue
			}
		}
		if inUsage && (line == route || strings.HasPrefix(line, route+" ") ||
			line == alternate || strings.HasPrefix(line, alternate+" ")) {
			return true
		}
		if line == "" {
			inUsage = false
		}
	}
	return false
}

func checkFlags(r *report, req *capability, help string) {
	supported := map[string]bool{}
	rejected := map[string]bool{}
	for _, line := range strings.Split(help, "\n") {
		for _, match := range helpFlag.FindAllStringSubmatch(line, -1) {
			supported[match[1]] = true
			if unsupported.MatchString(line) && strings.HasPrefix(strings.TrimSpace(line), "-") {
				rejected[match[1]] = true
			}
		}
	}
	// These native git parser options are accepted outside Cobra's
	// generated flag table. The release git fixture exercises each one.
	gitOptions := map[string][]string{
		"git show":      {"-s", "--format"},
		"git rev-parse": {"--abbrev-ref", "--is-inside-work-tree", "--short"},
		"git status":    {"--porcelain"},
		"git log":       {"--format"},
	}
	for _, flag := range gitOptions[req.route] {
		supported[flag] = true
	}
	valueFlags := map[string]bool{}
	for _, line := range strings.Split(help, "\n") {
		if match := shortValue.FindStringSubmatch(line); len(match) > 0 {
			valueFlags[match[1]] = true
		}
	}
	seen := map[string]bool{}
	for _, call := range req.uses {
		_, _, args := call.command()
		for _, arg := range args {
			if arg == "--" || (req.name == "bashy" && arg == "-c") ||
				(req.name == "python3" && strings.HasSuffix(arg, ".py")) {
				break
			}
			flag := option.FindString(arg)
			if flag == "" || legacyNumber.MatchString(flag) {
				continue
			}
			// Git's root -C is parsed by Bashy before dispatch, and hence
			// deliberately absent from each subcommand's Cobra help.
			if req.name == "git" && flag == "-C" {
				continue
			}
			for _, part := range flagParts(flag, supported, valueFlags) {
				if (!supported[part] || rejected[part]) && !seen[part] {
					r.fail("%s: %s does not support %s (from %s)", call.where, req.route, part, arg)
					seen[part] = true
				}
			}
		}
	}
}

func flagParts(flag string, supported, takesValue map[string]bool) []string {
	if supported[flag] || len(flag) <= 2 || strings.HasPrefix(flag, "--") {
		return []string{flag}
	}
	var result []string
	for _, char := range flag[1:] {
		part := fmt.Sprintf("-%c", char)
		result = append(result, part)
		if takesValue[part] {
			break
		}
	}
	return result
}
