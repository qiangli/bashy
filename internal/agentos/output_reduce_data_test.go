// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"context"
	"io"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/qiangli/bash/expand"
	"github.com/qiangli/bash/interp"
	"github.com/qiangli/bash/syntax"
	"github.com/qiangli/yoke/pkg/secrets"
)

// Fixtures are assembled at run time so no credential-shaped literal sits in
// the source (a scanner, or a masking shell showing this file, would mangle
// it). deskName is the file name from story a12e6629a03a: a word ending in
// "sk" followed by "-" and 16+ token characters.
var (
	deskName  = "docs/plan-de" + "sk-0123456789abcdefgh.md"
	openAIKey = "s" + "k-" + "Zx9Qw8Er7Ty6Ui5Op4As3Df2"
	ghToken   = "gh" + "p_" + strings.Repeat("aB3dE6gH9j", 4)
)

// setOutputEvidence fixes the agent evidence for one test: the environment
// variable and the harness markers, which a test run under an agent CLI would
// otherwise inherit.
func setOutputEvidence(t *testing.T, agent bool) {
	t.Helper()
	isolateOutputReduction(t)
	old := outputAgentDriven
	t.Cleanup(func() { outputAgentDriven = old })
	outputAgentDriven = func() bool { return agent }
	if agent {
		t.Setenv("BASHY_AGENTIC", "1")
	} else {
		t.Setenv("BASHY_AGENTIC", "")
	}
}

// runThroughPipe runs source with stdout on a real pipe — what a program
// reading bashy through subprocess sees — and returns the bytes it read.
func runThroughPipe(t *testing.T, source string, fixture func(interp.ExecHandlerFunc) interp.ExecHandlerFunc) []byte {
	t.Helper()
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer pr.Close()
	read := make(chan []byte, 1)
	go func() {
		b, _ := io.ReadAll(pr)
		read <- b
	}()
	var errOut bytes.Buffer
	opts := []interp.RunnerOption{
		interp.Lang(syntax.LangBash),
		interp.Env(expand.ListEnviron("PATH=" + os.Getenv("PATH"))),
		interp.Dir(t.TempDir()),
	}
	opts = WireExec(opts, false, os.Environ(), strings.NewReader(""), pw, &errOut)
	if fixture != nil {
		opts = append(opts, interp.ExecHandlers(fixture))
	}
	r, err := interp.New(opts...)
	if err != nil {
		t.Fatal(err)
	}
	file, err := syntax.NewParser().Parse(strings.NewReader(source), "output-data-test")
	if err != nil {
		t.Fatal(err)
	}
	runErr := r.Run(context.Background(), file)
	pw.Close()
	got := <-read
	if runErr != nil {
		t.Fatalf("run: %v (stderr %q)", runErr, errOut.String())
	}
	return got
}

// lsFilesPayload is what `git ls-files -z` writes: NUL-terminated names. It
// carries everything Stage 0 rewrites — a home path, a credential shape at a
// token boundary and the mid-word one — so "unchanged" covers all three.
func lsFilesPayload(home string) string {
	return deskName + "\x00" + home + "/notes.txt\x00" + "keys/" + openAIKey + "\x00"
}

func TestProgramReadingThroughPipeGetsBytesUnchanged(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("HOME is never canonicalized on Windows (displayHome)")
	}
	home := "/Users/alice-fixture"
	payload := lsFilesPayload(home)
	fx := fixtureExec(map[string][2]string{"git ls-files -z": {payload, ""}}, nil)
	// The builtin path writes straight to the sink; the command path goes
	// through the ExecHandler middleware. Both must be exact.
	source := "git ls-files -z; printf '" + strings.ReplaceAll(payload, "\x00", `\0`) + `\n'`
	want := payload + payload + "\n"

	for _, tc := range []struct {
		name   string
		agent  bool
		reduce string
	}{
		{"no-agent", false, ""},
		{"agent-with-explicit-raw", true, "raw"},
		{"agent-with-explicit-RAW", true, "RAW"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setOutputEvidence(t, tc.agent)
			t.Setenv("HOME", home)
			t.Setenv("BASHY_OUTPUT_REDUCE", tc.reduce)
			got := runThroughPipe(t, source, fx)
			if string(got) != want {
				t.Fatalf("a program read rewritten bytes:\n got %q\nwant %q", got, want)
			}
		})
	}
}

func TestAgentPipeIsMaskedButMidWordNameSurvives(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("HOME is never canonicalized on Windows (displayHome)")
	}
	setOutputEvidence(t, true)
	home := "/Users/alice-fixture"
	t.Setenv("HOME", home)
	payload := deskName + "\n" + home + "/notes.txt\n" + "keys/" + openAIKey + "\n"
	fx := fixtureExec(map[string][2]string{"git ls-files": {payload, ""}}, nil)
	got := string(runThroughPipe(t, "git ls-files", fx))
	want := deskName + "\n$HOME/notes.txt\nkeys/[redacted:openai-key]\n"
	if got != want {
		t.Fatalf("model-visible pipe:\n got %q\nwant %q", got, want)
	}
}

func TestCaptureSinkIsModelVisibleWithoutAgentEvidence(t *testing.T) {
	setOutputEvidence(t, false)
	payload := deskName + "\nkeys/" + openAIKey + "\n"
	fx := fixtureExec(map[string][2]string{"git ls-files": {payload, ""}}, nil)
	out, _, err := runReducedSource(t, "git ls-files", false, fx)
	if err != nil {
		t.Fatal(err)
	}
	if want := deskName + "\nkeys/[redacted:openai-key]\n"; out != want {
		t.Fatalf("capture sink:\n got %q\nwant %q", out, want)
	}

	// off stands Stage 1 down; it is not a way for a model to unmask output.
	t.Setenv("BASHY_OUTPUT_REDUCE", "off")
	out, _, err = runReducedSource(t, "git ls-files", false, fx)
	if err != nil {
		t.Fatal(err)
	}
	if want := deskName + "\nkeys/[redacted:openai-key]\n"; out != want {
		t.Fatalf("BASHY_OUTPUT_REDUCE=off:\n got %q\nwant %q", out, want)
	}

	t.Setenv("BASHY_OUTPUT_REDUCE", "raw")
	out, _, err = runReducedSource(t, "git ls-files", false, fx)
	if err != nil {
		t.Fatal(err)
	}
	if out != payload {
		t.Fatalf("BASHY_OUTPUT_REDUCE=raw still rewrote a capture sink: %q", out)
	}
}

func TestSinkDecisionFollowsEvidence(t *testing.T) {
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer pr.Close()
	defer pw.Close()
	for _, tc := range []struct {
		name    string
		agent   bool
		parent  bool
		env     []string
		sink    io.Writer
		visible bool
	}{
		{"pipe, no agent", false, false, nil, pw, false},
		{"pipe, agent", true, false, nil, pw, true},
		{"pipe, BASHY_AGENTIC only", false, false, []string{"BASHY_AGENTIC=1"}, pw, true},
		{"pipe, agent, raw", true, false, []string{"BASHY_OUTPUT_REDUCE=raw"}, pw, false},
		{"pipe, agent, off still masks", true, false, []string{"BASHY_OUTPUT_REDUCE=off"}, pw, true},
		{"pipe, no agent, off", false, false, []string{"BASHY_OUTPUT_REDUCE=off"}, pw, false},
		{"pipe, agent, cert", true, false, []string{"VSC_PROFILE=cert"}, pw, false},
		{"pipe, agent, bashy parent", true, true, nil, pw, false},
		{"pipe, no agent, stage 1 requested", false, false, []string{"BASHY_OUTPUT_REDUCE=on"}, pw, true},
		{"journal tee over pipe, no agent", false, false, nil, terminalCopyWriter{pw}, false},
		{"capture, no agent", false, false, nil, &bytes.Buffer{}, true},
		{"capture, raw", false, false, []string{"BASHY_OUTPUT_REDUCE=raw"}, &bytes.Buffer{}, false},
		{"capture, off still masks", false, false, []string{"BASHY_OUTPUT_REDUCE=off"}, &bytes.Buffer{}, true},
		{"capture, bashy parent", false, true, nil, &bytes.Buffer{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setOutputEvidence(t, tc.agent)
			outputParentIsBashy = tc.parent
			env := append([]string{"BASHY_HOME=" + t.TempDir(), "HOME=/Users/alice-fixture"}, tc.env...)
			r, err := newShellOutputReducer(tc.sink, tc.sink, env)
			if err != nil {
				t.Fatal(err)
			}
			out, errOut, captured := r.wrapSinks(tc.sink, tc.sink)
			if captured != tc.visible {
				t.Fatalf("captured = %v, want %v", captured, tc.visible)
			}
			if !tc.visible && (out != tc.sink || errOut != tc.sink) {
				t.Fatal("a data sink was replaced: its reader no longer gets the command's own writes")
			}
		})
	}
}

// terminalCopyWriter is a copying wrapper that exposes its destination, the
// shape of bashy dag's run-journal tee.
type terminalCopyWriter struct{ w io.Writer }

func (c terminalCopyWriter) Write(p []byte) (int, error) { return c.w.Write(p) }
func (c terminalCopyWriter) Unwrap() io.Writer           { return c.w }

func TestCredentialShapeNeedsTokenBoundary(t *testing.T) {
	setOutputEvidence(t, true)
	r, err := newShellOutputReducer(io.Discard, io.Discard, []string{"BASHY_HOME=" + t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	tail := "0123456789abcdefgh"
	awsKey := "AK" + "IA" + "ABCDEFGHIJKLMNOP"
	const key, gh, aws = "[redacted:openai-key]", "[redacted:github-token]", "[redacted:aws-access-key]"
	for _, tc := range []struct{ in, want string }{
		// Words that end in the prefix are not keys.
		{deskName, deskName},
		{"ta" + "sk-" + tail, "ta" + "sk-" + tail},
		{"di" + "sk-" + tail + " ri" + "sk-" + tail, "di" + "sk-" + tail + " ri" + "sk-" + tail},
		{"x" + ghToken, "x" + ghToken},
		{"9" + awsKey, "9" + awsKey},
		{"a/b/de" + "sk-" + tail + "\x00c/ma" + "sk-" + tail + "\x00", "a/b/de" + "sk-" + tail + "\x00c/ma" + "sk-" + tail + "\x00"},
		// A key at a token boundary is still masked.
		{openAIKey, key},
		{"key " + openAIKey + "\n", "key " + key + "\n"},
		{"dir/" + openAIKey, "dir/" + key},
		{`"` + openAIKey + `"`, `"` + key + `"`},
		{"OPENAI_" + openAIKey, "OPENAI_" + key},
		{"x-" + openAIKey, "x-" + key},
		{ghToken, gh},
		{awsKey, aws},
		// Both in one buffer: only the real one is masked.
		{deskName + "\n" + openAIKey + "\n", deskName + "\n" + key + "\n"},
		{openAIKey + " " + deskName + " " + ghToken, key + " " + deskName + " " + gh},
		// A real key after a mid-word match in the same token run.
		{"de" + "sk-" + tail + "/" + openAIKey, "de" + "sk-" + tail + "/" + key},
	} {
		if got := string(r.redact([]byte(tc.in))); got != tc.want {
			t.Errorf("redact(%q)\n got %q\nwant %q", tc.in, got, tc.want)
		}
	}
}

// A registered secret value sharing a buffer with a mid-word shape must never
// leak: the merged yoke result stands, over-masking the word rather than
// splicing around a value whose position only yoke knows.
func TestMidWordGuardNeverLeaksRegisteredValue(t *testing.T) {
	setOutputEvidence(t, true)
	const value = "registered-fixture-value-7f3a91c2"
	if err := secrets.RegisterHostSecret("FIXTURE_MIDWORD", value); err != nil {
		t.Fatal(err)
	}
	r, err := newShellOutputReducer(io.Discard, io.Discard, []string{"BASHY_HOME=" + t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []string{
		deskName + " " + value,
		"de" + "sk-" + value,
		value + "de" + "sk-0123456789abcdefgh",
	} {
		got := string(r.redact([]byte(in)))
		if strings.Contains(got, value) {
			t.Errorf("registered value leaked from %q: %q", in, got)
		}
	}
}
