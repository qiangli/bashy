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
