// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/qiangli/yoke/pkg/fleet"
)

// Stage 0 asks one question of a nested bashy: does a bashy ANCESTOR own the
// stream a model reads, so that this process writes data for a program? The
// direct-parent test (outputParentIsBashy) answers it for `$("$BASHY" …)`. It
// does not answer it for agent shell → python → `bashy git ls-files -z`: the
// parent is python, the reader is python, and the masked bytes broke the
// reader (story 4207, follow-up to a12e6629a03a).
//
// The recording bashy therefore exports its pid together with a digest of the
// harness evidence it started under, and a nested bashy proves two things
// before it calls its output data:
//
//  1. the recorded pid is one of its ancestors, and
//  2. no agent harness sits between the two.
//
// The second is what keeps bashy terminal → agent CLI → tool shell masked:
// the variable is inherited through the CLI, the terminal IS an ancestor, and
// the tool shell's pipe is still read by a model. A harness in between is
// recognized two independent ways, either of which is enough:
//
//   - by the evidence it adds: it sets marker variables for its tool shell, so
//     the digest this process computes differs from the one recorded;
//   - by what it is: a process on the path whose executable or script is a
//     known agent CLI. This is the one that holds when both levels run under
//     the same harness (an agent's shell starting `bashy weave`, which starts
//     a worker CLI: every marker is identical).
//
// Everything unproved — an unreadable process table, a pid that is not an
// ancestor, a missing digest — is not data, and the output is masked as before.
// BASHY_OUTPUT_REDUCE=raw remains the explicit switch.

// outputProc is what the walk needs to know about one process.
type outputProc struct {
	ppid int
	// names are the spellings that identify the program: its executable path
	// and the first arguments (an interpreter's script is argv[1]).
	names []string
}

// outputAncestryDepth bounds the walk; a longer chain is unproved.
const outputAncestryDepth = 64

// outputHarnessNames are the agent CLIs recognized on the process path: the
// tools fleet's recognition markers name, plus harnesses that set no marker
// of their own. A name here only ever turns masking back ON.
var outputHarnessNames = []string{
	"claude", "codex", "gemini", "goose", "opencode", "cline", "hermes",
	"kimi", "openclaw", "aider", "amp", "cursor-agent", "copilot", "qwen",
	"crush", "droid", "auggie",
}

// outputHarnessProcess reports whether a process's names identify an agent
// CLI. A path component matches when it is a harness name or starts with one
// followed by "-" (`@anthropic-ai/claude-code/cli.js`, `gemini-cli`). The
// executable path is matched whole (a versioned install keeps the name in a
// directory: …/claude/versions/2.1.3); arguments only by their last two
// components, so a script merely stored under a project named for a harness
// is still a program.
func outputHarnessProcess(p outputProc) bool {
	for i, name := range p.names {
		parts := strings.FieldsFunc(name, func(r rune) bool { return r == '/' || r == '\\' })
		if i > 0 && len(parts) > 2 {
			parts = parts[len(parts)-2:]
		}
		for _, part := range parts {
			part = strings.ToLower(strings.TrimPrefix(part, "@"))
			for _, ext := range []string{".exe", ".cmd", ".js", ".mjs", ".cjs", ".py"} {
				part = strings.TrimSuffix(part, ext)
			}
			for _, h := range outputHarnessNames {
				if part == h || strings.HasPrefix(part, h+"-") {
					return true
				}
			}
		}
	}
	return false
}

// outputAncestorOwns walks from self toward the root. It is true only when
// owner is reached through processes that are all readable and none of which
// is a harness. lookup reports a process's validated parent and names.
func outputAncestorOwns(self, owner int, lookup func(int) (outputProc, bool)) bool {
	if owner <= 1 || self <= 1 || self == owner {
		return false // pid 1 is everyone's ancestor and proves nothing
	}
	cur := self
	for depth := 0; depth < outputAncestryDepth; depth++ {
		p, ok := lookup(cur)
		if !ok || p.ppid <= 1 || p.ppid == cur {
			return false
		}
		if cur != self && outputHarnessProcess(p) {
			return false
		}
		if p.ppid == owner {
			return true
		}
		cur = p.ppid
	}
	return false
}

// outputEvidenceDigest summarizes the harness markers in the environment. The
// recording bashy and a nested one compute the same value exactly when no
// process between them added, removed or changed a marker.
func outputEvidenceDigest(getenv func(string) string) string {
	names := append([]string(nil), fleet.MarkerEnvs()...)
	sort.Strings(names)
	h := sha256.New()
	for _, name := range names {
		if v := getenv(name); v != "" {
			h.Write([]byte(name + "=" + v + "\x00"))
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// outputParentRecord splits the inherited value into pid and evidence digest.
// A bare pid (no digest) still identifies a direct parent.
func outputParentRecord(v string) (pid int, digest string) {
	head, digest, _ := strings.Cut(v, ":")
	pid, err := strconv.Atoi(head)
	if err != nil {
		return 0, ""
	}
	return pid, digest
}

// outputInheritedParent is the record this process was started with, read
// before MarkOutputParent replaces it with this process's own.
var outputInheritedParent string

// outputAncestorIsBashy is the lazy, once-per-process ancestor decision. Only
// a shell with agent evidence asks: without it a pipe is data already, and a
// process-table read is not free on every start. A variable so a test states
// the answer instead of inheriting the tree that happens to run it.
var outputAncestorIsBashy = sync.OnceValue(func() bool {
	owner, digest := outputParentRecord(outputInheritedParent)
	if owner <= 1 || digest == "" || digest != outputEvidenceDigest(os.Getenv) {
		return false
	}
	return outputAncestorOwns(os.Getpid(), owner, outputProcessLookup())
})
