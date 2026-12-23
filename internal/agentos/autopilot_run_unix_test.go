//go:build unix

package agentos

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAutopilotRunGracefulBeforeForced(t *testing.T) {
	for _, force := range []bool{false, true} {
		name := "graceful"
		if force {
			name = "forced"
		}
		t.Run(name, func(t *testing.T) {
			tree := runFixture(t)
			// The basename uses sleep's existing atlas effects. The fake external
			// worker isolates signal behavior without starting a model or network call.
			script := "#!/bin/sh\ntrap 'echo graceful > graceful; exit 0' INT\necho ready > ready\nwhile :; do /bin/sleep 1; done\n"
			if force {
				script = "#!/bin/sh\ntrap '' INT\necho ready > ready\nwhile :; do /bin/sleep 1; done\n"
			}
			worker := filepath.Join(tree, "sleep")
			if err := os.WriteFile(worker, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			// The run budget includes cold shell setup, before the worker
			// installs its traps. Keep it separate from the two-second grace.
			const budget = 10 * time.Second
			started := time.Now()
			code, err := autopilotRun(context.Background(), []string{"--level", "auto", "--tree", tree, "--until", "echo bad > later", "--time", budget.String(), "--", worker}, nil, io.Discard, io.Discard)
			if code != 0 || err != nil {
				t.Fatal(code, err)
			}
			if _, err := os.Stat(filepath.Join(tree, "ready")); err != nil {
				t.Fatal("worker never started", err)
			}
			cause := "budget"
			if force {
				cause = "forced"
			}
			assertRunOutcome(t, cause)
			if force && time.Since(started) < budget+2*time.Second {
				t.Fatal("forced before grace expired")
			}
			if !force {
				if _, err := os.Stat(filepath.Join(tree, "graceful")); err != nil {
					t.Fatal("worker did not receive graceful cancellation", err)
				}
			}
			if _, err := os.Stat(filepath.Join(tree, "later")); !os.IsNotExist(err) {
				t.Fatal("check ran after cancellation")
			}
		})
	}
}
