// Copyright (c) 2025 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/qiangli/yoke/pkg/board"
	"github.com/qiangli/yoke/pkg/resources"
	"github.com/spf13/cobra"
)

// Killed builds leave their work trees in the system temp folder: `go build`
// removes its go-build* work dir only when it exits normally, and a test's
// TestMain removes its private HOME only when it returns. A weave timeout, a
// test deadline or a killed shell skips both, and on the dev box those trees
// reached 26G (2026-12-10). The steward's temp-prune duty removes them once the
// WHOLE tree has been idle for a day, so a live build — which keeps writing
// under its tree — is never touched.

// tempPrunePrefixes are the only top-level temp entries the duty may remove:
// the Go toolchain's work dirs and the test homes our own TestMains create.
var tempPrunePrefixes = []string{
	"go-build",              // cmd/go work dir (os.MkdirTemp("", "go-build"))
	"coreutils-weave-test-", // yoke pkg/weave TestMain HOME
	"coord-test-home",       // yoke pkg/policy/coord TestMain HOME
	"bashy-yoke-test-",      // yoke sprint / inboxcmd TestMain HOME
	"bashy-repair-test-",    // internal/agentos repair profile test HOME
	"bashy-cmd-tests-",      // cmd/bashy TestMain build dir
}

const tempPruneIdle = 24 * time.Hour

// tempPruneReportFile, under resources.ResourcesStateDir, holds the last run's
// report for `bashy resource temp`.
const tempPruneReportFile = "temp-prune.json"

type tempPruneTree struct {
	Path   string    `json:"path"`
	Bytes  int64     `json:"bytes"`
	Newest time.Time `json:"newest"`
}

type tempPruneReport struct {
	Schema     string          `json:"schema"`
	At         time.Time       `json:"at"`
	Root       string          `json:"root"`
	IdleAfter  string          `json:"idle_after"`
	Removed    []tempPruneTree `json:"removed"`
	FreedBytes int64           `json:"freed_bytes"`
	Kept       int             `json:"kept"`
	Errors     []string        `json:"errors,omitempty"`
}

func tempPruneCandidate(name string) bool {
	for _, p := range tempPrunePrefixes {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// tempTreeNewest walks root without following symlinks and returns the newest
// modification time of root and everything beneath it, plus the bytes of its
// regular files. An unreadable entry is an error: the caller keeps the tree.
func tempTreeNewest(root string) (time.Time, int64, error) {
	var newest time.Time
	var size int64
	err := filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.ModTime().After(newest) {
			newest = info.ModTime()
		}
		if info.Mode().IsRegular() {
			size += info.Size()
		}
		return nil
	})
	return newest, size, err
}

// removeTempTree removes a tree whose directories may be read-only (a test
// HOME holding a Go module cache is 0555 throughout).
func removeTempTree(path string) error {
	if err := os.RemoveAll(path); err == nil {
		return nil
	}
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
	return os.RemoveAll(path)
}

// pruneIdleTempTrees removes the candidate directories directly under root
// whose newest nested mtime is older than idle. It never follows a symlink and
// keeps any tree it cannot fully read.
func pruneIdleTempTrees(ctx context.Context, root string, now time.Time, idle time.Duration) tempPruneReport {
	report := tempPruneReport{Schema: "bashy-temp-prune-v1", At: now.UTC(), Root: root, IdleAfter: idle.String(), Removed: []tempPruneTree{}}
	entries, err := os.ReadDir(root)
	if err != nil {
		report.Errors = append(report.Errors, err.Error())
		return report
	}
	for _, e := range entries {
		if ctx.Err() != nil {
			break
		}
		if !e.IsDir() || !tempPruneCandidate(e.Name()) {
			continue
		}
		path := filepath.Join(root, e.Name())
		newest, size, err := tempTreeNewest(path)
		if err != nil || now.Sub(newest) <= idle {
			report.Kept++
			continue
		}
		if err := removeTempTree(path); err != nil {
			report.Kept++
			report.Errors = append(report.Errors, err.Error())
			continue
		}
		report.Removed = append(report.Removed, tempPruneTree{Path: path, Bytes: size, Newest: newest.UTC()})
		report.FreedBytes += size
	}
	return report
}

// stewardTempPrune is the temp-prune duty body: prune os.TempDir and record the
// report where `bashy resource temp` reads it.
func stewardTempPrune(ctx context.Context, notices io.Writer) int {
	report := pruneIdleTempTrees(ctx, os.TempDir(), time.Now(), tempPruneIdle)
	if err := saveTempPruneReport(resources.ResourcesStateDir(), report); err != nil {
		fmt.Fprintf(notices, "steward: temp-prune report not saved: %v (check that %s is writable)\n", err, resources.ResourcesStateDir())
		return 1
	}
	if len(report.Errors) > 0 {
		return 1
	}
	return 0
}

func saveTempPruneReport(dir string, report tempPruneReport) error {
	if dir == "" {
		return errors.New("no resources state directory (set BASHY_HOME or HOME)")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(dir, tempPruneReportFile), data)
}

// newResourceTempCmd builds `bashy resource temp`: the last temp-prune report.
func newResourceTempCmd() *cobra.Command {
	var jsonOut bool
	cmd := &cobra.Command{
		Use:          "temp",
		Short:        "Show what the steward's temp-prune duty last freed in the system temp folder",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path := filepath.Join(resources.ResourcesStateDir(), tempPruneReportFile)
			data, err := os.ReadFile(path)
			if errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("no temp-prune report at %s: the steward's hourly temp-prune duty has not run yet; start it with `bashy steward start`", path)
			}
			if err != nil {
				return err
			}
			if jsonOut {
				_, err := cmd.OutOrStdout().Write(append(data, '\n'))
				return err
			}
			var r tempPruneReport
			if err := json.Unmarshal(data, &r); err != nil {
				return fmt.Errorf("%s is not a temp-prune report: %w (it is rewritten on the next duty run)", path, err)
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "temp prune at %s under %s (idle > %s)\n", r.At.Local().Format(time.RFC3339), r.Root, r.IdleAfter)
			fmt.Fprintf(out, "freed %.1f MiB in %d tree(s); kept %d\n", float64(r.FreedBytes)/(1<<20), len(r.Removed), r.Kept)
			for _, t := range r.Removed {
				fmt.Fprintf(out, "  removed %s (%.1f MiB, idle since %s)\n", t.Path, float64(t.Bytes)/(1<<20), t.Newest.Local().Format(time.RFC3339))
			}
			for _, e := range r.Errors {
				fmt.Fprintf(out, "  error: %s\n", e)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&jsonOut, "json", false, "print the bashy-temp-prune-v1 report")
	return cmd
}

// newBashyResourcesCmd is yoke's resource command plus bashy's temp report.
func newBashyResourcesCmd() *cobra.Command {
	cmd := resources.NewCommandWithPending(board.PendingWork)
	configureWeaveResourceAdmission(cmd)
	cmd.AddCommand(newResourceTempCmd())
	return cmd
}
