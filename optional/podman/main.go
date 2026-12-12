// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/qiangli/bashy/custom/adapter"
	"github.com/qiangli/yoke/pkg/binmgr"
)

func run(args []string) int {
	var bin string
	switch podmanSource(runtime.GOOS, os.Getenv("BASHY_PODMAN_SYSTEM")) {
	case sourcePinned:
		// The engine bashy pins, never one the host happens to have: a host
		// podman's version, runtime and network tools vary per machine.
		if bin = provisionPodman(context.Background()); bin == "" {
			fmt.Fprint(os.Stderr, pinnedPodmanMessage())
			return 127
		}
	case sourceSystem:
		if bin = systemPodmanBinary(); bin == "" {
			fmt.Fprint(os.Stderr, "bashy podman: BASHY_PODMAN_SYSTEM is set but no podman is on PATH.\n"+
				"  Unset BASHY_PODMAN_SYSTEM to use the podman bashy pins, or install podman on this host.\n")
			return 127
		}
	default:
		if bin = resolvePodmanBinary(); bin == "" {
			bin = provisionPodman(context.Background())
		}
		if bin == "" {
			fmt.Fprint(os.Stderr, podmanNotFoundMessage())
			return 127
		}
	}
	applyPodmanHelperEnv()
	applyManagedPodmanEnv(bin)
	return execEnginePassthrough(bin, args)
}

const (
	sourcePinned = "pinned" // only the pinned engine
	sourceSystem = "system" // only a host podman on PATH
	sourceAny    = "any"    // host podman first, then the pinned engine
)

// podmanSource picks where the engine comes from. On Linux bashy runs its
// pinned podman-static (engine, runtime, netavark and bashy's own nft) unless
// the caller asks for the host's with BASHY_PODMAN_SYSTEM. macOS and Windows
// still prefer a host podman (their engine runs in a machine VM).
func podmanSource(goos, system string) string {
	switch strings.ToLower(strings.TrimSpace(system)) {
	case "1", "true", "yes", "on":
		return sourceSystem
	}
	if goos == "linux" {
		return sourcePinned
	}
	return sourceAny
}

func systemPodmanBinary() string {
	self, _ := os.Executable()
	p, err := exec.LookPath("podman")
	if err != nil || p == "" || sameFile(p, self) || sameFile(p, adapter.BashySelf()) {
		return ""
	}
	return p
}

func pinnedPodmanMessage() string {
	return "bashy podman: the pinned podman " + podmanUpstreamVersion + " for " + binmgr.Platform() + " is not in bashy's cache and could not be fetched.\n" +
		"  Allow access to github.com releases once (bashy verifies the pinned checksum), or restore bashy's\n" +
		"  cache from a bundle. To use this host's own podman instead: BASHY_PODMAN_SYSTEM=1 bashy podman ...\n"
}

func podmanNotFoundMessage() string {
	return "bashy podman: no podman found on PATH or in bashy's cache, and none could be fetched.\n" +
		"  Check network access to github.com releases (bashy fetches a pinned podman for " + binmgr.Platform() + "),\n" +
		"  install podman yourself, or run containers on a paired host node over the mesh.\n"
}

func main() {
	os.Exit(run(os.Args[1:]))
}
