package main

import (
	"encoding/json"
	"strings"
)

type atlas struct {
	Commands []struct{ Name string }
}

func atlasArgs(goos string) []string {
	return []string{"commands", "--view", "shipped", "--os", goos, "--json"}
}

func checkCapabilities(r *report, raw string, calls []invocation, venue string) {
	var catalog atlas
	if err := json.Unmarshal([]byte(raw), &catalog); err != nil || len(catalog.Commands) == 0 {
		r.fail("%s commands atlas: invalid or empty shipped command list: %v", venue, err)
		return
	}
	available := map[string]bool{}
	for _, cmd := range catalog.Commands {
		available[cmd.Name] = true
	}
	for _, call := range calls {
		if call.venue != venue {
			continue
		}
		name, _, _ := call.command()
		if available[name] {
			continue
		}
		switch name {
		case "bashy", "sh", "bashy-build-preflight", "go-tool-output", "pkglist", "shell-argv", "$@",
			"cc", "c++", "zig", "nfpm", "cosign":
			continue // shell entry points, repo tools and toolchains exercised by probes
		}
		if name == "make.bash" && strings.HasPrefix(call.where, "tools/bashy-build/bootstrap-go.sh:") {
			continue // from the verified Go source archive, executed by /bashy
		}
		if strings.HasSuffix(name, ".sh") {
			continue
		}
		r.fail("%s: %s is absent from the %s commands atlas", call.where, name, venue)
		available[name] = true
	}
}

func checkHostCapabilities(r *report, run runner, calls []invocation, goos string) {
	if raw, ok := r.check(run, "host commands atlas", atlasArgs(goos)...); ok {
		checkCapabilities(r, raw, calls, "host")
	}
	for _, p := range argumentProbes(calls, "host") {
		r.check(run, p.label, "-ec", p.body)
	}
}

// Keep each option word intact. The applet distinguishes tar's -xJf cluster
// from the compiler's -Wextra and consumes following values in its own parser.
func optionWord(word string) string {
	flag, _, _ := strings.Cut(word, "=")
	if len(flag) < 2 || flag == "--" || flag[0] != '-' {
		return ""
	}
	return flag
}
