package agentos

import (
	"fmt"
	"os"
	"strconv"
)

const (
	delegateDepthEnv = "BASHY_PATH_DELEGATION_DEPTH"
	delegateChainEnv = "BASHY_PATH_DELEGATION_CHAIN"
	maxDelegateDepth = 8
)

type delegation struct {
	depth string
	chain string
}

// Only command names belong in the diagnostic. Arguments can carry secrets.
func nextDelegation(name string) (delegation, error) {
	chain := name
	if prior := os.Getenv(delegateChainEnv); prior != "" {
		chain = prior + " -> " + name
	}
	depth := 0
	if raw := os.Getenv(delegateDepthEnv); raw != "" {
		var err error
		depth, err = strconv.Atoi(raw)
		if err != nil || depth < 0 {
			return delegation{}, fmt.Errorf("bashy: invalid %s=%q for %s; unset it in the calling environment", delegateDepthEnv, raw, chain)
		}
	}
	if depth >= maxDelegateDepth {
		return delegation{}, fmt.Errorf("bashy: PATH delegation limit (%d) reached: %s; put the real tool before the shim on PATH or point the shim at its absolute path", maxDelegateDepth, chain)
	}
	return delegation{strconv.Itoa(depth + 1), chain}, nil
}

func (d delegation) env(base []string) []string {
	return setEnv(setEnv(base, delegateDepthEnv, d.depth), delegateChainEnv, d.chain)
}

// Yoke's opaque CLI entry points build their child environment from os.Environ.
// These run in the dedicated front-door process. Restore on return for callers
// that embed the door. Yoke's independent BASHY_GIT_HOST_FALLBACK marker
// (58b8a1de) belongs to its native-engine compatibility fallback.
func (d delegation) enter() func() {
	prevDepth, hadDepth := os.LookupEnv(delegateDepthEnv)
	prevChain, hadChain := os.LookupEnv(delegateChainEnv)
	os.Setenv(delegateDepthEnv, d.depth)
	os.Setenv(delegateChainEnv, d.chain)
	return func() {
		if hadDepth {
			os.Setenv(delegateDepthEnv, prevDepth)
		} else {
			os.Unsetenv(delegateDepthEnv)
		}
		if hadChain {
			os.Setenv(delegateChainEnv, prevChain)
		} else {
			os.Unsetenv(delegateChainEnv)
		}
	}
}
