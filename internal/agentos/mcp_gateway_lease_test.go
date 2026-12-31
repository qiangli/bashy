package agentos

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/weave"
)

func TestGatewayRefusesSprintLeaseTokenReads(t *testing.T) {
	ctx, connect := mcpOutpostGatewayServer(t, "")
	home := os.Getenv("HOME")
	storeDir, err := weave.SprintStoreDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(storeDir, 0700); err != nil {
		t.Fatal(err)
	}
	tokenVal := "a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f90"
	tokenName := "lease-1-00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff.token"
	tokenPath := filepath.Join(storeDir, tokenName)
	if err := os.WriteFile(tokenPath, []byte(tokenVal), 0600); err != nil {
		t.Fatal(err)
	}

	otherDir := filepath.Join(home, "other")
	if err := os.MkdirAll(otherDir, 0755); err != nil {
		t.Fatal(err)
	}
	siblingDir := filepath.Join(filepath.Dir(storeDir), "sibling")
	if err := os.MkdirAll(siblingDir, 0755); err != nil {
		t.Fatal(err)
	}
	cleanDir := filepath.Join(home, "clean")
	if err := os.MkdirAll(cleanDir, 0755); err != nil {
		t.Fatal(err)
	}
	notesPath := filepath.Join(otherDir, "notes.txt")
	if err := os.WriteFile(notesPath, []byte("hello world\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "readme.txt"), []byte("top note\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cleanDir, "item.txt"), []byte("needle here\n"), 0600); err != nil {
		t.Fatal(err)
	}

	fileLink := filepath.Join(otherDir, "link.txt")
	if err := os.Symlink(tokenPath, fileLink); err != nil {
		t.Fatal(err)
	}
	dirLink := filepath.Join(otherDir, "sdir")
	if err := os.Symlink(storeDir, dirLink); err != nil {
		t.Fatal(err)
	}
	hardLink := filepath.Join(otherDir, "hard.txt")
	if err := os.Link(tokenPath, hardLink); err != nil {
		t.Fatal(err)
	}

	relFromHome, err := filepath.Rel(home, tokenPath)
	if err != nil {
		t.Fatal(err)
	}
	dotDotPath := otherDir + string(filepath.Separator) + ".." + string(filepath.Separator) + relFromHome

	cases := []struct {
		label string
		dir   string
		name  string
		args  []string
	}{
		{"direct absolute", home, "cat", []string{tokenPath}},
		{"relative from home", home, "cat", []string{relFromHome}},
		{"dot-dot path", otherDir, "cat", []string{dotDotPath}},
		{"relative from sibling", siblingDir, "cat", []string{filepath.Join("..", "sprint", tokenName)}},
		{"inside sprint store dir", storeDir, "cat", []string{tokenName}},
		{"symlink to token", otherDir, "cat", []string{"link.txt"}},
		{"symlink to store dir", otherDir, "cat", []string{filepath.Join("sdir", tokenName)}},
		{"hard link to token", otherDir, "cat", []string{"hard.txt"}},
		{"head on symlink", otherDir, "head", []string{"-n", "1", "link.txt"}},
		{"grep -f separate", otherDir, "grep", []string{"-f", "link.txt", "notes.txt"}},
		{"grep -f attached", otherDir, "grep", []string{"-flink.txt", "notes.txt"}},
		{"grep --file=", otherDir, "grep", []string{"--file=link.txt", "notes.txt"}},
		{"diff file arg", otherDir, "diff", []string{"link.txt", "notes.txt"}},
		{"grep recursive on store", otherDir, "grep", []string{"-r", ".", storeDir}},
		{"grep recursive on store symlink", otherDir, "grep", []string{"-r", ".", "sdir"}},
		{"grep recursive on ancestor", otherDir, "grep", []string{"-r", ".", filepath.Dir(storeDir)}},
		{"grep recursive on dir with token link", cleanDir, "grep", []string{"-r", ".", otherDir}},
		{"grep recursive default cwd in store", storeDir, "grep", []string{"-r", "."}},
		{"base64 on link", otherDir, "base64", []string{"link.txt"}},
		{"jq rawfile on link", otherDir, "jq", []string{"--rawfile", "t", "link.txt", "-n", "$t"}},
		{"cp preview on link", otherDir, "cp", []string{"link.txt", "copy.txt"}},
	}

	for i, tc := range cases {
		t.Run(tc.label, func(t *testing.T) {
			key := "lease-read-" + string(rune('a'+i))
			res := mcpSessionCall(t, ctx, connect(mcpGatewayTransport{key, key}), "run_tool", map[string]any{
				"name": tc.name,
				"args": tc.args,
				"dir":  tc.dir,
			})
			raw, _ := json.Marshal(res)
			if !res.IsError || !strings.Contains(string(raw), "sprint lease token files") {
				t.Fatalf("sync run_tool did not refuse %s %v with lease message: %s", tc.name, tc.args, raw)
			}
			if strings.Contains(string(raw), tokenVal) || strings.Contains(string(raw), "sha256") {
				t.Fatalf("sync run_tool leaked token or hashed file: %s", raw)
			}

			t.Chdir(tc.dir)
			for _, verb := range []string{"plan", "run"} {
				var out, errout bytes.Buffer
				cmdArgs := append([]string{verb, "--caller", "member", "--", tc.name}, tc.args...)
				code := dispatchGateway(ctx, cmdArgs, &out, &errout)
				combined := out.String() + errout.String()
				if code == 0 || !strings.Contains(combined, "sprint lease token files") {
					t.Fatalf("pull gateway %s did not refuse %s %v with lease message: code=%d out=%q", verb, tc.name, tc.args, code, combined)
				}
				if strings.Contains(combined, tokenVal) || strings.Contains(combined, "sha256") {
					t.Fatalf("pull gateway %s leaked token or hashed file: %q", verb, combined)
				}
			}
		})
	}

	// Ordinary reads in home and clean workspace remain allowed.
	res := mcpSessionCall(t, ctx, connect(mcpGatewayTransport{"ok-home", "ok-home"}), "run_tool", map[string]any{
		"name": "cat",
		"args": []string{"readme.txt"},
		"dir":  home,
	})
	if res.IsError {
		t.Fatalf("ordinary read in home refused: %+v", res)
	}
	res = mcpSessionCall(t, ctx, connect(mcpGatewayTransport{"ok-grep", "ok-grep"}), "run_tool", map[string]any{
		"name": "grep",
		"args": []string{"-r", "needle", cleanDir},
		"dir":  cleanDir,
	})
	if res.IsError {
		t.Fatalf("ordinary recursive grep in clean dir refused: %+v", res)
	}
}

func TestGatewayMasksStoreLeaseTokensKeepsChecksums(t *testing.T) {
	ctx, connect := mcpOutpostGatewayServer(t, "")
	storeDir, err := weave.SprintStoreDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(storeDir, 0700); err != nil {
		t.Fatal(err)
	}
	realTok := "11223344556677889900aabbccddeeff11223344556677889900aabbccddeeff"
	if err := os.WriteFile(filepath.Join(storeDir, "lease-2-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.token"), []byte(realTok), 0600); err != nil {
		t.Fatal(err)
	}
	checksum1 := "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	checksum2 := "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
	body := "sha256: " + checksum1 + "\n" +
		"other: " + checksum2 + "\n" +
		"leaked: " + realTok + "\n" +
		"upper: " + strings.ToUpper(realTok) + "\n"

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "report.txt"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}

	check := func(label, got string) {
		t.Helper()
		if strings.Contains(got, realTok) || strings.Contains(got, strings.ToUpper(realTok)) {
			t.Errorf("%s leaked store token: %q", label, got)
		}
		if !strings.Contains(got, "[redacted:sprint-lease-token]") {
			t.Errorf("%s missing lease redaction marker: %q", label, got)
		}
		if !strings.Contains(got, checksum1) || !strings.Contains(got, checksum2) {
			t.Errorf("%s masked unrelated 64-hex checksum: %q", label, got)
		}
	}

	res := mcpSessionCall(t, ctx, connect(mcpGatewayTransport{"mask-live", "mask-live"}), "run_tool", map[string]any{
		"name": "cat",
		"args": []string{"report.txt"},
		"dir":  dir,
	})
	raw, _ := json.Marshal(res.StructuredContent)
	var live yokemcp.RunToolOutput
	if err := json.Unmarshal(raw, &live); err != nil || live.ExitCode != 0 {
		t.Fatalf("live read failed: %v %s", err, raw)
	}
	check("live", live.Stdout)

	t.Chdir(dir)
	var pulled, errout bytes.Buffer
	if code := dispatchGateway(ctx, []string{"run", "--caller", "member", "--", "cat", "report.txt"}, &pulled, &errout); code != 0 {
		t.Fatalf("pull read failed: %d %q %q", code, pulled.String(), errout.String())
	}
	check("pull", pulled.String())
}

// TestGatewayLeaseTokenTraversalRefusalNamesWayOn verifies that a traversal
// refusal over an ancestor of the sprint store must
// name a way on (without naming the token file), that hinted call must
// actually run once the store is genuinely excluded, and a call that only
// looks like it excludes the store must stay refused.
func TestGatewayLeaseTokenTraversalRefusalNamesWayOn(t *testing.T) {
	ctx, connect := mcpOutpostGatewayServer(t, "")
	storeDir, err := weave.SprintStoreDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(storeDir, 0700); err != nil {
		t.Fatal(err)
	}
	tokenVal := "a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f90"
	tokenName := "lease-3-00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff.token"
	if err := os.WriteFile(filepath.Join(storeDir, tokenName), []byte(tokenVal), 0600); err != nil {
		t.Fatal(err)
	}

	// ancestor is the folder that contains the sprint store: a recursive
	// search rooted here reaches the store.
	ancestor := filepath.Dir(storeDir)
	excludeName := filepath.Base(storeDir) // the directory an exclude flag must actually name

	if err := os.WriteFile(filepath.Join(ancestor, "data.txt"), []byte("needle here\n"), 0600); err != nil {
		t.Fatal(err)
	}

	n := 0
	call := func(name string, args []string) (string, bool) {
		t.Helper()
		n++
		key := "wayon-" + name + "-" + string(rune('a'+n))
		res := mcpSessionCall(t, ctx, connect(mcpGatewayTransport{key, key}), "run_tool", map[string]any{
			"name": name,
			"args": args,
			"dir":  ancestor,
		})
		raw, _ := json.Marshal(res)
		return string(raw), res.IsError
	}

	// Red: a plain recursive search over the ancestor is refused, and the
	// refusal names the way on without naming the token file.
	raw, isErr := call("grep", []string{"-r", "needle", "."})
	if !isErr || !strings.Contains(raw, "sprint lease token files") {
		t.Fatalf("ancestor traversal was not refused: %s", raw)
	}
	if !strings.Contains(raw, "--exclude-dir="+excludeName) ||
		!strings.Contains(raw, "--exclude="+excludeName) {
		t.Fatalf("refusal did not name the way on: %s", raw)
	}
	// find has no let-through, so the hint must not advertise one.
	if strings.Contains(raw, "-path") || strings.Contains(raw, "-prune") {
		t.Fatalf("refusal still advertises a find let-through: %s", raw)
	}
	if strings.Contains(raw, tokenName) || strings.Contains(raw, tokenVal) {
		t.Fatalf("refusal leaked the token file or value: %s", raw)
	}

	// Green: the hinted grep call, leaving the named folder out, runs.
	raw, isErr = call("grep", []string{"-r", "--exclude-dir=" + excludeName, "needle", "."})
	if isErr {
		t.Fatalf("hinted grep was refused: %s", raw)
	}
	if !strings.Contains(raw, "needle here") {
		t.Fatalf("hinted grep did not find the needle: %s", raw)
	}

	// Still red: an exclude naming the wrong folder only looks like it
	// leaves the store out.
	raw, isErr = call("grep", []string{"-r", "--exclude-dir=not-the-store", "needle", "."})
	if !isErr || !strings.Contains(raw, "sprint lease token files") {
		t.Fatalf("look-alike grep exclude was not refused: %s", raw)
	}

	// find and tar carry the "exec" effect, which this test policy gates
	// behind pull-route approval regardless of the lease check; use the pull
	// gateway's "run" verb with the member caller, as the rest of this suite
	// does, so only the lease logic is under test.
	t.Chdir(ancestor)
	run := func(name string, args []string) (string, int) {
		t.Helper()
		var out, errout bytes.Buffer
		cmdArgs := append([]string{"run", "--caller", "member", "--", name}, args...)
		code := dispatchGateway(ctx, cmdArgs, &out, &errout)
		return out.String() + errout.String(), code
	}

	// Still red: find gets no directory-exclusion rule over an ancestor of
	// the sprint store, whether -prune is paired with the store path or with
	// another clause.
	combined, code := run("find", []string{".", "-path", storeDir, "-prune", "-o", "-name", "data.txt", "-print"})
	if code == 0 || !strings.Contains(combined, "sprint lease token files") {
		t.Fatalf("find -path/-prune on the store was not refused: code=%d %q", code, combined)
	}

	combined, code = run("find", []string{".", "-name", "node_modules", "-prune", "-o", "-path", storeDir, "-print"})
	if code == 0 || !strings.Contains(combined, "sprint lease token files") {
		t.Fatalf("find with -prune and -o store clause was not refused: code=%d %q", code, combined)
	}

	// Still red: the same -path value without -prune never actually prunes
	// anything, so it only looks like it leaves the store out.
	combined, code = run("find", []string{".", "-path", storeDir})
	if code == 0 || !strings.Contains(combined, "sprint lease token files") {
		t.Fatalf("find without -prune was not refused: code=%d %q", code, combined)
	}

	// Green: tar --exclude leaves the store out.
	combined, code = run("tar", []string{"-cf", filepath.Join(ancestor, "out.tar"), "--exclude=" + excludeName, "."})
	if strings.Contains(combined, "sprint lease token files") {
		t.Fatalf("hinted tar was refused: code=%d %q", code, combined)
	}

	// Still red: tar --exclude naming the wrong folder only looks like it
	// leaves the store out.
	combined, code = run("tar", []string{"-cf", filepath.Join(ancestor, "out2.tar"), "--exclude=not-the-store", "."})
	if code == 0 || !strings.Contains(combined, "sprint lease token files") {
		t.Fatalf("look-alike tar exclude was not refused: code=%d %q", code, combined)
	}
}
