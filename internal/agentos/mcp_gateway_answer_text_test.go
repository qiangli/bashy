package agentos

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/secrets"
)

// encodedFixtureLines are lines of base64 without a header, the same at every
// run: the form the body of a certificate or a wrapped file has.
func encodedFixtureLines(n int) []string {
	var raw []byte
	sum := sha256.Sum256([]byte("encoded fixture"))
	for len(raw) < n*48 {
		raw = append(raw, sum[:]...)
		sum = sha256.Sum256(sum[:])
	}
	lines := make([]string, n)
	for i := range lines {
		lines[i] = base64.StdEncoding.EncodeToString(raw[i*48 : (i+1)*48])
	}
	return lines
}

// A value this machine knows as its own is masked in every answer that
// leaves through the gateway, whatever form it has: the gateway asks the
// rule that knows the values, on the live route and on the pull route.
func TestGatewayAnswerMasksValuesOfTheMachine(t *testing.T) {
	const own, minted = "fleetvalue made up for this test", "minted words made up for this test"
	t.Setenv("BASHY_FLEET_TOKEN", own)
	if err := secrets.RegisterHostSecret("ANSWER_TEXT_TEST", minted); err != nil {
		t.Fatal(err)
	}
	text := "first line\nit printed " + own + " here\nand " + minted + " there\nlast line\n"
	want := "first line\nit printed [redacted:BASHY_FLEET_TOKEN] here\nand [redacted:ANSWER_TEXT_TEST] there\nlast line\n"

	if got := gatewayAwayMask(text); got != want {
		t.Errorf("gateway mask: %q", got)
	}
	if got, _ := gatewayGitReadOutput(text, ""); got != want {
		t.Errorf("git read: %q", got)
	}

	ctx, connect := mcpOutpostGatewayServer(t, "")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	res := mcpSessionCall(t, ctx, connect(mcpGatewayTransport{"live-own", "live-own"}), "run_tool", map[string]any{"name": "cat", "args": []string{"notes.txt"}, "dir": dir})
	raw, _ := json.Marshal(res.StructuredContent)
	var live yokemcp.RunToolOutput
	if err := json.Unmarshal(raw, &live); err != nil || live.ExitCode != 0 || live.Stdout != want {
		t.Errorf("live answer: %v %s", err, raw)
	}
	t.Chdir(dir)
	var pulled, errout bytes.Buffer
	if code := dispatchGateway(ctx, []string{"run", "--caller", "member", "--", "cat", "notes.txt"}, &pulled, &errout); code != 0 || pulled.String() != want {
		t.Errorf("pulled answer: %d %q %q", code, &pulled, &errout)
	}
}

// The steps of the gateway itself, with a rule in place of the shared one
// that reads a token only when it stands in one piece: a lowered read drops
// the control characters and masks once more, so a token that only the drop
// joins does not go out. Without those two steps this test fails.
func TestGatewayGitReadDropsAndMasksAgain(t *testing.T) {
	gh := "ghp_" + strings.Repeat("aB3dE5", 6)
	shared := gatewayMaskText
	t.Cleanup(func() { gatewayMaskText = shared })
	gatewayMaskText = func(body string) string { return strings.ReplaceAll(body, gh, "[one piece]") }

	for _, in := range []string{"+ghp_\u009d" + gh[4:] + "\n", "+gh\x00p_" + gh[4:20] + "\x1b" + gh[20:] + "\n"} {
		out, errOut := gatewayGitReadOutput(in, in)
		for _, got := range []string{out, errOut} {
			if got != "+[one piece]\n" {
				t.Errorf("%q came out as %q", in, got)
			}
		}
	}
	// The shared rule and both steps together: no control bytes, no token.
	gatewayMaskText = shared
	for _, in := range []string{
		"+ghp_\u009d" + gh[4:] + "\n",
		"+\x1b] ghp_\u009b31;1m" + gh[4:] + "\n",
		"+x=\"\x1b]\"; ghp_" + gh[4:] + "\n",
	} {
		out, _ := gatewayGitReadOutput(in, "")
		if strings.Contains(out, gh[12:]) || strings.ContainsAny(out, "\x1b\u009b\u009d") {
			t.Errorf("%q came out as %q", in[:8], out)
		}
	}
	// On the run route the same inputs go out masked.
	for _, in := range []string{"ghp_\u009d" + gh[4:] + "\n", "x=\"\x1b]\"; ghp_" + gh[4:] + "\n"} {
		if out := gatewayAwayMask(in); strings.Contains(out, gh[12:]) {
			t.Errorf("run route: %q came out as %q", in[:8], out)
		}
	}
}

// At the machine, shell output keeps lines of base64 also when the same
// output holds a name with a key prefix in the middle of a word: the second
// reading of such output is the one for the machine too.
func TestShellOutputKeepsEncodedLinesBesideMidWordName(t *testing.T) {
	text := "notes on the deploy\n" + strings.Join(encodedFixtureLines(6), "\n") + "\nsee backupghp_" + strings.Repeat("aB3dE5", 6) + " for the rest\nend of notes\n"
	isolateOutputReduction(t)
	fx := fixtureExec(map[string][2]string{"show notes": {text, text}}, nil)
	if out, errOut, err := runReducedSource(t, "show notes", false, fx); err != nil || out != text || errOut != text {
		t.Errorf("shell output at the machine: %v %q %q", err, out, errOut)
	}
}
