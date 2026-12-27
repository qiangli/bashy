// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

//go:build e2e

package agentos

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"

	"github.com/qiangli/yoke/pkg/fleet"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/qiangli/yoke/pkg/reduce"
)

var (
	standaloneBashOnce sync.Once
	standaloneBashBin  string
	standaloneBashErr  error
)

func standaloneBashBinary(t *testing.T) string {
	t.Helper()
	standaloneBashOnce.Do(func() {
		root, ok := findBashySourceRoot(mustGetwd())
		if !ok {
			standaloneBashErr = os.ErrNotExist
			return
		}
		standaloneBashBin = filepath.Join(os.TempDir(), "bashy-e2e-standalone-bash")
		if runtime.GOOS == "windows" {
			standaloneBashBin += ".exe"
		}
		cmd := exec.Command("go", "build", "-o", standaloneBashBin, "github.com/qiangli/bash/cmd/bash")
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			standaloneBashErr = fmt.Errorf("build cmd/bash: %w (%d diagnostic bytes)", err, len(out))
		}
	})
	if standaloneBashErr != nil {
		t.Fatal(standaloneBashErr)
	}
	return standaloneBashBin
}

func isolatedOutputEnv(home string, entries ...string) []string {
	drop := map[string]bool{
		"BASHY_AGENTIC": true, "BASHY_HOME": true,
		"BASHY_OUTPUT_REDUCE": true, "VSC_PROFILE": true,
		"HOME": true, "BASHY_OUTPUT_PARENT": true,
	}
	// A harness marker inherited from whoever runs the tests is agent evidence;
	// each case states its own (BASHY_AGENTIC) instead.
	for _, name := range fleet.MarkerEnvs() {
		drop[name] = true
	}
	env := make([]string, 0, len(os.Environ())+len(entries)+1)
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if !drop[name] {
			env = append(env, entry)
		}
	}
	env = append(env, "BASHY_HOME="+home)
	return append(env, entries...)
}

func TestE2EOutputStage0CanonicalizesHomeInEveryActivationMode(t *testing.T) {
	fixtureHome := filepath.Join(t.TempDir(), "alice")
	unsafeHome := string(filepath.Separator)
	source := `printf 'out=%s\n' "$HOME"; printf 'err=%s\n' "$HOME" >&2`
	wantOut, wantErr := []byte("out=$HOME\n"), []byte("err=$HOME\n")
	for _, tc := range []struct {
		name string
		env  []string
		args []string
	}{
		{"under-budget", []string{"BASHY_OUTPUT_REDUCE=on"}, []string{"-c", source}},
		{"agentic-alone", []string{"BASHY_AGENTIC=1"}, []string{"-c", source}},
		{"rollback-off-agentic", []string{"BASHY_AGENTIC=1", "BASHY_OUTPUT_REDUCE=off"}, []string{"-c", source}},
		{"explicit-opt-in", []string{"BASHY_OUTPUT_REDUCE=on"}, []string{"-c", source}},
		// --full stands Stage 1 down; what a model reads is still canonical.
		{"rollback-full", []string{"BASHY_AGENTIC=1", "BASHY_OUTPUT_REDUCE=on"}, []string{"--full", "-c", source}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := isolatedOutputEnv(t.TempDir(), append(tc.env, "HOME="+fixtureHome)...)
			out, errOut, code := runOutputTranscript(t, env, tc.args...)
			if code != 0 {
				t.Fatalf("exit=%d stdout=%q stderr=%q", code, out, errOut)
			}
			requireExactBytes(t, "stdout", out, wantOut)
			requireExactBytes(t, "stderr", errOut, wantErr)
		})
	}

	// A pipe with no agent behind it is read by a program, and the explicit
	// raw switch says so even when an agent is: the bytes are not rewritten.
	rawOut, rawErr := []byte("out="+fixtureHome+"\n"), []byte("err="+fixtureHome+"\n")
	for _, tc := range []struct {
		name string
		env  []string
	}{
		{"program-pipe", nil},
		{"agentic-0", []string{"BASHY_AGENTIC=0"}},
		{"rollback-off", []string{"BASHY_OUTPUT_REDUCE=off"}},
		{"raw-agentic", []string{"BASHY_AGENTIC=1", "BASHY_OUTPUT_REDUCE=raw"}},
		{"cert", []string{"BASHY_AGENTIC=1", "VSC_PROFILE=cert"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := isolatedOutputEnv(t.TempDir(), append(tc.env, "HOME="+fixtureHome)...)
			out, errOut, code := runOutputBinary(t, bashyBinary(t), env, "-c", source)
			if code != 0 {
				t.Fatalf("exit=%d stdout=%q stderr=%q", code, out, errOut)
			}
			requireExactBytes(t, "stdout", out, rawOut)
			requireExactBytes(t, "stderr", errOut, rawErr)
		})
	}

	// The core algorithm rejects unsafe homes and leaves ordinary bytes alone.
	out, errOut, code := runOutputTranscript(t,
		isolatedOutputEnv(t.TempDir(), "BASHY_AGENTIC=1", "HOME="+unsafeHome), "-c", source)
	if code != 0 {
		t.Fatalf("unsafe-home exit=%d", code)
	}
	requireExactBytes(t, "unsafe stdout", out, []byte("out=/\n"))
	if !bytes.HasSuffix(errOut, []byte("err=/\n")) || bytes.Contains(errOut, []byte("err=$HOME")) {
		t.Fatalf("unsafe HOME was unexpectedly canonicalized: %q", errOut)
	}

	out, errOut, code = runOutputTranscript(t,
		isolatedOutputEnv(t.TempDir(), "BASHY_AGENTIC=1", "HOME="+fixtureHome), "-c", `printf '/Users/alice2\n'; printf 'plain\n' >&2`)
	if code != 0 {
		t.Fatalf("boundary-negative exit=%d", code)
	}
	requireExactBytes(t, "boundary-negative stdout", out, []byte("/Users/alice2\n"))
	requireExactBytes(t, "ordinary stderr", errOut, []byte("plain\n"))
}

func TestE2EOutputStage0CanonicalizesBeforeStage1SpillAndDiagnostics(t *testing.T) {
	bin := bashyBinary(t)
	fixtureHome := filepath.Join(t.TempDir(), "alice")
	home := t.TempDir()
	// The recursive bashy is external; cat is Bashy's in-process coreutils.
	// Its missing-file diagnostic exercises stderr hygiene on the failure path.
	source := `BASHY_OUTPUT_REDUCE=off "$BASHY_E2E_SELF" -c 'i=0; while ((i < 6000)); do printf "%s/out-%04d\n" "$HOME" "$i"; printf "%s/err-%04d\n" "$HOME" "$i" >&2; ((i++)); done'`
	env := isolatedOutputEnv(home, "HOME="+fixtureHome, "BASHY_OUTPUT_REDUCE=on", "BASHY_E2E_SELF="+bin)
	out, errOut, code := runOutputTranscript(t, env, "-c", source)
	if code != 0 {
		t.Fatalf("external spill exit=%d", code)
	}
	for stream, marker := range map[string][]byte{"stdout": out, "stderr": errOut} {
		_ = markerHandle(t, marker)
		if bytes.Contains(marker, []byte(fixtureHome)) {
			t.Fatalf("raw HOME escaped %s marker", stream)
		}
		recovered := recoverE2E(t, bin, home, marker)
		if bytes.Contains(recovered, []byte(fixtureHome)) || !bytes.Contains(recovered, []byte("$HOME/")) {
			t.Fatalf("%s recovery was not canonicalized", stream)
		}
	}

	file := filepath.Join(t.TempDir(), "fixture")
	if err := os.WriteFile(file, []byte(fixtureHome+"/from-coreutils\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errOut, code = runOutputTranscript(t, append(isolatedOutputEnv(t.TempDir(), "BASHY_AGENTIC=1", "HOME="+fixtureHome), "FIXTURE="+file), "-c", `cat "$FIXTURE"; cat "$HOME/missing"`)
	if code == 0 {
		t.Fatal("expected in-process cat diagnostic failure")
	}
	if bytes.Contains(out, []byte(fixtureHome)) || bytes.Contains(errOut, []byte(fixtureHome)) {
		t.Fatal("raw HOME escaped in-process output or diagnostic")
	}
	if !bytes.Contains(out, []byte("$HOME/from-coreutils")) || !bytes.Contains(errOut, []byte("$HOME/missing")) {
		t.Fatalf("in-process outputs were not canonicalized: stdout=%q stderr=%q", out, errOut)
	}
}

func TestE2EOutputStage01SuppressesOnlyExactTelemetryHintsByDefault(t *testing.T) {
	bin := bashyBinary(t)
	fixtureHome := filepath.Join(t.TempDir(), "alice")
	home := t.TempDir()
	const secret = "ghp_abcdefghijklmnopqrstuvwxyz0123456789"
	script := `hint="bashy: telemetry on → $HOME/.agents/otel/spool/spans.jsonl?token=$GITHUB_TOKEN (service=bashy)"; similar="bashy: telemetry on → $HOME/.agents/otel/spool/other.jsonl?token=$GITHUB_TOKEN (service=bashy)"; printf '%s\n%s\nordinary duplicate\n%s\nordinary duplicate\n%s\n' "$hint" "$hint" "$hint" "$similar" >&2`
	env := isolatedOutputEnv(home,
		"BASHY_AGENTIC=1",
		"HOME="+fixtureHome,
		"GITHUB_TOKEN="+secret,
		"BASHY_E2E_SELF="+bin,
		"BASHY_E2E_DUPLICATE_SCRIPT="+script)
	out, errOut, code := runOutputTranscript(t, env, "-c", `BASHY_OUTPUT_REDUCE=off "$BASHY_E2E_SELF" -c "$BASHY_E2E_DUPLICATE_SCRIPT"`)
	if code != 0 || len(out) != 0 {
		t.Fatalf("duplicate fixture failed: exit=%d stdout=%d stderr=%d", code, len(out), len(errOut))
	}
	if bytes.Contains(errOut, []byte(fixtureHome)) || bytes.Contains(errOut, []byte(secret)) {
		t.Fatal("private HOME or synthetic secret escaped inline")
	}
	if got := bytes.Count(errOut, []byte("bashy: telemetry on → ")); got != 2 {
		t.Fatalf("inline telemetry hints=%d, want first exact hint plus distinct hint: %q", got, errOut)
	}
	if bytes.Count(errOut, []byte("ordinary duplicate")) != 2 ||
		!bytes.Contains(errOut, []byte("2 duplicate telemetry hints suppressed")) {
		t.Fatalf("nontelemetry or annotation mismatch: %q", errOut)
	}

	recovered := recoverE2E(t, bin, home, errOut)
	if bytes.Contains(recovered, []byte(fixtureHome)) || bytes.Contains(recovered, []byte(secret)) {
		t.Fatal("private HOME or synthetic secret escaped recovery")
	}
	if bytes.Count(recovered, []byte("bashy: telemetry on → ")) != 4 ||
		bytes.Count(recovered, []byte("ordinary duplicate")) != 2 ||
		!bytes.Contains(recovered, []byte("$HOME/.agents/otel/spool/")) ||
		!bytes.Contains(recovered, []byte("[redacted:GITHUB_TOKEN]")) {
		t.Fatalf("recovery did not preserve canonicalized/redacted source: %q", recovered)
	}
	inlineTokens := e2eTokenCount(t, bin, home, errOut)
	fullTokens := e2eTokenCount(t, bin, home, recovered)
	if inlineTokens >= fullTokens {
		t.Fatalf("real-BPE token reduction absent: inline=%d full=%d", inlineTokens, fullTokens)
	}
	t.Logf("Stage 0.1 cl100k_base tokens: inline=%d full=%d", inlineTokens, fullTokens)
}

func e2eTokenCount(t *testing.T, bin, home string, input []byte) int {
	t.Helper()
	cmd := exec.Command(bin, "tokens", "--encoding", "cl100k_base")
	cmd.Env = isolatedOutputEnv(home)
	cmd.Stdin = bytes.NewReader(input)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		t.Fatalf("exact token counter failed: %v (%d diagnostic bytes)", err, errOut.Len())
	}
	fields := strings.Fields(out.String())
	if len(fields) == 0 {
		t.Fatalf("exact token counter returned no count: %q", out.String())
	}
	n, err := strconv.Atoi(fields[0])
	if err != nil {
		t.Fatalf("parse exact token count %q: %v", fields[0], err)
	}
	return n
}

// runOutputTranscript exercises the same in-process shell capture used by
// an embedding harness. The executable's inherited descriptors carry data.
func runOutputTranscript(t *testing.T, env []string, args ...string) (stdout, stderr []byte, code int) {
	t.Helper()
	oldReduce, oldFull := reduceFlag, noElideFlag
	defer func() { reduceFlag, noElideFlag = oldReduce, oldFull }()
	reduceFlag, noElideFlag = optionalBool{}, false
	for _, arg := range args[:len(args)-1] {
		switch arg {
		case "--reduce":
			reduceFlag = optionalBool{set: true, value: true}
		case "--full":
			noElideFlag = true
		}
	}
	out, errOut, err := runReducedSourceWithEnv(t, args[len(args)-1], false, nil, env, env)
	if err != nil {
		code = 1
	}
	return []byte(out), []byte(errOut), code
}

func runOutputBinary(t *testing.T, bin string, env []string, args ...string) (stdout, stderr []byte, code int) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Env = env
	cmd.Stdin = strings.NewReader("")
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	if exit, ok := err.(*exec.ExitError); ok {
		code = exit.ExitCode()
	} else if err != nil {
		t.Fatalf("run actual entrypoint: %v", err)
	}
	return out.Bytes(), errOut.Bytes(), code
}

func requireExactBytes(t *testing.T, stream string, got, want []byte) {
	t.Helper()
	if !bytes.Equal(got, want) {
		t.Fatalf("%s bytes differ: got=%d want=%d", stream, len(got), len(want))
	}
}

func markerHandle(t *testing.T, marker []byte) string {
	t.Helper()
	match := recoveryHandleRE.FindSubmatch(marker)
	if match == nil {
		t.Fatalf("reduced output lacks a recovery handle (%d bytes)", len(marker))
	}
	return string(match[1])
}

func recoverE2E(t *testing.T, bin, home string, marker []byte) []byte {
	t.Helper()
	out, errOut, code := runOutputBinary(t, bin,
		isolatedOutputEnv(home, "BASHY_AGENTIC=1"), "out", markerHandle(t, marker))
	if code != 0 || len(errOut) != 0 {
		t.Fatalf("bashy out failed: exit=%d stdout=%d bytes stderr=%d bytes", code, len(out), len(errOut))
	}
	return out
}

func TestE2EOutputReductionStage1DefaultIsByteExact(t *testing.T) {
	bin := bashyBinary(t)
	want := sequenceBytes(20000)
	for _, agentic := range []string{"0", "1"} {
		t.Run("agentic="+agentic, func(t *testing.T) {
			out, errOut, code := runOutputBinary(t, bin,
				isolatedOutputEnv(t.TempDir(), "BASHY_AGENTIC="+agentic),
				"-c", "seq 1 20000")
			if code != 0 || len(errOut) != 0 {
				t.Fatalf("entrypoint failed: exit=%d stdout=%d bytes stderr=%d bytes", code, len(out), len(errOut))
			}
			requireExactBytes(t, "stdout", out, want)
		})
	}

	home := t.TempDir()
	const fixtureValue = "plain-fixture-value"
	wantOut, wantErr := externalFixtureBytes(fixtureValue)
	out, errOut, code := runOutputBinary(t, bin,
		isolatedOutputEnv(home, "BASHY_AGENTIC=1", "BASHY_E2E_SELF="+bin, "OUTPUT_FIXTURE="+fixtureValue),
		"-c", externalFixtureScript())
	if code != 0 {
		t.Fatalf("default external entrypoint failed: exit=%d stdout=%d bytes stderr=%d bytes", code, len(out), len(errOut))
	}
	requireExactBytes(t, "default external stdout", out, wantOut)
	requireExactBytes(t, "default external stderr", errOut, wantErr)
}

func TestE2EOutputReductionCoreutilsIsBoundedDeterministicAndRecoverable(t *testing.T) {
	bin := bashyBinary(t)
	home := t.TempDir()
	env := isolatedOutputEnv(home, "BASHY_AGENTIC=1")
	want := sequenceBytes(20000)
	var first []byte
	for i := 0; i < 2; i++ {
		out, errOut, code := runOutputTranscript(t, env, "--reduce", "-c", "seq 1 20000")
		if code != 0 || len(errOut) != 0 || len(out) > reduce.DefaultBudgetBytes {
			t.Fatalf("bounded coreutils run failed: exit=%d stdout=%d bytes stderr=%d bytes", code, len(out), len(errOut))
		}
		_ = markerHandle(t, out)
		if i == 0 {
			first = append([]byte(nil), out...)
		} else {
			requireExactBytes(t, "deterministic marker", out, first)
		}
	}
	requireExactBytes(t, "recovered coreutils stdout", recoverE2E(t, bin, home, first), want)

	scopedHome := t.TempDir()
	scoped, scopedErr, code := runOutputTranscript(t,
		isolatedOutputEnv(scopedHome, "BASHY_AGENTIC=1", "BASHY_OUTPUT_REDUCE=profile:sprint-123"),
		"-c", "seq 1 20000")
	if code != 0 || len(scopedErr) != 0 || len(scoped) > reduce.DefaultBudgetBytes {
		t.Fatalf("scoped opt-in failed: exit=%d stdout=%d bytes stderr=%d bytes", code, len(scoped), len(scopedErr))
	}
	_ = markerHandle(t, scoped)
}

func externalFixtureScript() string {
	return `BASHY_OUTPUT_REDUCE=off "$BASHY_E2E_SELF" -c 'i=0; while ((i < 2400)); do printf "stdout-%04d-%s\n" "$i" "$OUTPUT_FIXTURE"; printf "stderr-%04d-%s\n" "$i" "$OUTPUT_FIXTURE" >&2; ((i++)); done'`
}

func externalFixtureBytes(secret string) (stdout, stderr []byte) {
	var out, errOut bytes.Buffer
	for i := 0; i < 2400; i++ {
		fmt.Fprintf(&out, "stdout-%04d-%s\n", i, secret)
		fmt.Fprintf(&errOut, "stderr-%04d-%s\n", i, secret)
	}
	return out.Bytes(), errOut.Bytes()
}

func TestE2EOutputReductionExternalStreamsRedactBeforeSpill(t *testing.T) {
	bin := bashyBinary(t)
	home := t.TempDir()
	const secret = "ghp_abcdefghijklmnopqrstuvwxyz0123456789"
	env := isolatedOutputEnv(home,
		"BASHY_AGENTIC=1", "BASHY_OUTPUT_REDUCE=on",
		"BASHY_E2E_SELF="+bin, "OUTPUT_FIXTURE="+secret)
	wantOut, wantErr := externalFixtureBytes(secret)
	mask := []byte("[redacted:github-token]")
	wantOut = bytes.ReplaceAll(wantOut, []byte(secret), mask)
	wantErr = bytes.ReplaceAll(wantErr, []byte(secret), mask)

	out1, err1, code := runOutputTranscript(t, env, "-c", externalFixtureScript())
	if code != 0 || len(out1) > reduce.DefaultBudgetBytes || len(err1) > reduce.DefaultBudgetBytes {
		t.Fatalf("bounded external run failed: exit=%d stdout=%d bytes stderr=%d bytes", code, len(out1), len(err1))
	}
	for name, stream := range map[string][]byte{"stdout": out1, "stderr": err1} {
		_ = markerHandle(t, stream)
		if bytes.Contains(stream, []byte(secret)) {
			t.Fatalf("synthetic secret appeared inline on %s", name)
		}
	}
	recoveredOut := recoverE2E(t, bin, home, out1)
	recoveredErr := recoverE2E(t, bin, home, err1)
	for name, stream := range map[string][]byte{"stdout": recoveredOut, "stderr": recoveredErr} {
		if bytes.Contains(stream, []byte(secret)) {
			t.Fatalf("synthetic secret appeared in recovered %s artifact", name)
		}
	}
	requireExactBytes(t, "recovered redacted stdout", recoveredOut, wantOut)
	requireExactBytes(t, "recovered redacted stderr", recoveredErr, wantErr)

	out2, err2, code := runOutputTranscript(t, env, "-c", externalFixtureScript())
	if code != 0 {
		t.Fatalf("repeat external run failed: exit=%d", code)
	}
	requireExactBytes(t, "deterministic external stdout marker", out2, out1)
	requireExactBytes(t, "deterministic external stderr marker", err2, err1)
}

func TestE2EOutputReductionRollbackAndDataPathsStayExact(t *testing.T) {
	bin := bashyBinary(t)
	want := sequenceBytes(20000)
	tests := []struct {
		name string
		env  []string
		args []string
	}{
		{"no-elide", []string{"BASHY_AGENTIC=1"}, []string{"--reduce", "--no-elide", "-c", "seq 1 20000"}},
		{"full-flag", []string{"BASHY_AGENTIC=1"}, []string{"--reduce", "--full", "-c", "seq 1 20000"}},
		{"off-beats-flag", []string{"BASHY_AGENTIC=1", "BASHY_OUTPUT_REDUCE=off"}, []string{"--reduce", "-c", "seq 1 20000"}},
		{"full-verb", []string{"BASHY_AGENTIC=1", "BASHY_OUTPUT_REDUCE=on"}, []string{"full", "--", "seq", "1", "20000"}},
		{"posix-default", []string{"BASHY_AGENTIC=1"}, []string{"--posix", "-c", "seq 1 20000"}},
		{"posix-cert", []string{"BASHY_AGENTIC=1", "BASHY_OUTPUT_REDUCE=on", "VSC_PROFILE=cert"}, []string{"--reduce", "--posix", "-c", "seq 1 20000"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out, errOut, code := runOutputBinary(t, bin, isolatedOutputEnv(t.TempDir(), tc.env...), tc.args...)
			if code != 0 || len(errOut) != 0 {
				t.Fatalf("rollback run failed: exit=%d stdout=%d bytes stderr=%d bytes", code, len(out), len(errOut))
			}
			requireExactBytes(t, "stdout", out, want)
		})
	}

	home := t.TempDir()
	env := isolatedOutputEnv(home, "BASHY_AGENTIC=1", "BASHY_OUTPUT_REDUCE=on")
	out, errOut, code := runOutputBinary(t, bin, env, "-c", "seq 1 20000 | wc -c")
	if code != 0 || len(errOut) != 0 {
		t.Fatalf("pipe run failed: exit=%d stdout=%d bytes stderr=%d bytes", code, len(out), len(errOut))
	}
	requireExactBytes(t, "pipe", out, []byte(fmt.Sprintf("%d\n", len(want))))

	redirected := filepath.Join(t.TempDir(), "complete.txt")
	env = append(env, "OUTPUT_REDIRECT="+redirected)
	out, errOut, code = runOutputBinary(t, bin, env, "-c", `seq 1 20000 > "$OUTPUT_REDIRECT"`)
	if code != 0 || len(out) != 0 || len(errOut) != 0 {
		t.Fatalf("redirect run failed: exit=%d stdout=%d bytes stderr=%d bytes", code, len(out), len(errOut))
	}
	redirectedBytes, err := os.ReadFile(redirected)
	if err != nil {
		t.Fatal(err)
	}
	requireExactBytes(t, "redirect", redirectedBytes, want)

	out, errOut, code = runOutputBinary(t, bin, env, "-c", `x=$(seq 1 20000); printf '%s\n' "${#x}"`)
	if code != 0 || len(errOut) != 0 {
		t.Fatalf("command substitution failed: exit=%d stdout=%d bytes stderr=%d bytes", code, len(out), len(errOut))
	}
	requireExactBytes(t, "command substitution", out, []byte(fmt.Sprintf("%d\n", len(want)-1)))
}

func TestE2EStandaloneBashNeverLinksOutputReduction(t *testing.T) {
	bin := standaloneBashBinary(t)
	want := sequenceBytes(20000)
	out, errOut, code := runOutputBinary(t, bin,
		isolatedOutputEnv(t.TempDir(), "BASHY_AGENTIC=1", "BASHY_OUTPUT_REDUCE=on"),
		"-c", `i=1; while ((i <= 20000)); do printf '%s\n' "$i"; ((i++)); done`)
	if code != 0 || len(errOut) != 0 {
		t.Fatalf("standalone cmd/bash failed: exit=%d stdout=%d bytes stderr=%d bytes", code, len(out), len(errOut))
	}
	requireExactBytes(t, "standalone cmd/bash stdout", out, want)
}

// Stage 0 is a display transform for the model reading the OUTERMOST bashy.
// A bashy whose output a program captures — `x=$("$BASHY" ...)` — must hand
// back the real path, or every captured path breaks (genie's chat config was
// read back as a literal "$HOME/..." path, 2026-09-26).
func TestE2EOutputStage0NestedBashyOutputStaysExact(t *testing.T) {
	bin := bashyBinary(t)
	home := t.TempDir()
	env := isolatedOutputEnv(t.TempDir(), "BASHY_AGENTIC=1", "HOME="+home, "INNER_BASHY="+bin)
	script := `x=$("$INNER_BASHY" -c 'printf %s "$HOME/p"'); if [ "$x" = "$HOME/p" ]; then echo nested-exact; else echo "nested-rewritten"; fi; printf '%s\n' "$HOME/top"`
	out, errOut, code := runOutputBinary(t, bin, env, "-c", script)
	if code != 0 {
		t.Fatalf("exit=%d stderr=%s", code, errOut)
	}
	if string(out) != "nested-exact\n"+home+"/top\n" {
		t.Fatalf("stdout = %q, stderr = %q", out, errOut)
	}

	// Parent markers do not change bytes written to a pipe.
	out, _, code = runOutputBinary(t, bin, append(env, "BASHY_OUTPUT_PARENT="+strconv.Itoa(os.Getpid())), "-c", `printf '%s\n' "$HOME/top"`)
	if code != 0 {
		t.Fatalf("parent-marked run: exit=%d", code)
	}
	requireExactBytes(t, "parent-marked stdout", out, []byte(home+"/top\n"))
	out, _, _ = runOutputBinary(t, bin, append(env, "BASHY_OUTPUT_PARENT=1"), "-c", `printf '%s\n' "$HOME/top"`)
	requireExactBytes(t, "grandparent-marked stdout", out, []byte(home+"/top\n"))
}

// A program that reads `bashy git ls-files -z` through a pipe gets git's
// bytes. The rc.52 dist read names with `[redacted:openai-key]` spliced into
// them (a word ending in "sk", "-", 16+ token characters) and os.utime failed
// on a path that does not exist (story a12e6629a03a). The inherited pipe
// preserves every filename, including under an agent.
func TestE2EGitLsFilesThroughPipeIsByteExact(t *testing.T) {
	bin := bashyBinary(t)
	repo := t.TempDir()
	home := filepath.Join(t.TempDir(), "alice")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	// Assembled so no credential-shaped literal sits in this source.
	desk := "docs/plan-de" + "sk-0123456789abcdefgh.md"
	key := "keys/" + "s" + "k-" + "Zx9Qw8Er7Ty6Ui5Op4As3Df2"
	for _, name := range []string{desk, key, "docs/ta" + "sk-list-of-sixteen-chars.md"} {
		path := filepath.Join(repo, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(env []string, args ...string) []byte {
		t.Helper()
		cmd := exec.Command(bin, args...)
		cmd.Dir, cmd.Env = repo, env
		var out, errOut bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errOut
		if err := cmd.Run(); err != nil {
			t.Fatalf("bashy %v: %v (stderr %q)", args, err, errOut.String())
		}
		return out.Bytes()
	}
	base := isolatedOutputEnv(t.TempDir(), "HOME="+home)
	run(base, "git", "init", "-q")
	run(base, "git", "add", "-A")

	var names []string
	for _, name := range []string{desk, "docs/ta" + "sk-list-of-sixteen-chars.md", key} {
		names = append(names, name)
	}
	want := []byte(strings.Join(names, "\x00") + "\x00")

	for _, tc := range []struct {
		name string
		env  []string
	}{
		{"program", nil},
		{"agent", []string{"BASHY_AGENTIC=1"}},
		{"agent-raw", []string{"BASHY_AGENTIC=1", "BASHY_OUTPUT_REDUCE=raw"}},
	} {
		for _, args := range [][]string{
			{"git", "ls-files", "-z"},
			{"-c", "git ls-files -z"},
		} {
			got := run(append(append([]string(nil), base...), tc.env...), args...)
			if !bytes.Equal(got, want) {
				t.Fatalf("%s %v: a program read rewritten names:\n got %q\nwant %q", tc.name, args, got, want)
			}
			for _, name := range bytes.Split(bytes.TrimSuffix(got, []byte{0}), []byte{0}) {
				if _, err := os.Lstat(filepath.Join(repo, filepath.FromSlash(string(name)))); err != nil {
					t.Fatalf("%s %v: listed name does not exist: %v", tc.name, args, err)
				}
			}
		}
	}

}

// copyProgram places an executable under another name: the process the
// kernel then reports is that name.
func copyProgram(t *testing.T, src, name string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(dst, b, 0o755); err != nil {
		t.Fatal(err)
	}
	return dst
}

// An agent's shell starts a program, and the program reads a nested bashy:
// agent shell (bashy) → script interpreter → `bashy git ls-files -z`. The
// nested bashy's parent is the interpreter, so the direct-parent exemption
// did not apply and the interpreter read `[redacted:…]` and `$HOME` in place
// of git's bytes (story 4207). The agent shell is an ancestor with no harness
// in between: the bytes are data.
//
// The same tree with an agent CLI in the middle — a harness launched from a
// bashy terminal, whose tool shell is the nested bashy — must still mask.
// The intermediate program is the standalone cmd/bash (no AgentOS, sets no
// record), under its own name for a program and under a CLI's name for a
// harness.
func TestE2ENestedBashyUnderAgentShellProgramIsByteExact(t *testing.T) {
	bin := bashyBinary(t)
	program := copyProgram(t, standaloneBashBinary(t), "buildscript")
	harness := copyProgram(t, standaloneBashBinary(t), "claude")

	home := filepath.Join(t.TempDir(), "alice")
	repo := filepath.Join(home, "repo")
	// Assembled so no credential-shaped literal sits in this source.
	key := "keys/" + "s" + "k-" + "Zx9Qw8Er7Ty6Ui5Op4As3Df2"
	path := filepath.Join(repo, filepath.FromSlash(key))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(env []string, args ...string) []byte {
		t.Helper()
		cmd := exec.Command(bin, args...)
		cmd.Dir, cmd.Env = repo, env
		var out, errOut bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errOut
		if err := cmd.Run(); err != nil {
			t.Fatalf("bashy %v: %v (stderr %q)", args, err, errOut.String())
		}
		return out.Bytes()
	}
	base := isolatedOutputEnv(t.TempDir(), "HOME="+home, "INNER="+bin)
	run(base, "git", "init", "-q")
	run(base, "git", "add", "-A")

	// What the intermediate process runs: the nested bashy writes into a pipe
	// that the intermediate reads (a command substitution), then into a file.
	// The `-c` form is the one that passes through the shell's reducer (the
	// front-door `bashy git` writes git's bytes itself and is covered above).
	const inner = `names=$("$INNER" -c 'git ls-files'); printf '%s\n' "$names"; "$INNER" -c 'git ls-files -z' > "$LISTING"; "$INNER" -c 'printf "%s\n" "$HOME/top"'`
	want := key + "\n" + filepath.ToSlash(home) + "/top\n"
	if runtime.GOOS == "windows" {
		// displayHome: HOME is never canonicalized on Windows.
		want = key + "\n" + home + "/top\n"
	}

	for _, tc := range []struct {
		name    string
		between string
		// outer is the top bashy's evidence; hop is what the intermediate
		// process adds for the nested bashy.
		outer, hop []string
	}{
		// The reported case: under a harness, the agent's shell runs a program.
		{"agent shell, program, bashy", program, []string{"CLAUDECODE=1"}, nil},
		{"BASHY_AGENTIC shell, program, bashy", program, []string{"BASHY_AGENTIC=1"}, nil},
		// A human's bashy terminal runs an agent CLI: recognized by the marker
		// it sets for its tool shell, whatever the CLI is called.
		{"terminal, unnamed harness, tool shell", program, nil, []string{"CLAUDECODE=1"}},
		// An agent's shell runs another agent CLI: every marker is inherited
		// unchanged, so only the process on the path says so.
		{"agent shell, harness, tool shell", harness, []string{"CLAUDECODE=1"}, nil},
		{"terminal, harness, tool shell", harness, nil, []string{"CLAUDECODE=1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			listing := filepath.Join(t.TempDir(), "listing.bin")
			env := append(append([]string(nil), base...), tc.outer...)
			env = append(env, "BETWEEN="+tc.between, "INNER_SCRIPT="+inner, "LISTING="+listing)
			hop := strings.Join(tc.hop, " ")
			// The top bashy's own stdout is the test's pipe; what it prints is
			// what the intermediate program read and re-emitted, so compare it
			// through a file the program writes instead.
			seen := filepath.Join(t.TempDir(), "seen.txt")
			env = append(env, "SEEN="+seen)
			run(env, "-c", hop+` "$BETWEEN" -c "$INNER_SCRIPT" > "$SEEN"`)
			got, err := os.ReadFile(seen)
			if err != nil {
				t.Fatal(err)
			}
			z, err := os.ReadFile(listing)
			if err != nil {
				t.Fatal(err)
			}
			requireExactBytes(t, "ls-files and HOME", got, []byte(want))
			requireExactBytes(t, "ls-files -z", z, []byte(key+"\x00"))
			if _, err := os.Lstat(filepath.Join(repo, filepath.FromSlash(strings.TrimSuffix(string(z), "\x00")))); err != nil {
				t.Fatalf("listed name does not exist: %v", err)
			}
		})
	}
}

func TestE2EOutputRedactsOpaqueCredentialFromExternalProgram(t *testing.T) {
	home := t.TempDir()
	const fake = "fixture-opaque-fleet-credential"
	env := isolatedOutputEnv(home, "BASHY_AGENTIC=1", "HOME="+home, "BASHY_FLEET_TOKEN="+fake)
	out, errOut, code := runOutputTranscript(t, env, "-c", `
		/usr/bin/printenv BASHY_FLEET_TOKEN > "$HOME/credential-data"
		[[ "$(/bin/cat "$HOME/credential-data")" == "$BASHY_FLEET_TOKEN" ]] || exit 8
		/usr/bin/printenv BASHY_FLEET_TOKEN | /usr/bin/cmp - "$HOME/credential-data" || exit 9
		/usr/bin/printenv BASHY_FLEET_TOKEN
		/usr/bin/printenv BASHY_FLEET_TOKEN >&2
	`)
	if code != 0 || bytes.Contains(out, []byte(fake)) || bytes.Contains(errOut, []byte(fake)) ||
		!bytes.Contains(out, []byte("redacted")) || !bytes.Contains(errOut, []byte("redacted")) {
		t.Fatalf("external transcript masking failed (exit %d)", code)
	}
}

func TestE2EWorkerCredentialOutputIsByteExact(t *testing.T) {
	bin := bashyBinary(t)
	const fixture = "fixture-only-owner-token"
	env := isolatedOutputEnv(t.TempDir(), "HOME="+t.TempDir(), "BASHY_AGENTIC=1", "BASHY_FLEET_TOKEN="+fixture)
	for _, mode := range []string{"off", "on"} {
		t.Run(mode, func(t *testing.T) {
			cmd := exec.Command(bin, "-c", "printenv BASHY_FLEET_TOKEN")
			cmd.Env = append(slices.Clone(env), "BASHY_OUTPUT_REDUCE="+mode)
			out, err := cmd.Output()
			if err != nil || string(out) != fixture+"\n" {
				t.Fatal("parent did not read the exact bytes from the pipe")
			}
			file, err := os.Create(filepath.Join(t.TempDir(), "redirected"))
			if err != nil {
				t.Fatal(err)
			}
			cmd = exec.Command(bin, "-c", "printenv BASHY_FLEET_TOKEN")
			cmd.Env = append(slices.Clone(env), "BASHY_OUTPUT_REDUCE="+mode)
			cmd.Stdout = file
			if err := errors.Join(cmd.Run(), file.Close()); err != nil {
				t.Fatal(err)
			}
			out, err = os.ReadFile(file.Name())
			if err != nil || string(out) != fixture+"\n" {
				t.Fatal("redirection did not preserve the exact bytes")
			}
		})
	}
}
