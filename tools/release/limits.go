package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"time"
)

// releaseSizeLimits holds the maximum permitted byte size for the stock
// release bashy binary per target platform: measured size at v1.0.0-rc.72-dev
// + 1% (darwin/amd64, which that build does not make: at S990.4 + 2%).
// Measured with CGO_ENABLED=0, -trimpath, the release build tags
// grammar_blobs_bashy and fbembed_external_assets, -ldflags "-s -w" (darwin/windows)
// and -ldflags "-w" (linux, keeps symbol table for runtime.fwdSig).
var releaseSizeLimits = map[string]int64{
	"darwin/amd64":  181835057, // measured 178269664 (170.01 MiB) + 2%
	"darwin/arm64":  172147682, // measured 170443250 (162.55 MiB) + 1%
	"linux/amd64":   193313310, // measured 191399317 (182.53 MiB) + 1%
	"linux/arm64":   178335517, // measured 176569819 (168.39 MiB) + 1%
	"windows/amd64": 182823639, // measured 181013504 (172.63 MiB) + 1%
	"windows/arm64": 166503848, // measured 164855296 (157.22 MiB) + 1%
}

// startupLimitDelta is the maximum permitted median startup time of
// `bashy -c :` above an empty Go program on the release machine (empty home,
// median of 15 runs after 1 warmup). Measured idle on the Linux release host
// (linux/amd64): 110.57 / 101.55 / 105.21 ms delta (median 105.21 ms) -> 2x = 210 ms.
const startupLimitDelta = 210 * time.Millisecond

const (
	startupSampleRuns = 15
	startupMaxRounds  = 3
)

func checkSize(target string, size int64) error {
	limit, ok := releaseSizeLimits[target]
	if !ok {
		return fmt.Errorf("limits: unknown release target %q", target)
	}
	if size > limit {
		return fmt.Errorf("limits: %s binary is %d bytes (limit %d bytes, +%d bytes over) - find what grew (compare go tool nm -size -sort size with the last release, on a build without -s), or raise this target in releaseSizeLimits (tools/release/limits.go) in a commit that says why", target, size, limit, size-limit)
	}
	return nil
}

func checkSizeFile(target, path string) (int64, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return 0, fmt.Errorf("limits: stat %s: %w", path, err)
	}
	if err := checkSize(target, fi.Size()); err != nil {
		return fi.Size(), err
	}
	return fi.Size(), nil
}

// checkStartup measures median startup time of binary ("-c", ":") minus an
// empty Go program built with the same compiler. Retries up to maxRounds
// rounds and fails only if every round exceeds limit.
func checkStartup(binary string, args []string, limit time.Duration, runs, maxRounds int) (time.Duration, error) {
	tmp, err := os.MkdirTemp("", "bashy-startup-limit-*")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(tmp)
	emptySrc := filepath.Join(tmp, "empty.go")
	if err := os.WriteFile(emptySrc, []byte("package main\nfunc main(){}\n"), 0o600); err != nil {
		return 0, err
	}
	emptyBin := filepath.Join(tmp, "empty")
	if runtime.GOOS == "windows" {
		emptyBin += ".exe"
	}
	build := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", emptyBin, emptySrc)
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOWORK=off")
	if out, err := build.CombinedOutput(); err != nil {
		return 0, fmt.Errorf("limits: build empty baseline: %w\n%s", err, out)
	}
	home := filepath.Join(tmp, "emptyhome")
	if err := os.MkdirAll(home, 0o700); err != nil {
		return 0, err
	}
	env := append(os.Environ(), "BASHY_HOME="+home, "HOME="+home, "USERPROFILE="+home)
	return checkStartupWithBaseline(binary, args, emptyBin, env, limit, runs, maxRounds)
}

func checkStartupWithBaseline(binary string, args []string, baselineBin string, env []string, limit time.Duration, runs, maxRounds int) (time.Duration, error) {
	if runs < 1 {
		runs = startupSampleRuns
	}
	if maxRounds < 1 {
		maxRounds = startupMaxRounds
	}
	var lastDelta time.Duration
	for round := 1; round <= maxRounds; round++ {
		baseMed, err := medianRun(baselineBin, nil, env, runs)
		if err != nil {
			return 0, fmt.Errorf("limits: baseline round %d: %w", round, err)
		}
		binMed, err := medianRun(binary, args, env, runs)
		if err != nil {
			return 0, fmt.Errorf("limits: binary round %d: %w", round, err)
		}
		lastDelta = binMed - baseMed
		if lastDelta <= limit {
			return lastDelta, nil
		}
	}
	return lastDelta, fmt.Errorf("limits: startup delta %v exceeded %v in all %d rounds - run release limits --target GOOS/GOARCH --binary PATH again on an idle machine, then look for new work at package init, or raise startupLimitDelta (tools/release/limits.go) in a commit that says why", lastDelta, limit, maxRounds)
}

func medianRun(bin string, args []string, env []string, runs int) (time.Duration, error) {
	// Warm up once before timing.
	warm := exec.Command(bin, args...)
	warm.Env = env
	if err := warm.Run(); err != nil {
		return 0, err
	}
	samples := make([]time.Duration, runs)
	for i := 0; i < runs; i++ {
		start := time.Now()
		cmd := exec.Command(bin, args...)
		cmd.Env = env
		if err := cmd.Run(); err != nil {
			return 0, err
		}
		samples[i] = time.Since(start)
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	return samples[len(samples)/2], nil
}

func mainLimits(args []string) int {
	p := newArgParser("release limits", "usage: release limits --target GOOS/GOARCH --binary PATH [--skip-startup]")
	target := p.str("--target", "")
	binary := p.str("--binary", "")
	skipStartup := p.flag("--skip-startup")
	rest, code := p.parse(args)
	if code >= 0 {
		return code
	}
	if len(rest) > 0 || *target == "" || *binary == "" {
		return p.fail("--target and --binary are required")
	}
	size, err := checkSizeFile(*target, *binary)
	if err != nil {
		return fail("limits", err)
	}
	fmt.Printf("limits: %s size OK (%d / %d bytes)\n", *target, size, releaseSizeLimits[*target])
	if !*skipStartup && *target == runtime.GOOS+"/"+runtime.GOARCH {
		delta, err := checkStartup(*binary, []string{"-c", ":"}, startupLimitDelta, startupSampleRuns, startupMaxRounds)
		if err != nil {
			return fail("limits", err)
		}
		fmt.Printf("limits: %s startup delta OK (%v <= %v)\n", *target, delta, startupLimitDelta)
	}
	return 0
}
