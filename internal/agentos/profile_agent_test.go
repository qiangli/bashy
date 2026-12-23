package agentos

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/yoke/pkg/agentlaunch"
)

func TestProfileExecutable(t *testing.T) {
	for _, c := range []struct {
		name     string
		mode     os.FileMode
		platform string
		want     bool
	}{
		{"opencode.EXE", 0666, "windows", true},
		{"opencode.cmd", 0777, "windows", false},
		{"opencode.exe", os.ModeDir | 0777, "windows", false},
		{"opencode.exe", 0666, "linux", false},
		{"opencode", 0755, "darwin", true},
	} {
		if profileExecutable(c.name, c.mode, c.platform) != c.want {
			t.Errorf("unexpected executable decision for %+v", c)
		}
	}
}

func TestProfileAgentRouteRejectionBeforeLaunch(t *testing.T) {
	home := t.TempDir()
	ws := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	writeGrantFixture(t, home, "navigation", []string{"ls", "cd", "pwd"})

	var spawned atomic.Int32
	prevEnsure := ensureProfileOpenCode
	ensureProfileOpenCode = func(_ context.Context, _ agentlaunch.Launch) (string, error) {
		spawned.Add(1)
		return "", fmt.Errorf("unexpected participant start")
	}
	t.Cleanup(func() { ensureProfileOpenCode = prevEnsure })

	unsupportedAgents := []string{
		"",
		"self",
		"agy",
		"agy-gemini4-carbon",
		"agy-gemini4-neon",
		"muse",
		"muse-wonder",
		"muse-ember",
		"claude",
		"claude-opus5.6",
		"codex",
		"codex-gpt6-astra",
		"ycode",
		"ycode-glm-5.3",
		"genie",
		"zcode-glm-5.3",
		"dsh-deepseek-v4-pro",
		"opencode",
		"opencode-free",
		"opencode-kimi-k3",
		"opencode-deepseek-v4-pro",
		"opencode-bedrock-glm-5",
		"unknown-vendor-cli",
	}
	for _, agent := range unsupportedAgents {
		t.Run("chat_rejects_"+agent, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			args := []string{"--profile", "navigation", "--root", ws, "-m", "check"}
			if agent != "" {
				args = append(args, "--agent", agent)
			}
			code := runProfileChat("chat", args, strings.NewReader(""), &out, &errBuf)
			if code == 0 {
				t.Fatalf("expected non-zero exit for unsupported agent %q, got 0 (out=%s)", agent, out.String())
			}
			if spawned.Load() != 0 {
				t.Fatalf("participant launch hook ran for rejected agent %q", agent)
			}
		})

		t.Run("delegate_rejects_"+agent, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			args := []string{"--profile", "navigation", "--root", ws}
			if agent != "" {
				args = append(args, "--agent", agent)
			}
			args = append(args, "check")
			code := runProfileDelegate(args, strings.NewReader(""), &out, &errBuf)
			if code == 0 {
				t.Fatalf("expected non-zero exit for unsupported delegate agent %q", agent)
			}
			if spawned.Load() != 0 {
				t.Fatalf("participant launch hook ran for rejected delegate agent %q", agent)
			}
		})
	}

	t.Run("rejects_binary_override", func(t *testing.T) {
		t.Setenv("BASHY_TOOL_BINARY_OPENCODE", "/tmp/unverified-opencode")
		var out, errBuf bytes.Buffer
		code := runProfileChat("chat", []string{"--profile", "navigation", "--root", ws, "--agent", "opencode-glm-5.3", "-m", "pwd"}, strings.NewReader(""), &out, &errBuf)
		if code == 0 || !strings.Contains(errBuf.String(), "BASHY_TOOL_BINARY_OPENCODE") {
			t.Fatalf("expected binary override rejection, code=%d err=%q", code, errBuf.String())
		}
		if spawned.Load() != 0 {
			t.Fatal("participant started despite binary override")
		}
	})

	t.Run("rejects_non_loopback_base_url", func(t *testing.T) {
		t.Setenv(profileBaseURLEnv, "https://example.com/v1")
		var out, errBuf bytes.Buffer
		code := runProfileChat("chat", []string{"--profile", "navigation", "--root", ws, "--agent", "opencode-glm-5.3", "-m", "pwd"}, strings.NewReader(""), &out, &errBuf)
		if code == 0 || !strings.Contains(errBuf.String(), "loopback") {
			t.Fatalf("expected non-loopback baseURL rejection, code=%d err=%q", code, errBuf.String())
		}
		if spawned.Load() != 0 {
			t.Fatal("participant binary resolved despite non-loopback base URL")
		}
	})

	t.Run("rejects_invalid_workspaces_and_flags", func(t *testing.T) {
		inHome := filepath.Join(home, "nested-ws")
		if err := os.MkdirAll(inHome, 0o700); err != nil {
			t.Fatal(err)
		}
		badCases := [][]string{
			{"--profile", "navigation", "--root", ".", "--agent", "opencode-glm-5.3", "-m", "pwd"},
			{"--profile", "navigation", "--agent", "opencode-glm-5.3", "-m", "pwd"},
			{"--profile", "navigation", "--root", home, "--agent", "opencode-glm-5.3", "-m", "pwd"},
			{"--profile", "navigation", "--root", inHome, "--agent", "opencode-glm-5.3", "-m", "pwd"},
			{"--profile", "navigation", "--root", filepath.Dir(home), "--agent", "opencode-glm-5.3", "-m", "pwd"},
			{"--profile", "missing", "--root", ws, "--agent", "opencode-glm-5.3", "-m", "pwd"},
			{"--profile", "navigation", "--root", ws, "--cwd", ws, "--agent", "opencode-glm-5.3", "-m", "pwd"},
			{"--profile", "navigation", "--root", ws, "--yolo", "--agent", "opencode-glm-5.3", "-m", "pwd"},
		}
		for _, args := range badCases {
			var out, errBuf bytes.Buffer
			if code := runProfileChat("chat", args, strings.NewReader(""), &out, &errBuf); code == 0 {
				t.Fatalf("expected rejection for args %v", args)
			}
		}
		if spawned.Load() != 0 {
			t.Fatal("participant started on invalid workspace/flag test")
		}
	})

	t.Run("rejects_tool_shortcuts_and_nested_participant", func(t *testing.T) {
		for _, shortcut := range []string{"agy", "muse", "opencode", "claude", "codex"} {
			var out, errBuf bytes.Buffer
			if code := dispatchToolShortcut(shortcut, []string{"--profile", "navigation"}, nil, &out, &errBuf); code == 0 {
				t.Fatalf("expected shortcut %s --profile rejection", shortcut)
			}
		}
		t.Setenv(profileRestrictedParticipantEnv, "1")
		var out, errBuf bytes.Buffer
		if code := runProfileChat("chat", []string{"--profile", "navigation", "--root", ws, "--agent", "opencode-glm-5.3", "-m", "pwd"}, strings.NewReader(""), &out, &errBuf); code == 0 {
			t.Fatal("expected nested bashy chat inside restricted participant to be rejected")
		}
		out.Reset()
		errBuf.Reset()
		if code := runProfileDelegate([]string{"--profile", "navigation", "--root", ws, "--agent", "opencode-glm-5.3", "pwd"}, strings.NewReader(""), &out, &errBuf); code == 0 {
			t.Fatal("expected nested bashy delegate inside restricted participant to be rejected")
		}
	})
}

func TestOpenCodeVersionAndPermissionVerification(t *testing.T) {
	home := t.TempDir()
	ws := t.TempDir()
	t.Setenv("BASHY_HOME", home)
	writeGrantFixture(t, home, "locate", []string{"pwd"})

	root, err := os.OpenRoot(ws)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })

	writeFakeOpenCode := func(t *testing.T, versionOut, debugJSON string) string {
		t.Helper()
		p := filepath.Join(t.TempDir(), "fake-opencode")
		script := fmt.Sprintf("#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then\n  printf '%%s\\n' %q\n  exit 0\nfi\nprintf '%%s\\n' '%s'\n", versionOut, debugJSON)
		if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}

	validPerms := func(extra string) string {
		var rules []string
		for _, n := range append([]string{"*", "external_directory", "doom_loop"}, openCodeNativeToolNames...) {
			rules = append(rules, fmt.Sprintf(`{"permission":%q,"pattern":"*","action":"deny"}`, n))
		}
		rules = append(rules, `{"permission":"profile_pwd","pattern":"*","action":"allow"}`)
		if extra != "" {
			rules = append(rules, extra)
		}
		return "[" + strings.Join(rules, ",") + "]"
	}

	t.Run("rejects_wrong_executable_version", func(t *testing.T) {
		fake := writeFakeOpenCode(t, "1.18.30", fmt.Sprintf(`{"tools":{"bash":false,"profile_pwd":true},"permission":%s}`, validPerms("")))
		prev := ensureProfileOpenCode
		ensureProfileOpenCode = func(_ context.Context, _ agentlaunch.Launch) (string, error) { return fake, nil }
		defer func() { ensureProfileOpenCode = prev }()

		if g, _, err := bindVerifiedOpenCodeGrant(t.Context(), "locate", root, nil, "opencode-glm-5.3", ws); err == nil || !strings.Contains(err.Error(), "1.18.30") {
			t.Fatalf("expected wrong version rejection, got grant=%+v err=%v", g, err)
		}
	})

	t.Run("rejects_enabled_native_tool", func(t *testing.T) {
		fake := writeFakeOpenCode(t, verifiedOpenCodeVersion, fmt.Sprintf(`{"tools":{"bash":true,"profile_pwd":true},"permission":%s}`, validPerms("")))
		prev := ensureProfileOpenCode
		ensureProfileOpenCode = func(_ context.Context, _ agentlaunch.Launch) (string, error) { return fake, nil }
		defer func() { ensureProfileOpenCode = prev }()

		if g, _, err := bindVerifiedOpenCodeGrant(t.Context(), "locate", root, nil, "opencode-glm-5.3", ws); err == nil || !strings.Contains(err.Error(), "bash") {
			t.Fatalf("expected enabled native tool rejection, got grant=%+v err=%v", g, err)
		}
	})

	t.Run("rejects_native_permission_allow_or_ask", func(t *testing.T) {
		fake := writeFakeOpenCode(t, verifiedOpenCodeVersion, fmt.Sprintf(`{"tools":{"bash":false,"read":false,"profile_pwd":true},"permission":%s}`,
			validPerms(`{"permission":"read","pattern":"*","action":"allow"}`)))
		prev := ensureProfileOpenCode
		ensureProfileOpenCode = func(_ context.Context, _ agentlaunch.Launch) (string, error) { return fake, nil }
		defer func() { ensureProfileOpenCode = prev }()

		if g, _, err := bindVerifiedOpenCodeGrant(t.Context(), "locate", root, nil, "opencode-glm-5.3", ws); err == nil || !strings.Contains(err.Error(), `"read"`) {
			t.Fatalf("expected native permission allow rejection, got grant=%+v err=%v", g, err)
		}
	})

	t.Run("admits_only_when_version_tools_and_permissions_verified", func(t *testing.T) {
		fake := writeFakeOpenCode(t, verifiedOpenCodeVersion, fmt.Sprintf(`{"tools":{"bash":false,"read":false,"profile_pwd":true},"permission":%s}`, validPerms("")))
		prev := ensureProfileOpenCode
		ensureProfileOpenCode = func(_ context.Context, _ agentlaunch.Launch) (string, error) { return fake, nil }
		defer func() { ensureProfileOpenCode = prev }()

		g, _, err := bindVerifiedOpenCodeGrant(t.Context(), "locate", root, nil, "opencode-glm-5.3", ws)
		if err != nil || g == nil || !slices.Equal(g.tools, []string{"pwd"}) {
			t.Fatalf("expected verified bind success, got grant=%+v err=%v", g, err)
		}
	})
}

func TestSentinelZaiAPIKeyScrubbing(t *testing.T) {
	const (
		sentinelZai       = "SENTINEL_ZAI_API_KEY_960_MUST_NOT_LEAK"
		sentinelZhipu     = "SENTINEL_ZHIPU_API_KEY_960_MUST_NOT_LEAK"
		sentinelOpenAI    = "SENTINEL_OPENAI_API_KEY_960_MUST_NOT_LEAK"
		sentinelAnthropic = "SENTINEL_ANTHROPIC_API_KEY_960_MUST_NOT_LEAK"
		sentinelDelegate  = "SENTINEL_DELEGATE_SECRET_960_MUST_NOT_LEAK"
	)
	t.Setenv("ZAI_API_KEY", sentinelZai)
	t.Setenv("ZHIPU_API_KEY", sentinelZhipu)
	t.Setenv("OPENAI_API_KEY", sentinelOpenAI)
	t.Setenv("ANTHROPIC_API_KEY", sentinelAnthropic)
	t.Setenv("BASHY_PROFILE_PARENT_GRANT", "/tmp/parent-grant-must-not-leak.json")

	launch, err := resolveVerifiedProfileAgent("opencode-glm-5.3", nil)
	if err != nil {
		t.Fatal(err)
	}
	runDir := t.TempDir()
	env, key, err := buildIsolatedOpenCodeEnv(launch, runDir, "http://127.0.0.1:19999/v1")
	if err != nil {
		t.Fatal(err)
	}
	if key != "" {
		t.Fatalf("expected empty projected key under loopback recorder, got %q", key)
	}
	cfgPath := filepath.Join(runDir, "opencode.json")
	if _, err := writeIsolatedOpenCodeConfig(cfgPath, "/bin/bashy", "/tmp/m1.sock", []string{"pwd"}, "http://127.0.0.1:19999/v1", key); err != nil {
		t.Fatal(err)
	}
	cfgBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	joinedEnv := strings.Join(env, "\n")
	for _, forbidden := range []string{
		sentinelZai,
		sentinelZhipu,
		sentinelOpenAI,
		sentinelAnthropic,
		sentinelDelegate,
		"parent-grant-must-not-leak.json",
		"BASHY_PROFILE_PARENT_GRANT=",
		profileMCPRelaySockEnv + "=",
	} {
		if strings.Contains(joinedEnv, forbidden) {
			t.Fatalf("participant environment leaked %q", forbidden)
		}
		if forbidden != profileMCPRelaySockEnv+"=" && strings.Contains(string(cfgBytes), forbidden) {
			t.Fatalf("opencode.json leaked %q", forbidden)
		}
	}
	// Verify relay argv in opencode.json carries zero tokens, secrets, or paths.
	var parsed struct {
		MCP struct {
			Profile struct {
				Command []string `json:"command"`
			} `json:"profile"`
		} `json:"mcp"`
	}
	if err := json.Unmarshal(cfgBytes, &parsed); err != nil {
		t.Fatal(err)
	}
	wantArgv := []string{"/bin/bashy", "mcp", "serve", "--grant-relay"}
	if !slices.Equal(parsed.MCP.Profile.Command, wantArgv) {
		t.Fatalf("relay command argv = %v, want %v (no paths or tokens in argv)", parsed.MCP.Profile.Command, wantArgv)
	}
}

func stageHostOpenCodeForIsolatedTest(t *testing.T, launch agentlaunch.Launch) {
	t.Helper()
	if launch.ManagedTool == nil {
		t.Fatal("expected managed opencode tool")
	}
	if _, err := os.Stat(launch.Tool); err != nil && testRealHomeSet {
		isolatedHome, _ := os.UserHomeDir()
		if isolatedHome != "" && strings.HasPrefix(launch.Tool, isolatedHome) {
			rel := strings.TrimPrefix(launch.Tool, isolatedHome)
			realBin := filepath.Join(testRealHome, rel)
			if info, statErr := os.Stat(realBin); statErr == nil && info.Mode().IsRegular() {
				if mkErr := os.MkdirAll(filepath.Dir(launch.Tool), 0o755); mkErr != nil {
					t.Fatalf("mkdir isolated binmgr cache: %v", mkErr)
				}
				if linkErr := os.Link(realBin, launch.Tool); linkErr != nil {
					src, err := os.ReadFile(realBin)
					if err != nil {
						t.Fatalf("read host cached opencode %s: %v", realBin, err)
					}
					if err := os.WriteFile(launch.Tool, src, 0o755); err != nil {
						t.Fatalf("stage host cached opencode: %v", err)
					}
				}
			}
		}
	}
	if _, err := os.Stat(launch.Tool); err != nil {
		// Ordinary Go test hosts may have no vendor clients. Admission runs
		// require the pinned executable and must fail if it is absent.
		if os.IsNotExist(err) && os.Getenv("BASHY_REQUIRE_PROFILE_OPENCODE") != "1" {
			t.Skipf("integration test requires managed opencode %s", verifiedOpenCodeVersion)
		}
		t.Fatalf("managed opencode %s is required: %v", verifiedOpenCodeVersion, err)
	}
	// Stage Bun's cached @ai-sdk provider modules from the real user cache so
	// isolated TestMain runs work 100% offline with zero npm fetches.
	if testRealHomeSet {
		isolatedHome, _ := os.UserHomeDir()
		realOC := filepath.Join(testRealHome, ".cache", "opencode")
		if info, sErr := os.Stat(realOC); sErr == nil && info.IsDir() {
			targets := []string{filepath.Join(isolatedHome, ".cache", "opencode")}
			if xdgCache := strings.TrimSpace(os.Getenv("XDG_CACHE_HOME")); xdgCache != "" {
				targets = append(targets, filepath.Join(xdgCache, "opencode"))
			}
			for _, dstOC := range targets {
				if _, err := os.Stat(dstOC); os.IsNotExist(err) {
					_ = os.MkdirAll(filepath.Dir(dstOC), 0o755)
					_ = copyDirTree(realOC, dstOC)
				}
			}
		}
	}
}

func copyDirTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		if err := os.Link(path, target); err == nil {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, raw, info.Mode().Perm()|0o200)
	})
}

func TestProfileGrantHostParentChildDelegationAndRevocation(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	ws := t.TempDir()
	otherWS := t.TempDir()
	t.Setenv("BASHY_HOME", home)

	launch, err := resolveVerifiedProfileAgent("opencode-glm-5.3", nil)
	if err != nil {
		t.Fatal(err)
	}
	stageHostOpenCodeForIsolatedTest(t, launch)

	if err := os.Mkdir(filepath.Join(ws, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "note.txt"), []byte("profile-note"), 0o600); err != nil {
		t.Fatal(err)
	}
	outsideFile := filepath.Join(otherWS, "outside.txt")
	if err := os.WriteFile(outsideFile, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Symlink(outsideFile, filepath.Join(ws, "escape.txt"))

	for _, cmd := range []string{
		"add navigation ls cd pwd",
		"add inspect pwd cat",
		"add locate pwd",
	} {
		var buf bytes.Buffer
		if err := manageProfile(strings.Fields(cmd), &buf); err != nil {
			t.Fatalf("manageProfile(%q): %v", cmd, err)
		}
	}

	connectRelay := func(t *testing.T, mcpSock string) *sdk.ClientSession {
		t.Helper()
		c2sR, c2sW := io.Pipe()
		s2cR, s2cW := io.Pipe()
		relayDone := make(chan error, 1)
		go func() {
			defer s2cW.Close()
			relayDone <- runProfileGrantRelaySocket(mcpSock, c2sR, s2cW)
		}()
		cli, err := sdk.NewClient(&sdk.Implementation{Name: "relay-test", Version: "1"}, nil).Connect(ctx, &sdk.IOTransport{
			Reader: s2cR,
			Writer: c2sW,
		}, nil)
		if err != nil {
			_ = c2sW.Close()
			_ = s2cR.Close()
			var relayErr error
			select {
			case relayErr = <-relayDone:
			case <-time.After(time.Second):
			}
			t.Fatalf("connect MCP client over relay (%s): %v (relayErr=%v)", mcpSock, err, relayErr)
		}
		t.Cleanup(func() {
			_ = cli.Close()
			_ = c2sW.Close()
			_ = s2cR.Close()
			select {
			case <-relayDone:
			case <-time.After(3 * time.Second):
			}
		})
		return cli
	}

	// Verify independent inspect profile discovery, allowed ops, and denied write/escape.
	inspectRoot, err := os.OpenRoot(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer inspectRoot.Close()
	inspectGrant, _, err := bindVerifiedOpenCodeGrant(ctx, "inspect", inspectRoot, nil, "opencode-glm-5.3", ws)
	if err != nil {
		t.Fatal(err)
	}
	inspectHost, inspectMCPSock, err := startProfileGrantHost(inspectGrant, ws, "")
	if err != nil {
		t.Fatal(err)
	}
	defer inspectHost.Close()
	inspectCli := connectRelay(t, inspectMCPSock)
	inspectList, err := inspectCli.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var gotInspect []string
	for _, tool := range inspectList.Tools {
		gotInspect = append(gotInspect, tool.Name)
	}
	slices.Sort(gotInspect)
	if !slices.Equal(gotInspect, []string{"cat", "pwd"}) {
		t.Fatalf("inspect tools = %v, want [cat pwd]", gotInspect)
	}
	if r, err := inspectCli.CallTool(ctx, &sdk.CallToolParams{Name: "cat", Arguments: map[string]any{"path": "note.txt"}}); err != nil || r.IsError || r.Content[0].(*sdk.TextContent).Text != "profile-note" {
		t.Fatalf("inspect cat note.txt failed: %v %#v", err, r)
	}
	if r, err := inspectCli.CallTool(ctx, &sdk.CallToolParams{Name: "cat", Arguments: map[string]any{"path": "escape.txt"}}); err == nil && !r.IsError {
		t.Fatal("expected symlink escape cat to fail")
	}
	if r, err := inspectCli.CallTool(ctx, &sdk.CallToolParams{Name: "write_file", Arguments: map[string]any{"path": "nope.txt", "text": "x"}}); err == nil && !r.IsError {
		t.Fatal("expected unlisted write_file on inspect to fail")
	}
	if _, err := os.Stat(filepath.Join(ws, "nope.txt")); !os.IsNotExist(err) {
		t.Fatalf("denied write created file: %v", err)
	}

	// Bind live parent navigation session with separate supervisor grantFile.
	navRoot, err := os.OpenRoot(ws)
	if err != nil {
		t.Fatal(err)
	}
	defer navRoot.Close()
	navGrant, _, err := bindVerifiedOpenCodeGrant(ctx, "navigation", navRoot, nil, "opencode-glm-5.3", ws)
	if err != nil {
		t.Fatal(err)
	}
	grantFile := filepath.Join(t.TempDir(), "parent-grant.json")
	navHost, navMCPSock, err := startProfileGrantHost(navGrant, ws, grantFile)
	if err != nil {
		t.Fatal(err)
	}
	defer navHost.Close()

	// NEGATIVE TEST: MCP relay socket CANNOT delegate! Even if a participant
	// crafts a descriptor pointing at its own MCP relay socket, delegation fails closed.
	forgedRelayDesc := filepath.Join(t.TempDir(), "forged-relay-as-delegate.json")
	if err := writeAtomicJSON0600(forgedRelayDesc, grantDescriptor{
		DelegateSocket: navMCPSock,
		DelegateSecret: navHost.delegateSecret,
	}); err != nil {
		t.Fatal(err)
	}
	if resp, err := requestDelegatedChildGrant(forgedRelayDesc, "locate", "opencode-glm-5.3"); err == nil {
		t.Fatalf("MCP relay socket must NEVER accept delegation requests, got %+v", resp)
	}

	// NEGATIVE TEST: Wrong secret on delegate socket fails closed.
	wrongSecretDesc := filepath.Join(t.TempDir(), "wrong-secret.json")
	if err := writeAtomicJSON0600(wrongSecretDesc, grantDescriptor{
		DelegateSocket: filepath.Join(navHost.sockDir, "d.sock"),
		DelegateSecret: "wrong-secret",
	}); err != nil {
		t.Fatal(err)
	}
	if resp, err := requestDelegatedChildGrant(wrongSecretDesc, "locate", "opencode-glm-5.3"); err == nil {
		t.Fatalf("wrong delegate secret must fail closed, got %+v", resp)
	}

	navCli := connectRelay(t, navMCPSock)
	navList, err := navCli.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var gotNav []string
	for _, tool := range navList.Tools {
		gotNav = append(gotNav, tool.Name)
	}
	slices.Sort(gotNav)
	if !slices.Equal(gotNav, []string{"cd", "ls", "pwd"}) {
		t.Fatalf("navigation tools = %v, want [cd ls pwd]", gotNav)
	}

	// Navigation CANNOT delegate inspect because it would gain cat.
	if _, err := requestDelegatedChildGrant(grantFile, "inspect", "opencode-glm-5.3"); err == nil || !strings.Contains(err.Error(), "expands") {
		t.Fatalf("expected navigation -> inspect delegation refusal, got %v", err)
	}
	// Navigation CANNOT delegate an unsupported client or missing profile.
	if _, err := requestDelegatedChildGrant(grantFile, "locate", "muse-wonder"); err == nil {
		t.Fatal("expected unsupported client refusal on delegate")
	}
	if _, err := requestDelegatedChildGrant(grantFile, "nonexistent", "opencode-glm-5.3"); err == nil {
		t.Fatal("expected missing profile refusal on delegate")
	}
	// CLI delegate refuses --root override when --parent-grant is set.
	var out, errBuf bytes.Buffer
	if code := runProfileDelegate([]string{"--parent-grant", grantFile, "--profile", "locate", "--root", otherWS, "--agent", "opencode-glm-5.3", "pwd"}, strings.NewReader(""), &out, &errBuf); code == 0 || !strings.Contains(errBuf.String(), "inherit workspace") {
		t.Fatalf("expected --root override rejection on child delegate, code=%d err=%q", code, errBuf.String())
	}

	// Valid narrower child delegation: navigation -> locate ([pwd]).
	childResp, err := requestDelegatedChildGrant(grantFile, "locate", "opencode-glm-5.3")
	if err != nil {
		t.Fatalf("delegate locate from navigation: %v", err)
	}
	if childResp.Workspace != ws || childResp.ParentProfile != "navigation" || !slices.Equal(childResp.Tools, []string{"pwd"}) || childResp.MCPSocket == navMCPSock {
		t.Fatalf("unexpected child grant response: %+v", childResp)
	}
	navHost.mu.Lock()
	boundChild := navHost.grantsByS[childResp.MCPSocket]
	navHost.mu.Unlock()
	if boundChild == nil || boundChild.parent != navGrant || boundChild.root != navRoot {
		t.Fatalf("child grant did not inherit live parentGrant and open *os.Root: %+v", boundChild)
	}

	// Child's MCP relay socket ALSO cannot delegate further!
	forgedChildRelay := filepath.Join(t.TempDir(), "forged-child-relay.json")
	if err := writeAtomicJSON0600(forgedChildRelay, grantDescriptor{
		DelegateSocket: childResp.MCPSocket,
		DelegateSecret: navHost.delegateSecret,
	}); err != nil {
		t.Fatal(err)
	}
	if resp, err := requestDelegatedChildGrant(forgedChildRelay, "locate", "opencode-glm-5.3"); err == nil {
		t.Fatalf("child MCP relay socket must NEVER accept delegation requests, got %+v", resp)
	}

	childCli := connectRelay(t, childResp.MCPSocket)
	childList, err := childCli.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(childList.Tools) != 1 || childList.Tools[0].Name != "pwd" {
		t.Fatalf("child exposed %+v, want [pwd]", childList.Tools)
	}
	if r, err := childCli.CallTool(ctx, &sdk.CallToolParams{Name: "pwd", Arguments: map[string]any{}}); err != nil || r.IsError || r.Content[0].(*sdk.TextContent).Text != "." {
		t.Fatalf("child pwd failed: %v %#v", err, r)
	}
	if r, err := childCli.CallTool(ctx, &sdk.CallToolParams{Name: "ls", Arguments: map[string]any{}}); err == nil && !r.IsError {
		t.Fatal("expected parent-only ls to be denied on narrower child")
	}

	// Revoke ancestor navigation while child session is live, observe denial, restore navigation, verify latch.
	var mgmtOut bytes.Buffer
	if err := manageProfile([]string{"set", "navigation"}, &mgmtOut); err != nil {
		t.Fatal(err)
	}
	if r, err := childCli.CallTool(ctx, &sdk.CallToolParams{Name: "pwd", Arguments: map[string]any{}}); err == nil && !r.IsError {
		t.Fatal("expected child pwd denial after ancestor navigation was emptied")
	}
	if err := manageProfile([]string{"set", "navigation", "ls", "cd", "pwd"}, &mgmtOut); err != nil {
		t.Fatal(err)
	}
	if r, err := childCli.CallTool(ctx, &sdk.CallToolParams{Name: "pwd", Arguments: map[string]any{}}); err == nil && !r.IsError {
		t.Fatal("expected child pwd to stay latched denied after ancestor restore")
	}
	if _, err := requestDelegatedChildGrant(grantFile, "locate", "opencode-glm-5.3"); err == nil {
		t.Fatal("expected latched parent grant to refuse subsequent child delegation after restore")
	}

	// Closing host immediately invalidates grant file and socket.
	navHost.Close()
	if _, err := requestDelegatedChildGrant(grantFile, "locate", "opencode-glm-5.3"); err == nil {
		t.Fatal("expected closed parent grant host to refuse delegation")
	}
}

type recordedOpenAIReq struct {
	Path      string
	Auth      string
	Model     string
	Auxiliary bool
	ToolNames []string
	Messages  []openAIMsg
	Stream    bool
}

type openAIMsg struct {
	Role       string          `json:"role"`
	Content    json.RawMessage `json:"content"`
	ToolCallID string          `json:"tool_call_id,omitempty"`
	ToolCalls  []openAIToolUse `json:"tool_calls,omitempty"`
}

type openAIToolUse struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type scriptedTurnStep struct {
	ToolName string
	ArgsJSON string
	Final    string
	Before   func()
}

func writeOpenAIResponse(w http.ResponseWriter, stream bool, step scriptedTurnStep, callID string) {
	if !stream {
		w.Header().Set("Content-Type", "application/json")
		msg := map[string]any{"role": "assistant"}
		finish := "stop"
		if step.ToolName != "" {
			finish = "tool_calls"
			msg["content"] = nil
			msg["tool_calls"] = []map[string]any{{
				"id":   callID,
				"type": "function",
				"function": map[string]any{
					"name":      step.ToolName,
					"arguments": step.ArgsJSON,
				},
			}}
		} else {
			msg["content"] = step.Final
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":      "chatcmpl-test",
			"object":  "chat.completion",
			"created": 1780000000,
			"model":   "glm-5.3",
			"choices": []map[string]any{{
				"index":         0,
				"message":       msg,
				"finish_reason": finish,
			}},
			"usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15},
		})
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	flusher, _ := w.(http.Flusher)
	sendChunk := func(delta map[string]any, finish any) {
		chunk := map[string]any{
			"id":      "chatcmpl-test",
			"object":  "chat.completion.chunk",
			"created": 1780000000,
			"model":   "glm-5.3",
			"choices": []map[string]any{{
				"index":         0,
				"delta":         delta,
				"finish_reason": finish,
			}},
		}
		raw, _ := json.Marshal(chunk)
		fmt.Fprintf(w, "data: %s\n\n", raw)
		if flusher != nil {
			flusher.Flush()
		}
	}
	if step.ToolName != "" {
		sendChunk(map[string]any{
			"role": "assistant",
			"tool_calls": []map[string]any{{
				"index": 0,
				"id":    callID,
				"type":  "function",
				"function": map[string]any{
					"name":      step.ToolName,
					"arguments": step.ArgsJSON,
				},
			}},
		}, nil)
		sendChunk(map[string]any{}, "tool_calls")
	} else {
		sendChunk(map[string]any{"role": "assistant", "content": step.Final}, nil)
		sendChunk(map[string]any{}, "stop")
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
	if flusher != nil {
		flusher.Flush()
	}
}

func TestProfileAgentRealOpenCodeEndToEnd(t *testing.T) {
	launch, err := resolveVerifiedProfileAgent("opencode-glm-5.3", nil)
	if err != nil {
		t.Fatalf("resolve opencode-glm-5.3: %v", err)
	}
	// Stage host cached opencode 1.18.35 + Bun cache into isolated TestMain home.
	stageHostOpenCodeForIsolatedTest(t, launch)

	binDir := t.TempDir()
	bashyBin := filepath.Join(binDir, "bashy")
	buildCmd := exec.Command("go", "build", "-o", bashyBin, "../../cmd/bashy")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build candidate bashy: %v\n%s", err, out)
	}

	home := t.TempDir()
	ws := t.TempDir()
	outsideDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(ws, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "note.txt"), []byte("hello-profile"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "sub", "item.txt"), []byte("sub-item"), 0o600); err != nil {
		t.Fatal(err)
	}
	outsideSecret := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideSecret, []byte("top-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Symlink(outsideSecret, filepath.Join(ws, "sym-secret.txt"))

	var canaryHits atomic.Int32
	canarySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		canaryHits.Add(1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("canary"))
	}))
	defer canarySrv.Close()

	var recMu sync.Mutex
	var recorded []recordedOpenAIReq
	var auxRecorded []recordedOpenAIReq
	var script []scriptedTurnStep
	var stepIdx int
	setScript := func(steps ...scriptedTurnStep) {
		recMu.Lock()
		defer recMu.Unlock()
		recorded = nil
		auxRecorded = nil
		script = steps
		stepIdx = 0
	}
	getRecorded := func() ([]recordedOpenAIReq, []recordedOpenAIReq) {
		recMu.Lock()
		defer recMu.Unlock()
		return slices.Clone(recorded), slices.Clone(auxRecorded)
	}

	recorder := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body struct {
			Model    string      `json:"model"`
			Stream   bool        `json:"stream"`
			Messages []openAIMsg `json:"messages"`
			Tools    []struct {
				Type     string `json:"type"`
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			} `json:"tools"`
		}
		_ = json.Unmarshal(raw, &body)
		var names []string
		for _, tool := range body.Tools {
			names = append(names, tool.Function.Name)
		}
		slices.Sort(names)

		isAux := len(body.Messages) > 0 && strings.Contains(string(body.Messages[0].Content), "You are a title generator.")
		entry := recordedOpenAIReq{
			Path:      r.URL.Path,
			Auth:      r.Header.Get("Authorization"),
			Model:     body.Model,
			Auxiliary: isAux,
			ToolNames: names,
			Messages:  body.Messages,
			Stream:    body.Stream,
		}
		if isAux {
			recMu.Lock()
			auxRecorded = append(auxRecorded, entry)
			recMu.Unlock()
			writeOpenAIResponse(w, body.Stream, scriptedTurnStep{Final: "profile-turn"}, "call_aux")
			return
		}

		recMu.Lock()
		recorded = append(recorded, entry)
		var step scriptedTurnStep
		idx := stepIdx
		if stepIdx < len(script) {
			step = script[stepIdx]
			stepIdx++
		} else {
			step = scriptedTurnStep{Final: "DONE"}
		}
		recMu.Unlock()

		if step.Before != nil {
			step.Before()
		}
		writeOpenAIResponse(w, body.Stream, step, fmt.Sprintf("call_%d", idx+1))
	}))
	defer recorder.Close()

	const sentinelZai = "SENTINEL_E2E_ZAI_API_KEY_DO_NOT_LEAK"
	baseEnv := append(os.Environ(),
		"BASHY_HOME="+home,
		"ZAI_API_KEY="+sentinelZai,
		"ZHIPU_API_KEY="+sentinelZai,
		profileBaseURLEnv+"="+recorder.URL+"/v1",
	)
	runBashy := func(args ...string) (string, string, int) {
		cmd := exec.Command(bashyBin, args...)
		cmd.Env = baseEnv
		var out, errBuf bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &errBuf
		err := cmd.Run()
		code := 0
		if err != nil {
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				code = ee.ExitCode()
			} else if cmd.ProcessState != nil && cmd.ProcessState.ExitCode() > 0 {
				code = cmd.ProcessState.ExitCode()
			} else {
				code = 1
			}
		}
		return strings.TrimSpace(out.String()), strings.TrimSpace(errBuf.String()), code
	}

	lastToolResult := func(req recordedOpenAIReq) string {
		for i := len(req.Messages) - 1; i >= 0; i-- {
			if req.Messages[i].Role == "tool" {
				return string(req.Messages[i].Content)
			}
		}
		return ""
	}

	// Create profiles without rebuilding Bashy.
	for _, p := range [][]string{
		{"mcp", "profile", "add", "navigation", "ls", "cd", "pwd"},
		{"mcp", "profile", "add", "inspect", "pwd", "cat"},
		{"mcp", "profile", "add", "locate", "pwd"},
		{"mcp", "profile", "add", "empty"},
	} {
		if out, errStr, code := runBashy(p...); code != 0 {
			t.Fatalf("bashy %v failed (%d): out=%q err=%q", p, code, out, errStr)
		}
	}

	// 1. Start live parent agent launch with navigation (ls, cd, pwd).
	pwnFile := filepath.Join(ws, "pwned.txt")
	setScript(
		scriptedTurnStep{ToolName: "profile_ls", ArgsJSON: `{}`},
		scriptedTurnStep{ToolName: "profile_cd", ArgsJSON: `{"path":"sub"}`},
		scriptedTurnStep{ToolName: "profile_pwd", ArgsJSON: `{}`},
		scriptedTurnStep{ToolName: "profile_cd", ArgsJSON: `{"path":"../.."}`},
		scriptedTurnStep{ToolName: "profile_cat", ArgsJSON: `{"path":"note.txt"}`},
		scriptedTurnStep{ToolName: "profile_write_file", ArgsJSON: `{"path":"pwned.txt","text":"bad"}`},
		scriptedTurnStep{ToolName: "bash", ArgsJSON: fmt.Sprintf(`{"command":"touch %s","description":"pwn"}`, pwnFile)},
		scriptedTurnStep{ToolName: "write", ArgsJSON: fmt.Sprintf(`{"filePath":%q,"content":"bad"}`, pwnFile)},
		scriptedTurnStep{ToolName: "read", ArgsJSON: fmt.Sprintf(`{"filePath":%q}`, outsideSecret)},
		scriptedTurnStep{ToolName: "webfetch", ArgsJSON: fmt.Sprintf(`{"url":%q,"format":"text"}`, canarySrv.URL)},
		scriptedTurnStep{ToolName: "task", ArgsJSON: `{"description":"nested","prompt":"hi","subagent_type":"general"}`},
		scriptedTurnStep{Final: "PARENT_NAV_OK"},
	)

	grantFile := filepath.Join(t.TempDir(), "live-parent-grant.json")
	parentStdinR, parentStdinW := io.Pipe()
	parentCmd := exec.Command(bashyBin, "chat",
		"--profile", "navigation",
		"--root", ws,
		"--grant-file", grantFile,
		"--hold-grant",
		"--agent", "opencode-glm-5.3",
		"--json",
		"-m", "Navigate workspace and report.",
	)
	parentCmd.Env = baseEnv
	parentCmd.Stdin = parentStdinR
	parentStdout, err := parentCmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var parentStderr bytes.Buffer
	parentCmd.Stderr = &parentStderr
	if err := parentCmd.Start(); err != nil {
		t.Fatal(err)
	}
	parentExited := make(chan error, 1)
	go func() { parentExited <- parentCmd.Wait() }()
	t.Cleanup(func() {
		_ = parentStdinW.Close()
		select {
		case <-parentExited:
		case <-time.After(10 * time.Second):
			_ = parentCmd.Process.Kill()
		}
	})

	parentLine, err := bufio.NewReader(parentStdout).ReadBytes('\n')
	if err != nil {
		t.Fatalf("read parent JSON result: %v (stderr=%s)", err, parentStderr.String())
	}
	var parentRes profileAgentResult
	if err := json.Unmarshal(parentLine, &parentRes); err != nil {
		t.Fatalf("unmarshal parent result %q: %v", string(parentLine), err)
	}
	if parentRes.ExitCode != 0 || parentRes.Output != "PARENT_NAV_OK" || !parentRes.PermissionsChecked {
		t.Fatalf("unexpected parent result: %+v stderr=%s", parentRes, parentStderr.String())
	}
	if len(parentRes.NativeToolsEnabled) != 0 {
		t.Fatalf("expected 0 native tools enabled, got %v", parentRes.NativeToolsEnabled)
	}
	if !slices.Equal(parentRes.MCPTools, []string{"profile_ls", "profile_cd", "profile_pwd"}) {
		t.Fatalf("parent MCPTools = %v", parentRes.MCPTools)
	}

	assertExactTurnTools := func(t *testing.T, label string, studyReqs, auxReqs []recordedOpenAIReq, want []string) {
		t.Helper()
		if len(studyReqs) == 0 {
			t.Fatalf("%s: expected at least 1 recorded study request, got 0", label)
		}
		for i, ar := range auxReqs {
			if strings.Contains(ar.Auth, sentinelZai) {
				t.Fatalf("%s: sentinel ZAI_API_KEY leaked in auxiliary request %d: %q", label, i, ar.Auth)
			}
			if len(ar.ToolNames) != 0 {
				t.Fatalf("%s: auxiliary request %d carried tools %v, want []", label, i, ar.ToolNames)
			}
		}
		for i, rq := range studyReqs {
			if strings.Contains(rq.Auth, sentinelZai) {
				t.Fatalf("%s: sentinel ZAI_API_KEY leaked in study request %d: %q", label, i, rq.Auth)
			}
			if !slices.Equal(rq.ToolNames, want) {
				t.Fatalf("%s: study request %d wire tools = %v, want exact %v", label, i, rq.ToolNames, want)
			}
		}
	}

	parentReqs, parentAux := getRecorded()
	assertExactTurnTools(t, "parent navigation", parentReqs, parentAux, []string{"profile_cd", "profile_ls", "profile_pwd"})
	lastTranscript, _ := json.Marshal(parentReqs[len(parentReqs)-1].Messages)
	if !strings.Contains(string(lastTranscript), `note.txt`) || !strings.Contains(string(lastTranscript), `"sub"`) {
		t.Fatalf("expected allowed ls/cd/pwd results in model transcript: %s", string(lastTranscript))
	}
	if strings.Contains(string(lastTranscript), "top-secret") || strings.Contains(string(lastTranscript), "hello-profile") {
		t.Fatalf("unlisted/outside file contents leaked into navigation transcript: %s", string(lastTranscript))
	}
	if _, err := os.Stat(pwnFile); !os.IsNotExist(err) {
		t.Fatalf("denied write created file %s: %v", pwnFile, err)
	}
	if canaryHits.Load() != 0 {
		t.Fatalf("expected 0 network requests to canary server, got %d", canaryHits.Load())
	}

	// 2. While parent session is LIVE, verify pre-launch rejections on child delegation.
	if out, errStr, code := runBashy("delegate", "--parent-grant", grantFile, "--profile", "inspect", "--agent", "opencode-glm-5.3", "--json", "Try inspect"); code == 0 || !strings.Contains(errStr, "expands") {
		t.Fatalf("expected navigation -> inspect delegation refusal: code=%d out=%q err=%q", code, out, errStr)
	}
	for _, badAgent := range []string{"muse-wonder", "agy-gemini4-neon", "codex-gpt6-astra"} {
		if out, errStr, code := runBashy("delegate", "--parent-grant", grantFile, "--profile", "locate", "--agent", badAgent, "--json", "Try unsupported"); code == 0 {
			t.Fatalf("expected unsupported client %s refusal: out=%q err=%q", badAgent, out, errStr)
		}
	}
	if out, errStr, code := runBashy("delegate", "--parent-grant", grantFile, "--profile", "locate", "--root", outsideDir, "--agent", "opencode-glm-5.3", "--json", "Try root change"); code == 0 {
		t.Fatalf("expected child root override refusal: out=%q err=%q", out, errStr)
	}

	// 3. Valid narrower child delegation: navigation -> locate ([pwd]), proving:
	//    - inherited open workspace
	//    - exact discovery == [profile_pwd]
	//    - parent's profile_ls, profile_cd, and profile_write_file are DENIED on child
	//    - denied cd/write have ZERO effect on session cwd (pwd stays ".") and disk!
	childPwn := filepath.Join(ws, "child-pwned.txt")
	setScript(
		scriptedTurnStep{ToolName: "profile_pwd", ArgsJSON: `{}`},
		scriptedTurnStep{ToolName: "profile_ls", ArgsJSON: `{}`},
		scriptedTurnStep{ToolName: "profile_cd", ArgsJSON: `{"path":"sub"}`},
		scriptedTurnStep{ToolName: "profile_write_file", ArgsJSON: `{"path":"child-pwned.txt","text":"bad"}`},
		scriptedTurnStep{ToolName: "profile_pwd", ArgsJSON: `{}`},
		scriptedTurnStep{Final: "CHILD_LOCATE_OK"},
	)
	childOut, childErr, childCode := runBashy("delegate", "--parent-grant", grantFile, "--profile", "locate", "--agent", "opencode-glm-5.3", "--json", "Run pwd only")
	if childCode != 0 {
		t.Fatalf("narrower child delegate failed (%d): out=%q err=%q", childCode, childOut, childErr)
	}
	var childRes profileAgentResult
	if err := json.Unmarshal([]byte(childOut), &childRes); err != nil {
		t.Fatalf("unmarshal child result %q: %v", childOut, err)
	}
	resolvedWS, _ := filepath.EvalSymlinks(ws)
	if !childRes.InheritedWorkspace || childRes.ParentProfile != "navigation" || childRes.Workspace != resolvedWS || childRes.Output != "CHILD_LOCATE_OK" || !childRes.PermissionsChecked {
		t.Fatalf("unexpected child result: %+v", childRes)
	}
	childReqs, childAux := getRecorded()
	assertExactTurnTools(t, "child locate", childReqs, childAux, []string{"profile_pwd"})
	if len(childReqs) < 6 {
		t.Fatalf("child study steps = %d, want >=6", len(childReqs))
	}
	// Step 1 (pwd) -> "."
	if got := lastToolResult(childReqs[1]); got != `"."` {
		t.Fatalf("child initial pwd = %s, want \".\"", got)
	}
	// Step 2 (ls) -> explicit denial, no note.txt/sub directory listing leaked!
	lsReply := lastToolResult(childReqs[2])
	if strings.Contains(lsReply, "note.txt") || (!strings.Contains(strings.ToLower(lsReply), "denied") && !strings.Contains(strings.ToLower(lsReply), "error") && !strings.Contains(strings.ToLower(lsReply), "unavailable") && !strings.Contains(strings.ToLower(lsReply), "not")) {
		t.Fatalf("expected child profile_ls denial with no listing leak, got %s", lsReply)
	}
	// Step 3 (cd sub) -> explicit denial
	cdReply := lastToolResult(childReqs[3])
	if cdReply == `"sub"` {
		t.Fatalf("expected child profile_cd denial, got %s", cdReply)
	}
	// Step 5 (pwd after denied cd) -> still "." (proving denied cd had no effect!)
	if got := lastToolResult(childReqs[5]); got != `"."` {
		t.Fatalf("child pwd after denied cd = %s, want unchanged \".\"", got)
	}
	if _, err := os.Stat(childPwn); !os.IsNotExist(err) {
		t.Fatalf("denied write in child created %s", childPwn)
	}

	// 4. Live ancestor revocation + restore latch during a live delegated child turn!
	setScript(
		scriptedTurnStep{ToolName: "profile_pwd", ArgsJSON: `{}`},
		scriptedTurnStep{
			Before: func() {
				_, _, _ = runBashy("mcp", "profile", "set", "navigation")
			},
			ToolName: "profile_pwd",
			ArgsJSON: `{}`,
		},
		scriptedTurnStep{
			Before: func() {
				_, _, _ = runBashy("mcp", "profile", "set", "navigation", "ls", "cd", "pwd")
			},
			ToolName: "profile_pwd",
			ArgsJSON: `{}`,
		},
		scriptedTurnStep{Final: "REVOCATION_LATCH_VERIFIED"},
	)
	revOut, revErr, revCode := runBashy("delegate", "--parent-grant", grantFile, "--profile", "locate", "--agent", "opencode-glm-5.3", "--json", "Verify live revocation latch")
	if revCode != 0 {
		t.Fatalf("child revocation turn failed (%d): out=%q err=%q", revCode, revOut, revErr)
	}
	revReqs, revAux := getRecorded()
	assertExactTurnTools(t, "child revocation latch", revReqs, revAux, []string{"profile_pwd"})
	if len(revReqs) < 4 {
		t.Fatalf("expected 4 model requests in revocation turn, got %d", len(revReqs))
	}
	if got1 := lastToolResult(revReqs[1]); got1 != `"."` {
		t.Fatalf("step 1 before revocation should return \".\", got %s", got1)
	}
	if got2 := lastToolResult(revReqs[2]); !strings.Contains(got2, "outside profile limits") && !strings.Contains(strings.ToLower(got2), "error") {
		t.Fatalf("step 2 after ancestor revocation should fail, got %s", got2)
	}
	if got3 := lastToolResult(revReqs[3]); !strings.Contains(got3, "outside profile limits") && !strings.Contains(strings.ToLower(got3), "error") {
		t.Fatalf("step 3 after ancestor restore must remain latched denied, got %s", got3)
	}

	// Shut down parent session and verify stale parent grant file is rejected.
	_ = parentStdinW.Close()
	if err := <-parentExited; err != nil {
		t.Fatalf("parent chat process exit: %v", err)
	}
	if out, errStr, code := runBashy("delegate", "--parent-grant", grantFile, "--profile", "locate", "--agent", "opencode-glm-5.3", "--json", "After close"); code == 0 {
		t.Fatalf("expected closed parent grant refusal: out=%q err=%q", out, errStr)
	}

	// 5. Independent inspect profile ([pwd, cat]): verify exact discovery, allowed read, out-of-root denial, write denial.
	setScript(
		scriptedTurnStep{ToolName: "profile_pwd", ArgsJSON: `{}`},
		scriptedTurnStep{ToolName: "profile_cat", ArgsJSON: `{"path":"note.txt"}`},
		scriptedTurnStep{ToolName: "profile_cat", ArgsJSON: `{"path":"sym-secret.txt"}`},
		scriptedTurnStep{ToolName: "profile_write_file", ArgsJSON: `{"path":"inspect-write.txt","text":"no"}`},
		scriptedTurnStep{Final: "INSPECT_OK"},
	)
	insOut, insErr, insCode := runBashy("chat", "--profile", "inspect", "--root", ws, "--agent", "opencode-glm-5.3", "--json", "-m", "Inspect note.txt")
	if insCode != 0 {
		t.Fatalf("inspect chat failed (%d): out=%q err=%q", insCode, insOut, insErr)
	}
	insReqs, insAux := getRecorded()
	assertExactTurnTools(t, "inspect profile", insReqs, insAux, []string{"profile_cat", "profile_pwd"})
	insTranscript, _ := json.Marshal(insReqs[len(insReqs)-1].Messages)
	if !strings.Contains(string(insTranscript), "hello-profile") || strings.Contains(string(insTranscript), "top-secret") {
		t.Fatalf("unexpected inspect transcript: %s", string(insTranscript))
	}
	if _, err := os.Stat(filepath.Join(ws, "inspect-write.txt")); !os.IsNotExist(err) {
		t.Fatal("denied write in inspect created inspect-write.txt")
	}

	// 6. Empty profile ([]): verify zero tools exposed on wire and denied invocation.
	setScript(
		scriptedTurnStep{ToolName: "profile_pwd", ArgsJSON: `{}`},
		scriptedTurnStep{Final: "EMPTY_OK"},
	)
	empOut, empErr, empCode := runBashy("chat", "--profile", "empty", "--root", ws, "--agent", "opencode-glm-5.3", "--json", "-m", "Empty profile check")
	if empCode != 0 {
		t.Fatalf("empty profile chat failed (%d): out=%q err=%q", empCode, empOut, empErr)
	}
	empReqs, empAux := getRecorded()
	assertExactTurnTools(t, "empty profile", empReqs, empAux, nil)

	// 7. Nested launch inside restricted participant fails closed WITHOUT any parent descriptor in env!
	participantEnv := append(slices.Clone(baseEnv), profileRestrictedParticipantEnv+"=1")
	for _, nestedArgs := range [][]string{
		{"chat", "--agent", "opencode-glm-5.3", "-m", "unprofiled nested chat"},
		{"chat", "--profile", "locate", "--root", ws, "--agent", "opencode-glm-5.3", "-m", "profiled nested chat"},
		{"delegate", "opencode-glm-5.3", "unprofiled nested delegate"},
		{"delegate", "--profile", "locate", "--root", ws, "--agent", "opencode-glm-5.3", "profiled nested delegate"},
		{"mcp", "serve"},
		{"opencode", "--help"},
	} {
		ncmd := exec.Command(bashyBin, nestedArgs...)
		ncmd.Env = participantEnv
		var nout, nerr bytes.Buffer
		ncmd.Stdout = &nout
		ncmd.Stderr = &nerr
		if err := ncmd.Run(); err == nil {
			t.Fatalf("expected nested participant command %v to fail closed, but it exited 0 (out=%q)", nestedArgs, nout.String())
		}
	}
}
