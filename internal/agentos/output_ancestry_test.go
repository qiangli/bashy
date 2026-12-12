// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"io"
	"os"
	"runtime"
	"testing"
)

// fakeTree is a process table: pid → parent and names.
type fakeTree map[int]outputProc

func (f fakeTree) lookup(pid int) (outputProc, bool) { p, ok := f[pid]; return p, ok }

func TestAncestorOwnsStreamOnlyWithoutHarnessBetween(t *testing.T) {
	prog := func(ppid int, names ...string) outputProc { return outputProc{ppid: ppid, names: names} }
	for _, tc := range []struct {
		name  string
		tree  fakeTree
		self  int
		owner int
		want  bool
	}{
		{"direct child", fakeTree{30: prog(10, "/bin/bashy", "bashy")}, 30, 10, true},
		{"agent shell, python, bashy", fakeTree{
			20: prog(10, "/usr/bin/python3", "python3", "/repo/scripts/dist.py"),
			30: prog(20, "/bin/bashy", "bashy", "git"),
		}, 30, 10, true},
		{"through sh and make", fakeTree{
			20: prog(10, "/bin/sh", "sh", "-c"),
			21: prog(20, "/usr/bin/make", "make"),
			30: prog(21, "/bin/bashy", "bashy"),
		}, 30, 10, true},
		{"terminal, native harness, tool shell", fakeTree{
			20: prog(10, "/Users/a/.local/share/claude/versions/2.1.3", "claude"),
			30: prog(20, "/bin/bashy", "bashy", "-c"),
		}, 30, 10, false},
		{"terminal, node harness, tool shell", fakeTree{
			20: prog(10, "/usr/bin/node", "node", "/usr/lib/node_modules/@anthropic-ai/claude-code/cli.js"),
			30: prog(20, "/bin/bashy", "bashy", "-c"),
		}, 30, 10, false},
		{"harness above a wrapper shell", fakeTree{
			20: prog(10, "/usr/bin/node", "node", "/opt/codex/bin/codex.js"),
			21: prog(20, "/bin/zsh", "zsh", "-c"),
			30: prog(21, "/bin/bashy", "bashy"),
		}, 30, 10, false},
		{"windows image name", fakeTree{
			20: prog(10, "Claude.EXE"),
			30: prog(20, "bashy.exe"),
		}, 30, 10, false},
		{"this bashy is named for a harness-like path", fakeTree{
			20: prog(10, "/usr/bin/python3", "python3", "x.py"),
			30: prog(20, "/work/codex-run/bin/bashy", "bashy"),
		}, 30, 10, true},
		{"script under a harness-named project is a program", fakeTree{
			20: prog(10, "/usr/bin/python3", "python3", "/work/claude-tools/scripts/build/dist.py"),
			30: prog(20, "/bin/bashy", "bashy"),
		}, 30, 10, true},
		{"owner is not an ancestor", fakeTree{
			20: prog(7, "/usr/bin/python3", "python3"),
			7:  prog(1, "/sbin/launchd"),
			30: prog(20, "/bin/bashy", "bashy"),
		}, 30, 10, false},
		{"unreadable process on the path", fakeTree{30: prog(20, "/bin/bashy")}, 30, 10, false},
		{"pid 1 proves nothing", fakeTree{30: prog(1, "/bin/bashy")}, 30, 1, false},
		{"cycle", fakeTree{30: prog(20, "a"), 20: prog(30, "b")}, 30, 10, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := outputAncestorOwns(tc.self, tc.owner, tc.tree.lookup); got != tc.want {
				t.Fatalf("outputAncestorOwns = %v, want %v", got, tc.want)
			}
		})
	}
}

// A harness sets marker variables for its tool shell; the digest the tool
// shell computes then differs from the one the terminal bashy recorded.
func TestEvidenceDigestChangesWhenAHarnessAddsMarkers(t *testing.T) {
	env := map[string]string{"PATH": "/bin", "BASHY_AGENTIC": "1"}
	get := func(k string) string { return env[k] }
	terminal := outputEvidenceDigest(get)
	if again := outputEvidenceDigest(get); again != terminal {
		t.Fatalf("digest is not stable: %q vs %q", terminal, again)
	}
	env["HOME"] = "/elsewhere" // not evidence
	if outputEvidenceDigest(get) != terminal {
		t.Fatal("a non-marker variable changed the evidence digest")
	}
	env["CLAUDECODE"] = "1"
	if outputEvidenceDigest(get) == terminal {
		t.Fatal("a harness marker did not change the evidence digest")
	}
}

func TestOutputParentRecord(t *testing.T) {
	for in, want := range map[string]struct {
		pid    int
		digest string
	}{
		"":            {0, ""},
		"4242":        {4242, ""},
		"4242:abcdef": {4242, "abcdef"},
		"x:abcdef":    {0, ""},
	} {
		if pid, digest := outputParentRecord(in); pid != want.pid || digest != want.digest {
			t.Fatalf("outputParentRecord(%q) = %d, %q", in, pid, digest)
		}
	}
}

// The platform probe, against the real process table: this test binary's
// parent is what the OS says it is, and the walk reaches it.
func TestProcessLookupReadsThisProcess(t *testing.T) {
	switch runtime.GOOS {
	case "linux", "darwin", "windows":
	default:
		t.Skip("no process-tree probe on " + runtime.GOOS)
	}
	lookup := outputProcessLookup()
	p, ok := lookup(os.Getpid())
	if !ok {
		t.Fatal("this process is unreadable")
	}
	if p.ppid != os.Getppid() {
		t.Fatalf("ppid = %d, want %d", p.ppid, os.Getppid())
	}
	if len(p.names) == 0 || p.names[len(p.names)-1] == "" {
		t.Fatalf("no program name: %q", p.names)
	}
	if !outputAncestorOwns(os.Getpid(), os.Getppid(), lookup) {
		t.Fatal("the real parent is not reached by the walk")
	}
	if _, ok := lookup(-1); ok {
		t.Fatal("a pid that cannot exist was readable")
	}
}

// The ancestor proof is consulted only with agent evidence, and turns an
// agent's pipe back into a data sink.
func TestAncestorBashyMakesAgentPipeData(t *testing.T) {
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer pr.Close()
	defer pw.Close()
	for _, tc := range []struct {
		name     string
		agent    bool
		ancestor bool
		sink     io.Writer
		visible  bool
	}{
		{"agent pipe, bashy ancestor", true, true, pw, false},
		{"agent pipe, harness between", true, false, pw, true},
		{"no agent: the tree is not read", false, true, pw, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setOutputEvidence(t, tc.agent)
			asked := false
			outputAncestorIsBashy = func() bool { asked = true; return tc.ancestor }
			home := "/Users/alice-fixture"
			r, err := newShellOutputReducer(tc.sink, tc.sink, []string{"BASHY_HOME=" + t.TempDir(), "HOME=" + home})
			if err != nil {
				t.Fatal(err)
			}
			if _, _, captured := r.wrapSinks(tc.sink, tc.sink); captured != tc.visible {
				t.Fatalf("captured = %v, want %v", captured, tc.visible)
			}
			if asked != tc.agent {
				t.Fatalf("process tree consulted = %v with agent = %v", asked, tc.agent)
			}
			if owned := tc.agent && tc.ancestor; owned != (r.home == "") && runtime.GOOS != "windows" {
				t.Fatalf("home = %q with owning ancestor = %v", r.home, owned)
			}
		})
	}
}
