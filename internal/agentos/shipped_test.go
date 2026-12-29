// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/qiangli/bashy/internal/agentos/adapterembed"
	"github.com/qiangli/bashy/internal/agentos/adapterembed/layout"
	coretool "github.com/qiangli/coreutils/tool"
	"github.com/qiangli/yoke/pkg/fleet"
)

// Every test here is TestShipped…: the recorded verify runs `-run Shipped`.

// shippedTestChildEnv makes every child of a shipped test this binary acting
// as bashy (main_test.go), so a register.sh and its own `commands add` run.
const shippedTestChildEnv = "BASHY_TEST_SHIPPED_CHILD"

// shippedTestHome isolates one test: its own ring, BASHY_HOME and cache,
// and the test binary standing in for bashy in every child it starts.
func shippedTestHome(t *testing.T) string {
	t.Helper()
	ringDir(t)
	home := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	t.Setenv(shippedTestChildEnv, "1")
	t.Setenv("BASHY_HINTS", "off")
	return home
}

// shippedFakeCheckout points the fallback at a release-source stand-in
// holding one register.sh for NAME with the given body, and forbids any
// network fetch.
func shippedFakeCheckout(t *testing.T, rel, body string) string {
	t.Helper()
	checkout := t.TempDir()
	script := filepath.Join(checkout, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	oldCheckout, oldFetch := shippedCheckout, shippedSourceFetch
	shippedCheckout = func(home, want string) (string, error) {
		if want != rel {
			t.Errorf("checkout asked for %s, want %s", want, rel)
		}
		return checkout, nil
	}
	shippedSourceFetch = func(string) error { t.Fatal("the fallback must not fetch here"); return nil }
	t.Cleanup(func() { shippedCheckout, shippedSourceFetch = oldCheckout, oldFetch })
	return checkout
}

// shippedEchoRegister is a register.sh in the shipped shape that registers
// NAME as a shell echo, so running it proves which record ran.
func shippedEchoRegister(name, echo string, extra string) string {
	return "#!/usr/bin/env bash\nset -euo pipefail\nrunner=${BASHY_BIN:-bashy}\n" +
		"\"$runner\" commands add " + name + " --force --set exec.0=" + shPathOrSh() + " --set exec.1=-c --set 'exec.2=echo " + echo + " \"$@\"' --set exec.3=" + name +
		" --set effects.0=pure >/dev/null\n" + extra
}

func shPathOrSh() string {
	if runtime.GOOS == "windows" {
		return "sh"
	}
	return "/bin/sh"
}

// captureShippedDispatch runs `bashy NAME args…` through the real front door
// and returns stdout, stderr and the exit status.
func captureShippedDispatch(t *testing.T, name string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	return captureShipped(t, func() (code int) {
		oldArgs := os.Args
		os.Args = append([]string{"bashy", name}, args...)
		frontDoorObserving.Store(true)
		defer func() {
			frontDoorObserving.Store(false)
			os.Args = oldArgs
		}()
		code = -1
		func() {
			defer func() {
				v := recover()
				if v == nil {
					return
				}
				c, ok := v.(frontDoorExit)
				if !ok {
					panic(v)
				}
				code = int(c)
			}()
			dispatch()
		}()
		return code
	})
}

func captureShipped(t *testing.T, fn func() int) (stdout, stderr string, code int) {
	t.Helper()
	origOut, origErr := os.Stdout, os.Stderr
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout, os.Stderr = outW, errW
	var outBuf, errBuf bytes.Buffer
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); _, _ = io.Copy(&outBuf, outR) }()
	go func() { defer wg.Done(); _, _ = io.Copy(&errBuf, errR) }()
	code = fn()
	os.Stdout, os.Stderr = origOut, origErr
	_ = outW.Close()
	_ = errW.Close()
	wg.Wait()
	return outBuf.String(), errBuf.String(), code
}

// The index is derived from the shipped tree and the binary's embedded copy
// of it: every register.sh is embedded byte-identical, its names are read
// in a shape the parser knows, and every DEFAULT_COMMANDS row and adapted
// verb is present. A fixture is never indexed.
func TestShippedIndexMatchesSourceTree(t *testing.T) {
	root, ok := findBashySourceRoot(".")
	if !ok {
		t.Fatal("cannot locate bashy source root")
	}
	idx := shippedTools()
	registerIdx := shippedRegisterIndex()
	seenOnDisk := map[string]bool{}
	err := filepath.WalkDir(filepath.Join(root, "bundled"), func(p string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if filepath.Base(p) != "register.sh" {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
		if !layout.IsShippedRegisterScript(relSlash) {
			for _, n := range registerScriptNames(raw) {
				if _, indexed := idx[n]; indexed {
					t.Errorf("%s is a fixture, yet its name %q is in the shipped index", relSlash, n)
				}
			}
			return nil
		}
		seenOnDisk[relSlash] = true
		embedded, err := fs.ReadFile(adapterembed.FS, relSlash)
		if err != nil {
			t.Errorf("%s is not embedded (run `go generate ./internal/agentos/adapterembed`)", relSlash)
			return nil
		}
		if !bytes.Equal(embedded, raw) {
			t.Errorf("embedded %s drifted from the source tree (run `go generate ./internal/agentos/adapterembed`)", relSlash)
		}
		names := registerIdx[relSlash]
		registers := bytes.Contains(raw, []byte("commands add"))
		if registers && len(names) == 0 {
			t.Errorf("%s registers commands in a shape registerScriptNames cannot read; teach shipped.go the shape", relSlash)
		}
		if !registers && len(names) != 0 {
			t.Errorf("%s registers no command, yet the parser found %v", relSlash, names)
		}
		for _, n := range names {
			tool, ok := idx[n]
			if !ok {
				t.Errorf("%s registers %q but the index lacks it", relSlash, n)
				continue
			}
			if tool.Kind != shippedRegister {
				// A name two mechanisms claim resolves by the front door's
				// own precedence; say so rather than hide it.
				t.Logf("%s: %q is also a %s tool (%s); that mechanism wins", relSlash, n, tool.Kind, tool.Source)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(seenOnDisk) == 0 {
		t.Fatal("no bundled/**/register.sh found in the source tree")
	}
	for rel := range registerIdx {
		if !seenOnDisk[rel] {
			t.Errorf("embedded %s is no longer in the source tree (run `go generate ./internal/agentos/adapterembed`)", rel)
		}
	}
	asked := shippedOutReasons()
	defaults := embeddedDefaultCommands()
	if len(defaults) == 0 {
		t.Fatal("no DEFAULT_COMMANDS rows in the embedded bashy-defaults.bsh")
	}
	for n, rel := range defaults {
		if asked[n] != "" {
			continue
		}
		tool, ok := idx[n]
		if !ok {
			t.Errorf("DEFAULT_COMMANDS row %q is not in the shipped index", n)
		} else if tool.Kind == shippedRegister {
			t.Errorf("DEFAULT_COMMANDS row %q resolved to a register.sh (%s), want the defaults row %s", n, tool.Source, rel)
		}
	}
	for n := range adaptedVerbs {
		if tool, ok := idx[n]; !ok || tool.Kind != shippedAdapter {
			t.Errorf("adapted verb %q is not in the shipped index as an adapter", n)
		}
	}
	for _, src := range []string{"bundled/desk/viewer/register.sh"} {
		if len(registerIdx[src]) == 0 {
			t.Errorf("%s yields no names", src)
		}
	}
	for want, src := range map[string]string{"viewer": "bundled/desk/viewer/register.sh", "transcribe-whisper": "examples/transcribe/adapters/register.sh"} {
		if got := shippedRegisterPathOf(want); got != src {
			t.Errorf("%s derived from %q, want %s", want, got, src)
		}
	}
	extIdx := externalExampleIndex()
	for src := range shippedOperatorOnly {
		found := false
		for _, tool := range extIdx {
			if tool.Source == src {
				found = true
				break
			}
		}
		if !found {
			if _, ok := registerIdx[src]; !ok {
				t.Errorf("shippedOperatorOnly names %s, which is not a shipped register.sh", src)
			}
		}
	}
}

// Table-driven over every shipped name: each resolves to a runnable tool
// (an adapter with its embedded script) or a registrable one (its mechanism
// file is in the source tree). A tool that cannot be set up unattended is
// named here with the reason, never dropped.
func TestShippedEveryNameResolvesOrIsRegistrable(t *testing.T) {
	root, ok := findBashySourceRoot(".")
	if !ok {
		t.Fatal("cannot locate bashy source root")
	}
	names := shippedNames()
	if len(names) < 100 {
		t.Fatalf("only %d shipped names; the index lost a source", len(names))
	}
	// Verify every generated examples-index.txt matches a fresh scan when examples/ is filled.
	if generated, err := layout.GenerateExamplesIndex(root); err != nil {
		t.Fatalf("GenerateExamplesIndex: %v", err)
	} else if generated != "" {
		embedded, rerr := fs.ReadFile(adapterembed.FS, "examples-index.txt")
		if rerr != nil {
			t.Fatalf("read embedded examples-index.txt: %v", rerr)
		}
		if string(embedded) != generated {
			t.Fatalf("embedded examples-index.txt drifted from examples/ (run `go generate ./internal/agentos/adapterembed`)")
		}
	}
	// Verify every rc.61 shipped tool name is still known (zero silent losses):
	// it is set up on first use, or its line in examples-scope.txt says why not
	// and the person is told how to set it up.
	raw, err := os.ReadFile(filepath.Join("testdata", "rc61-shipped-names.txt"))
	if err != nil {
		t.Fatalf("read testdata/rc61-shipped-names.txt: %v", err)
	}
	idx := shippedTools()
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		name, _, _ := strings.Cut(strings.TrimSpace(line), "|")
		if name == "" {
			continue
		}
		if _, ok := idx[name]; !ok {
			if _, told := shippedOnRequest(name); !told {
				t.Errorf("rc.61 shipped name %q is missing from shippedTools()", name)
			}
		}
	}
	for _, name := range names {
		tool := shippedTools()[name]
		t.Run(name, func(t *testing.T) {
			switch tool.Kind {
			case shippedAdapter:
				folder, entry, ok := lookupAdaptedVerb(name)
				if !ok {
					t.Fatalf("adapted verb %s is not in adaptedVerbs", name)
				}
				if folder == "optional" {
					if coretool.Lookup(name) == nil && !hasLinkedOptionalExt(name) {
						t.Fatalf("optional adapter %s/%s is neither linked in tool.Lookup nor hasLinkedOptionalExt", folder, entry)
					}
				} else if _, err := fs.Stat(adapterembed.FS, folder+"/"+entry+"/"+entry+".bsh"); err != nil {
					t.Fatalf("adapter %s/%s has no embedded script: %v", folder, entry, err)
				}
				if _, ok := lookupShippedTool(name); ok {
					t.Fatalf("%s dispatches as an adapter before the fallback; lookupShippedTool must not claim it", name)
				}
			case shippedDefault:
				if strings.HasPrefix(tool.Source, "examples/") {
					// Lives in dhnt/examples and is fetched at runtime on first use.
					if !strings.HasSuffix(tool.Source, ".bsh") {
						t.Fatalf("DEFAULT_COMMANDS row %s has unexpected examples path %s", name, tool.Source)
					}
					return
				}
				if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(tool.Source))); err != nil {
					t.Fatalf("DEFAULT_COMMANDS row %s names %s, which is not in the source tree", name, tool.Source)
				}
				if got := shippedSetupCommand(tool, ""); got != "bashy-defaults apply" {
					t.Fatalf("setup command %q, want bashy-defaults apply", got)
				}
			case shippedRegister:
				if strings.HasPrefix(tool.Source, "examples/") {
					// Lives in dhnt/examples and is fetched at runtime on first use.
					if !strings.HasSuffix(tool.Source, ".sh") && !strings.HasSuffix(tool.Source, ".bsh") {
						t.Fatalf("%s has unexpected examples path %s", name, tool.Source)
					}
					return
				}
				if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(tool.Source))); err != nil {
					t.Fatalf("%s names %s, which is not in the source tree", name, tool.Source)
				}
				if reason, operator := shippedOperatorOnly[tool.Source]; operator {
					t.Logf("%s cannot be set up unattended: %s (%s)", name, reason, tool.Source)
				}
			default:
				t.Fatalf("unknown kind %q", tool.Kind)
			}
			if holder, reserved := reservedCommandName(name); reserved && tool.Kind == shippedRegister {
				// The front door resolves the shipped verb first, so the
				// register.sh is only ever run by hand, under another name.
				t.Logf("%s cannot be set up by name: bashy already ships %s under it; %s registers under the name given as its argument", name, holder, tool.Source)
				if _, ok := lookupShippedTool(name); ok {
					t.Fatalf("%s resolves to a shipped verb yet the fallback claims it", name)
				}
			}
		})
	}
}

// S-01 + S-02: a shipped, unregistered name is set up from the release
// source and runs with its arguments; the second call finds the record and
// runs as any registered command does, with no setup.
func TestShippedUnregisteredRunsThenRegisteredRunsAsBefore(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the echo record uses /bin/sh")
	}
	shippedTestHome(t)
	shippedFakeCheckout(t, "bundled/board/register.sh", shippedEchoRegister("board", "board-ran", ""))

	stdout, stderr, code := captureShippedDispatch(t, "board", "--plain", "x")
	if code != 0 {
		t.Fatalf("first run exited %d\nstdout: %s\nstderr: %s", code, stdout, stderr)
	}
	if stdout != "board-ran --plain x\n" {
		t.Errorf("first run stdout %q, want the tool's own output only", stdout)
	}
	if !strings.Contains(stderr, "board is shipped with bashy but not registered; setting it up from the release source") {
		t.Errorf("first run stderr lacks the one-line setup notice:\n%s", stderr)
	}
	if _, ok := registeredLookup("board"); !ok {
		t.Fatal("board is not registered after the first run")
	}

	stdout, stderr, code = captureShippedDispatch(t, "board", "again")
	if code != 0 || stdout != "board-ran again\n" {
		t.Fatalf("second run: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if strings.Contains(stderr, "setting it up") {
		t.Errorf("second run set the tool up again:\n%s", stderr)
	}
}

// S-03: the user's own record for a shipped name wins; nothing is fetched,
// nothing is overwritten.
func TestShippedUserRecordWins(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the echo record uses /bin/sh")
	}
	shippedTestHome(t)
	oldCheckout := shippedCheckout
	shippedCheckout = func(string, string) (string, error) {
		t.Fatal("the user's record must win before any source lookup")
		return "", nil
	}
	t.Cleanup(func() { shippedCheckout = oldCheckout })
	writeRecord(t, fleet.Command{Name: "board", Exec: []string{"/bin/sh", "-c", `echo mine "$@"`, "board"}, Effects: []string{"pure"}})

	stdout, stderr, code := captureShippedDispatch(t, "board", "1")
	if code != 0 || stdout != "mine 1\n" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if strings.Contains(stderr, "shipped with bashy") {
		t.Errorf("setup notice printed although the user's record exists:\n%s", stderr)
	}
	rec, _ := registeredLookup("board")
	if rec.Exec[2] != `echo mine "$@"` {
		t.Errorf("the user's record was changed: %v", rec.Exec)
	}
}

// S-04: an unknown name keeps today's message and exit 127.
func TestShippedUnknownNameIs127(t *testing.T) {
	shippedTestHome(t)
	if _, ok := lookupShippedTool("nope-xyz"); ok {
		t.Fatal("nope-xyz is in the shipped index")
	}
	stdout, stderr, code := captureShippedDispatch(t, "nope-xyz")
	if code != 127 || stdout != "" || !strings.HasSuffix(strings.TrimSpace(stderr), "nope-xyz: command not found") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

// A certification run measures the host: no shipped tool is set up there.
func TestShippedCertProfileKeeps127(t *testing.T) {
	shippedTestHome(t)
	t.Setenv("VSC_PROFILE", "cert")
	if _, ok := lookupShippedTool("board"); ok {
		t.Fatal("cert profile still resolves a shipped tool")
	}
	_, stderr, code := captureShippedDispatch(t, "board")
	if code != 127 || !strings.Contains(stderr, "board: command not found") {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
}

// A record that appears while setup is under way wins: the ring is checked
// again under the lock, and the mechanism never runs.
func TestShippedRecordAppearingDuringSetupWins(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the echo record uses /bin/sh")
	}
	shippedTestHome(t)
	checkout := shippedFakeCheckout(t, "bundled/board/register.sh", shippedEchoRegister("board", "board-ran", ""))
	oldCheckout := shippedCheckout
	shippedCheckout = func(string, string) (string, error) {
		// Another process registers it between the index hit and the lock.
		writeRecord(t, fleet.Command{Name: "board", Exec: []string{"/bin/sh", "-c", `echo theirs "$@"`, "board"}, Effects: []string{"pure"}})
		return checkout, nil
	}
	t.Cleanup(func() { shippedCheckout = oldCheckout })
	oldMech := shippedRunMechanism
	shippedRunMechanism = func(shippedTool, string, io.Writer) error {
		t.Error("the mechanism ran although a record appeared")
		return nil
	}
	t.Cleanup(func() { shippedRunMechanism = oldMech })

	stdout, stderr, code := captureShippedDispatch(t, "board", "z")
	if code != 0 || stdout != "theirs z\n" || !strings.Contains(stderr, "registered meanwhile") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

// A failed setup exits non-zero, names the cause and the command that fixes
// it, and leaves no half-made registration.
func TestShippedFailedSetupLeavesNoRegistration(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the echo record uses /bin/sh")
	}
	shippedTestHome(t)
	checkout := shippedFakeCheckout(t, "bundled/board/register.sh", shippedEchoRegister("board", "board-ran", "echo 'skill add refused' >&2\nexit 3\n"))

	stdout, stderr, code := captureShippedDispatch(t, "board")
	if code == 0 || stdout != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	for _, want := range []string{"skill add refused", "setup failed: register.sh exited 3", "to retry by hand: bashy " + filepath.Join(checkout, "bundled", "board", "register.sh")} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr lacks %q:\n%s", want, stderr)
		}
	}
	if _, ok := registeredLookup("board"); ok {
		t.Error("the failed setup left board registered")
	}
}

// A DEFAULT_COMMANDS row is set up by the mechanism it already has,
// bashy-defaults apply, and then runs through the same registered path.
func TestShippedDefaultRowUsesBashyDefaults(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the echo record uses /bin/sh")
	}
	shippedTestHome(t)
	tool, ok := lookupShippedTool("inventory")
	if !ok || tool.Kind != shippedDefault || tool.Source != "examples/inventory/inventory.bsh" {
		t.Fatalf("inventory resolved to %+v", tool)
	}
	shippedFakeCheckout(t, tool.Source, "#!/usr/bin/env bash\necho stand-in\n")
	oldMech := shippedRunMechanism
	var ran []string
	shippedRunMechanism = func(tl shippedTool, checkout string, w io.Writer) error {
		ran = append(ran, shippedSetupCommand(tl, checkout))
		io.WriteString(w, "bashy-defaults: inventory: registered from the source pin\n")
		writeRecord(t, fleet.Command{Name: "inventory", Exec: []string{"/bin/sh", "-c", `echo inventory-ran "$@"`, "inventory"}, Effects: []string{"pure"}})
		return nil
	}
	t.Cleanup(func() { shippedRunMechanism = oldMech })

	stdout, stderr, code := captureShippedDispatch(t, "inventory", "--json")
	if code != 0 || stdout != "inventory-ran --json\n" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	if !slices.Equal(ran, []string{"bashy-defaults apply"}) {
		t.Errorf("mechanism ran %v, want bashy-defaults apply once", ran)
	}
	if !strings.Contains(stderr, "registered from the source pin") {
		t.Errorf("setup output did not reach stderr:\n%s", stderr)
	}
}

// Two first runs at the same time: one registers, the other waits on the
// lock and then runs the record; both succeed.
func TestShippedConcurrentFirstRunsRegisterOnce(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the echo record uses /bin/sh")
	}
	home := shippedTestHome(t)
	counter := filepath.Join(home, "runs")
	shippedFakeCheckout(t, "bundled/board/register.sh",
		"#!/usr/bin/env bash\nset -euo pipefail\nsleep 1\necho run >> "+counter+"\n"+
			"\"${BASHY_BIN:-bashy}\" commands add board --force --set exec.0=/bin/sh --set exec.1=-c --set 'exec.2=echo board-ran' --set effects.0=pure >/dev/null\n")
	tool, _ := lookupShippedTool("board")
	var wg sync.WaitGroup
	codes := make([]int, 2)
	_, stderr, _ := captureShipped(t, func() int {
		for i := range codes {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				codes[i] = runShippedTool(tool, nil)
			}(i)
		}
		wg.Wait()
		return 0
	})
	if codes[0] != 0 || codes[1] != 0 {
		t.Fatalf("exit codes %v\n%s", codes, stderr)
	}
	runs, _ := os.ReadFile(counter)
	if got := strings.Count(string(runs), "run"); got != 1 {
		t.Errorf("register.sh ran %d times, want once:\n%s", got, stderr)
	}
	if !strings.Contains(stderr, "registered meanwhile") {
		t.Errorf("the waiting run did not report the record it found:\n%s", stderr)
	}
}

// A tool whose register.sh needs an operator argument stays in the index:
// its first use says why and names the command, and exits non-zero.
func TestShippedOperatorOnlyToolNamesItsCommand(t *testing.T) {
	shippedTestHome(t)
	oldCheckout := shippedCheckout
	shippedCheckout = func(string, string) (string, error) {
		t.Fatal("no source lookup for an operator-only tool")
		return "", nil
	}
	t.Cleanup(func() { shippedCheckout = oldCheckout })
	stdout, stderr, code := captureShippedDispatch(t, "transcribe-webm-opus")
	if code != 1 || stdout != "" {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
	for _, want := range []string{"transcribe-webm-opus is shipped with bashy but not registered", "absolute path", "examples/transcribe/webm-opus/register.sh ARG"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr lacks %q:\n%s", want, stderr)
		}
	}
}

// Bashy's managed Go reaches a child as `go` when the host has none, through
// one shim that execs this bashy; a host go is never shadowed.
func TestShippedManagedGoShim(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shim body is POSIX sh here")
	}
	home := shippedTestHome(t)
	hostBin := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(hostBin, 0o755); err != nil {
		t.Fatal(err)
	}

	env := withManagedGo([]string{"HOME=/nonexistent", "PATH=" + hostBin})
	var pathValue string
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok {
			pathValue = v
		}
	}
	shimDir := filepath.Join(home, "managed-go", "bin")
	if !strings.HasPrefix(pathValue, hostBin+string(os.PathListSeparator)) || !strings.HasSuffix(pathValue, shimDir) {
		t.Fatalf("PATH %q: want the host dirs first and the shim dir %s last", pathValue, shimDir)
	}
	body, err := os.ReadFile(filepath.Join(shimDir, "go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), shellQuote(bashySelfPath())+" go \"$@\"") {
		t.Errorf("shim does not exec this bashy's go:\n%s", body)
	}
	if !isExecutableFile(filepath.Join(shimDir, "go")) {
		t.Error("shim is not executable")
	}
	// $BASHY_HOME/shims is first on every agent session's PATH; a go there
	// would shadow the host toolchain.
	if _, err := os.Lstat(filepath.Join(home, "shims", "go")); !os.IsNotExist(err) {
		t.Errorf("a go shim was written to the agent session shims directory: %v", err)
	}

	if err := os.WriteFile(filepath.Join(hostBin, "go"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := withManagedGo([]string{"PATH=" + hostBin}); !slices.Equal(got, []string{"PATH=" + hostBin}) {
		t.Errorf("a host go was shadowed or the env changed: %v", got)
	}
}

// The parser reads every shape the shipped scripts use, and nothing else.
func TestShippedRegisterScriptNamesShapes(t *testing.T) {
	cases := map[string]struct {
		script   string
		siblings map[string][]byte
		want     []string
	}{
		"literal":       {script: `"$runner" commands add board \` + "\n  --set x=y\n", want: []string{"board"}},
		"default param": {script: "name=${1:-viewer}\n\"$runner\" commands add \"$name\" --force\n", want: []string{"viewer"}},
		"assignment":    {script: "name=ntfy\n\"$runner\" commands add \"$name\" --force\n", want: []string{"ntfy"}},
		"for spec": {script: "for spec in a-read:email.read:read b-send:email.send:send; do\n  IFS=: read -r name role effects <<< \"$spec\"\n  \"$runner\" commands add \"$name\" --force\ndone\n",
			want: []string{"a-read", "b-send"}},
		"wrapper fn": {script: "add() {\n    name=$1 role=$2\n    shift 2\n    \"$BASHY_BIN\" commands add \"$name\" \"$@\"\n}\nadd first acquire\nadd second decode\n",
			want: []string{"first", "second"}},
		"yaml loop": {script: "actions=$(read_actions \"$here/actions.yaml\" false)\nsites=$(read_watch \"$here/watch.yaml\")\nwhile IFS=$'\\t' read -r name method path; do\n  \"$runner\" commands add \"$name\" --set a=b\ndone <<< \"$actions\"\n",
			siblings: map[string][]byte{"actions.yaml": []byte("- name: elf-check\n  method: GET\n- name: elf-wipe\n"), "watch.yaml": []byte("- name: shop\n")},
			want:     []string{"elf-check", "elf-wipe"}},
		"app only":     {script: "\"$runner\" app add hello-world --type shaped\n", want: nil},
		"not a name":   {script: "\"$runner\" commands add \"$weird\"\n", want: nil},
		"uppercase no": {script: "\"$runner\" commands add Board\n", want: nil},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got := registerScriptNamesWith([]byte(c.script), c.siblings)
			if !slices.Equal(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

// A name marked "out" in examples-scope.txt is not set up on first use. The
// person reads why, and the one command that sets it up. A record of their
// own runs as before.
func TestShippedOutNamesAreSetUpOnlyOnRequest(t *testing.T) {
	shippedTestHome(t)
	oldFetch := shippedSourceFetch
	shippedSourceFetch = func(string) error { t.Fatal("nothing may be fetched"); return nil }
	t.Cleanup(func() { shippedSourceFetch = oldFetch })
	rows, _ := fs.ReadFile(adapterembed.FS, defaultsScriptRel)
	defaults := embeddedDefaultCommands()
	reasons := shippedOutReasons()
	if len(reasons) < 30 {
		t.Fatalf("only %d names are marked out", len(reasons))
	}
	for name, why := range reasons {
		_, row := defaults[name]
		setup := "examples/"
		if row {
			setup = "bashy bashy-defaults apply --only " + name
		}
		if row != bytes.Contains(rows, []byte("\n+"+name+"|")) {
			t.Errorf("%s is marked out, but its row in bashy-defaults has no +", name)
		}
		stdout, stderr, code := captureShippedDispatch(t, name, "x")
		if code != 127 || stdout != "" || !strings.Contains(stderr, why) || !strings.Contains(stderr, setup) {
			t.Errorf("%s: code=%d stdout=%q stderr=%q", name, code, stdout, stderr)
		}
	}
	for line := range strings.SplitSeq(string(rows), "\n") {
		if name, _, ok := strings.Cut(strings.TrimPrefix(line, "+"), "|"); ok && strings.HasPrefix(line, "+") && reasons[name] == "" {
			t.Errorf("+%s in bashy-defaults has no \"out\" line with its reason in examples-scope.txt", name)
		}
	}
	// paid-work needs these two for its outside venues: its person reads the way.
	for _, name := range []string{"freelancer", "paypal"} {
		if why, _ := shippedOnRequest(name); !strings.Contains(why, "examples/"+name+"/register.sh") {
			t.Errorf("%s does not name its setup: %q", name, why)
		}
	}
	if runtime.GOOS == "windows" {
		return
	}
	writeRecord(t, fleet.Command{Name: "paypal", Exec: []string{"/bin/sh", "-c", `echo mine "$@"`, "paypal"}, Effects: []string{"pure"}})
	if stdout, stderr, code := captureShippedDispatch(t, "paypal", "1"); code != 0 || stdout != "mine 1\n" {
		t.Errorf("registered paypal: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}
