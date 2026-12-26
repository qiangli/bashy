package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestCheckSizeLimits(t *testing.T) {
	for plat, limit := range releaseSizeLimits {
		if err := checkSize(plat, limit); err != nil {
			t.Errorf("checkSize(%s, %d) unexpected error: %v", plat, limit, err)
		}
		if err := checkSize(plat, limit+1); err == nil || !strings.Contains(err.Error(), "+1 bytes over") {
			t.Errorf("checkSize(%s, %d) = %v, want +1 bytes over", plat, limit+1, err)
		}
	}
	if err := checkSize("plan9/mips", 10); err == nil {
		t.Fatal("expected error for unknown release target")
	}
}

func TestEveryReleasePlatformHasSizeLimit(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "release", "platforms.json"))
	if err != nil {
		t.Fatalf("read release/platforms.json: %v", err)
	}
	var cfg struct {
		Platforms []string `json:"platforms"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("parse release/platforms.json: %v", err)
	}
	if len(cfg.Platforms) == 0 {
		t.Fatal("release/platforms.json has no platforms")
	}
	for _, plat := range cfg.Platforms {
		if limit, ok := releaseSizeLimits[plat]; !ok || limit <= 0 {
			t.Errorf("release/platforms.json platform %q missing positive limit in releaseSizeLimits", plat)
		}
	}
}

func TestCheckStartupRetriesThreeRounds(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX sh helper script")
	}
	tmp := t.TempDir()
	fast := filepath.Join(tmp, "fast.sh")
	slow := filepath.Join(tmp, "slow.sh")
	counter := filepath.Join(tmp, "count")
	if err := os.WriteFile(fast, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(slow, []byte("#!/bin/sh\necho x >> '"+counter+"'\nsleep 0.05\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := checkStartupWithBaseline(fast, nil, fast, os.Environ(), 50*time.Millisecond, 3, 3); err != nil {
		t.Fatalf("fast helper failed: %v", err)
	}
	if _, err := checkStartupWithBaseline(slow, nil, fast, os.Environ(), 10*time.Millisecond, 1, 3); err == nil || !strings.Contains(err.Error(), "all 3 rounds") {
		t.Fatalf("slow helper err = %v, want failure after all 3 rounds", err)
	}
	data, err := os.ReadFile(counter)
	if err != nil {
		t.Fatal(err)
	}
	// 1 warmup + 1 timed run per round across 3 rounds = 6 invocations.
	if got := strings.Count(string(data), "x"); got != 6 {
		t.Fatalf("slow helper ran %d times, want 6 (3 rounds)", got)
	}
}

// The Linux build image is FROM scratch and has no program loader, so the
// check must run the static build there, never the stock one.
func TestStartupCheckRunsWhereTheBuildRuns(t *testing.T) {
	for goos, want := range map[string]string{"linux": "bashy-scratch", "darwin": "bashy", "windows": "bashy.exe"} {
		if got := filepath.Base(startupBinary("stage", goos)); got != want {
			t.Errorf("startup check on %s runs %s, want %s", goos, got, want)
		}
	}
}

func TestStartupCheckIsNeverSkipped(t *testing.T) {
	if err := (&Dist{}).checkNativeStartup(); err == nil || !strings.Contains(err.Error(), "startup limit not measured") {
		t.Fatalf("no native product: err = %v, want a refusal", err)
	}
}
