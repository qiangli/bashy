// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package kbcmd

// kb's own recall wiring: the cross-ring reader surfaces mounted under `kb`.
// Duplicated from internal/agentos on purpose (operator rule: no non-internal
// command depends on another); the code-ring reader is kb's own copy in
// codering.go rather than an import of yoke/cmds/graph.

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/qiangli/yoke/pkg/kb"
	"github.com/qiangli/yoke/pkg/kbmemory"
	"github.com/qiangli/yoke/pkg/recall"
	"github.com/qiangli/yoke/pkg/scope"
)

// newKBRecallCmd mounts the cross-ring read surface (coreutils/pkg/recall) as
// `bashy kb recall`.
//
// # Why it lives here and not in pkg/kb
//
// pkg/recall imports pkg/kb (its host ring wraps kb.Store), and pkg/kb is
// pinned as an import LEAF by pkg/fleet/leaf_test.go. Registering the
// subcommand inside NewKBCmd would invert that and close an import cycle, so
// the composition happens at the dispatch layer, where bashy already imports
// both. pkg/kb stays a leaf and pkg/recall stays independently consumable by
// tools that are not bashy.
//
// # Why it is under `kb` at all
//
// It was a top-level `bashy recall` until 2026-08-05. Four days of telemetry
// (61,084 dispatched commands) recorded exactly one agent reaching for this
// capability unprompted, and it typed `bashy kb recall` — the verb did not
// exist there, so it exited 1 and the agent never tried again. The mental model
// in evidence is that memory lives under one noun. Moving it costs nothing:
// over the same window `bashy recall` had zero uses outside its own
// development, so the interface commitment in dhnt/docs/bashy-recall-spec.md
// had no dependents to break. It would not stay free.
//
// The three neighbours keep their distinct questions — `craft` answers "how do
// I do X" and composes; `kb search` administers ONE ring and knows about slugs
// and page status; `recall` only READS, across every ring, and never composes.
// Nesting changes the path, not the contract.
func newKBRecallCmd() *cobra.Command {
	cmd := recall.NewRecallCmd(indexFileReader{})

	// kb's own PersistentPreRunE resolves ONE store and prints a `kb [scope]
	// <path>` header. That is meaningless for recall, which reads every ring
	// and has no single store, and the header would land on the stderr of a
	// surface third parties parse. Cobra runs only the closest hook, so
	// defining one here suppresses kb's.
	//
	// The inherited scope flags are REFUSED rather than ignored. Accepting
	// `--repo` and then searching every ring anyway would be a silent lie about
	// what was read — the failure mode this tree names absence-of-evidence.
	cmd.PersistentPreRunE = func(c *cobra.Command, _ []string) error {
		for _, f := range []string{"dir", "repo", "user", "base-dir"} {
			if fl := c.Flags().Lookup(f); fl != nil && fl.Changed {
				return fmt.Errorf(
					"--%s selects ONE kb store; recall reads every memory ring, so it cannot honour it — use --store <root> to move the whole set", f)
			}
		}
		return nil
	}
	return cmd
}

// newKBContextCmd mounts recall's budgeted assembly stage beside the
// third-party recall surface. The code form is a VIEW over the code graph,
// never a stored ring, so its reader lives beside the engine in cmds/graph and
// is injected here — at the dispatch layer, where bashy already links both —
// rather than imported by pkg/recall (which would drag gfy + tree-sitter into
// every recall consumer) or by pkg/kb (an import leaf). Outside a git repo
// there is no code to read and no reader is injected; `--forms code` then
// refuses exactly as it did before landing 2.
func newKBContextCmd() *cobra.Command {
	var extra []recall.Reader
	if root, ok := scope.FindGitRoot(); ok {
		extra = append(extra, NewCodeRing(root))
	}
	cmd := recall.NewContextCmd(extra...)

	// Like recall, context spans rings and therefore must not inherit a flag
	// that claims to select one kb store. Defining the closest hook also keeps
	// kb's single-store scope header off this machine-readable surface.
	cmd.PersistentPreRunE = func(c *cobra.Command, _ []string) error {
		for _, f := range []string{"dir", "repo", "user", "base-dir"} {
			if fl := c.Flags().Lookup(f); fl != nil && fl.Changed {
				return fmt.Errorf(
					"--%s selects ONE kb store; context assembles memory rings, so it cannot honour it — use --rings to select the read set", f)
			}
		}
		return nil
	}
	return cmd
}

// newKBAskCmd mounts the bounded evidence rounds beside kb context, with the
// same code-ring reader when running inside a git repository.
func newKBAskCmd() *cobra.Command {
	var extra []recall.Reader
	if root, ok := scope.FindGitRoot(); ok {
		extra = append(extra, NewCodeRing(root))
	}
	cmd := recall.NewAskCmd(extra...)

	// Ask reads across rings, so inherited single-store flags cannot apply.
	cmd.PersistentPreRunE = func(c *cobra.Command, _ []string) error {
		for _, f := range []string{"dir", "repo", "user", "base-dir"} {
			if fl := c.Flags().Lookup(f); fl != nil && fl.Changed {
				return fmt.Errorf("--%s selects ONE kb store; ask reads memory rings, so it cannot honour it", f)
			}
		}
		return nil
	}
	return cmd
}

// kbExitCode keeps `kb memory`'s contract exit code (input, conflict,
// timeout, cancel) on the CLI, so it matches the kb_memory MCP tool that runs
// the same command. Every other kb failure keeps kb's historical 1.
func kbExitCode(err error) int {
	var ee *kbmemory.ExitError
	if errors.As(err, &ee) {
		return ee.Code
	}
	return 1
}

// newKBMemoryCmd is the one `kb memory` tree: capture owns the parent command;
// scoped lexical retrieval, index sync and maintenance hang off it.
func newKBMemoryCmd() *cobra.Command {
	cmd := kbmemory.NewMemoryCmd()
	cmd.AddCommand(kbmemory.NewRetrieveCmd(), kbmemory.NewSyncIndexCmd(), kbmemory.NewMaintainCmd())
	return cmd
}

// newKBCmd is the one kb tree, identical in shape to bashy's front door.
func newKBCmd() *cobra.Command {
	cmd := kb.NewKBCmd()
	cmd.AddCommand(newKBRecallCmd(), newKBContextCmd(), newKBAskCmd(), newKBMemoryCmd())
	return cmd
}
