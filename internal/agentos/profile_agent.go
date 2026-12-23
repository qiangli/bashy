// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/yoke/pkg/agentlaunch"
	"github.com/qiangli/yoke/pkg/chat"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/secrets"
)

const (
	profileAgentSchemaVersion       = "bashy-profile-agent-v1"
	verifiedOpenCodeVersion         = "1.18.35"
	profileRestrictedParticipantEnv = "BASHY_PROFILE_RESTRICTED_PARTICIPANT"
	profileMCPRelaySockEnv          = "BASHY_MCP_RELAY_SOCK"
	profileBaseURLEnv               = "BASHY_PROFILE_OPENAI_BASE_URL"
)

var (
	profileFleetCatalog   = func() *fleet.Catalog { return fleet.New() }
	ensureProfileOpenCode = agentlaunch.EnsureManaged
	profileSelfExecutable = os.Executable
)

// All built-in tools observed in OpenCode 1.18.35 plus documented tool ids.
// Every one is explicitly disabled in tools and denied in permission, and
// verified via `opencode --pure debug agent build` before minting a grant or
// starting a turn.
var openCodeNativeToolNames = []string{
	"invalid",
	"question",
	"bash",
	"read",
	"glob",
	"grep",
	"edit",
	"write",
	"list",
	"patch",
	"task",
	"webfetch",
	"todowrite",
	"todoread",
	"websearch",
	"codesearch",
	"lsp",
	"batch",
	"skill",
	"plan_enter",
	"plan_exit",
}

func profileAgentFlag(arg string) bool {
	name, _, _ := strings.Cut(arg, "=")
	switch name {
	case "--profile", "--root", "--grant-file", "--parent-grant", "--parent-socket", "--hold-grant":
		return true
	default:
		return false
	}
}

func isAllowedRestrictedParticipantRelay(args []string) bool {
	return len(args) == 3 && args[0] == "mcp" && args[1] == "serve" && args[2] == "--grant-relay"
}

func restrictedParticipantActive() bool {
	return strings.TrimSpace(os.Getenv(profileRestrictedParticipantEnv)) != ""
}

func hasProfileAgentArgs(args []string) bool {
	if restrictedParticipantActive() {
		return true
	}
	for _, a := range args {
		if a == "--" {
			break
		}
		if profileAgentFlag(a) {
			return true
		}
	}
	return false
}

func refuseUnsupportedProfileSurface(surface string, stderr io.Writer) int {
	fmt.Fprintf(stderr, "bashy %s: named command profiles are not supported on %q because native tool controls are unverified; use bashy chat --profile NAME --root DIR --agent opencode-glm-5.3 -m PROMPT\n", surface, surface)
	return 2
}

type profileAgentResult struct {
	SchemaVersion      string   `json:"schema_version"`
	Mode               string   `json:"mode"`
	Client             string   `json:"client"`
	ClientVersion      string   `json:"client_version"`
	Agent              string   `json:"agent"`
	Model              string   `json:"model"`
	Profile            string   `json:"profile"`
	ParentProfile      string   `json:"parent_profile,omitempty"`
	Tools              []string `json:"tools"`
	MCPTools           []string `json:"mcp_tools"`
	NativeToolsEnabled []string `json:"native_tools_enabled"`
	PermissionsChecked bool     `json:"permissions_checked"`
	Workspace          string   `json:"workspace"`
	InheritedWorkspace bool     `json:"inherited_workspace"`
	ToolCalls          []string `json:"tool_calls"`
	Output             string   `json:"output"`
	ExitCode           int      `json:"exit_code"`
}

func resolveVerifiedProfileAgent(agent string, cat *fleet.Catalog) (agentlaunch.Launch, error) {
	agent = strings.TrimSpace(agent)
	if agent == "" || strings.EqualFold(agent, "self") {
		return agentlaunch.Launch{}, errors.New("profile launch requires an explicit verified --agent binding; use --agent opencode-glm-5.3")
	}
	if cat == nil {
		cat = profileFleetCatalog()
	}
	launch, err := agentlaunch.ResolveWithCatalog(agent, agentlaunch.Options{DryRun: true}, func() *fleet.Catalog { return cat })
	if err != nil {
		return agentlaunch.Launch{}, fmt.Errorf("resolve agent %q: %w; list bindings with bashy agent list", agent, err)
	}
	if launch.ToolName != "opencode" {
		return agentlaunch.Launch{}, fmt.Errorf("client %q (%s) is unsupported for named command profiles because native tool controls are unverified; use --agent opencode-glm-5.3", launch.ToolName, agent)
	}
	tool, ok := cat.Tool("opencode")
	if !ok || !tool.IsManaged() || tool.CLI.Managed.Version != verifiedOpenCodeVersion {
		return agentlaunch.Launch{}, fmt.Errorf("opencode must be the pinned managed release %s; check bashy tool show opencode", verifiedOpenCodeVersion)
	}
	if _, overridden := tool.ManagedOverride(os.Getenv); overridden {
		return agentlaunch.Launch{}, fmt.Errorf("refusing unverified binary override %s for named command profile launch; unset %s to use managed opencode %s",
			fleet.ToolBinaryOverrideEnv("opencode"), fleet.ToolBinaryOverrideEnv("opencode"), verifiedOpenCodeVersion)
	}
	if strings.TrimSpace(launch.ModelName) == "" {
		return agentlaunch.Launch{}, errors.New("profile launch requires an explicit flat-rate GLM model binding on opencode; use --agent opencode-glm-5.3")
	}
	model, ok := cat.Model(launch.ModelName)
	if !ok {
		return agentlaunch.Launch{}, fmt.Errorf("unknown model %q for profile launch; use --agent opencode-glm-5.3", launch.ModelName)
	}
	if model.Billing != "flat" || !strings.HasPrefix(launch.Model, "zai-coding-plan/") {
		return agentlaunch.Launch{}, fmt.Errorf("model %q (billing=%q, target=%q) is not permitted for named command profiles (no metered fallback); use --agent opencode-glm-5.3 or --agent opencode-glm-5.3-flash",
			launch.ModelName, model.Billing, launch.Model)
	}
	return launch, nil
}

func profileExecutable(bin string, mode os.FileMode, platform string) bool {
	if !mode.IsRegular() {
		return false
	}
	// Windows does not report Unix execute bits. Accept only the managed
	// native executable, never a script or a PATHEXT-resolved command.
	if platform == "windows" {
		return strings.EqualFold(filepath.Ext(bin), ".exe")
	}
	return mode&0o111 != 0
}

func verifyOpenCodeExecutableVersion(ctx context.Context, bin string, env []string) (string, error) {
	info, err := os.Stat(bin)
	if err != nil || !profileExecutable(bin, info.Mode(), runtime.GOOS) {
		return "", fmt.Errorf("opencode executable %q is missing or not a regular executable", bin)
	}
	vctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(vctx, bin, "--version")
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("probe opencode --version: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}
	lines := strings.Fields(stdout.String())
	if len(lines) == 0 {
		return "", errors.New("opencode --version returned empty output")
	}
	got := strings.TrimPrefix(lines[len(lines)-1], "v")
	if got != verifiedOpenCodeVersion {
		return got, fmt.Errorf("opencode binary reported version %q, want verified %q", got, verifiedOpenCodeVersion)
	}
	return got, nil
}

func validateProfileWorkspaceDir(dir string) (string, error) {
	if strings.TrimSpace(dir) == "" || !filepath.IsAbs(dir) {
		return "", errors.New("profile launch requires an absolute --root DIR; supply an isolated workspace path")
	}
	info, err := os.Stat(dir)
	if err != nil {
		return "", fmt.Errorf("workspace %q unavailable: %w; create an isolated workspace directory first", dir, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("workspace %q is not a directory; supply an isolated workspace directory with --root", dir)
	}
	resolvedDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", fmt.Errorf("resolve workspace %q: %w", dir, err)
	}
	pdir, err := profilesDir()
	if err != nil {
		return "", err
	}
	bashyHome := filepath.Dir(pdir)
	resolvedHome := resolvePath(bashyHome)
	if pathUnder(resolvedHome, resolvedDir) || pathUnder(resolvedDir, resolvedHome) {
		return "", fmt.Errorf("workspace %q overlaps configuration directory %q; choose a dedicated workspace separate from BASHY_HOME", resolvedDir, resolvedHome)
	}
	return resolvedDir, nil
}

func validateLoopbackBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return "", fmt.Errorf("invalid %s=%q; use http://127.0.0.1:PORT/v1 or unset %s", profileBaseURLEnv, raw, profileBaseURLEnv)
	}
	host := u.Hostname()
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return "", fmt.Errorf("%s=%q must target loopback (127.0.0.1 or localhost); unset %s for live GLM calls", profileBaseURLEnv, raw, profileBaseURLEnv)
	}
	return raw, nil
}

// grantDescriptor holds supervisor-only delegation authority. It is written
// only to --grant-file (0600) and is NEVER passed to participant processes or
// MCP relays.
type grantDescriptor struct {
	DelegateSocket string `json:"delegate_socket"`
	DelegateSecret string `json:"delegate_secret"`
}

type delegateWireReq struct {
	Op      string `json:"op"`
	Secret  string `json:"secret"`
	Profile string `json:"profile"`
	Agent   string `json:"agent"`
}

type delegateWireResp struct {
	OK            bool     `json:"ok"`
	Error         string   `json:"error,omitempty"`
	MCPSocket     string   `json:"mcp_socket,omitempty"`
	Workspace     string   `json:"workspace,omitempty"`
	ParentProfile string   `json:"parent_profile,omitempty"`
	Tools         []string `json:"tools,omitempty"`
}

// profileGrantHost separates supervisor delegation authority (delegateLn on
// d.sock, authenticated by delegateSecret) from per-grant MCP relay sockets
// (m0.sock, m1.sock, ..., which speak ONLY MCP JSON-RPC for one specific
// *profileGrant and have no delegation capability).
type profileGrantHost struct {
	parentGrant    *profileGrant
	workspaceDir   string
	sockDir        string
	grantFile      string
	delegateSecret string
	delegateLn     net.Listener
	ctx            context.Context
	cancel         context.CancelFunc

	seq       atomic.Uint64
	mu        sync.Mutex
	closed    bool
	mcpLns    []net.Listener
	grantsByS map[string]*profileGrant
	wg        sync.WaitGroup
}

func randomHexToken(bytesLen int) (string, error) {
	buf := make([]byte, bytesLen)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func writeAtomicJSON0600(path string, v any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".grant-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() {
		if tmpPath != "" {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	tmpPath = ""
	return nil
}

func startProfileGrantHost(parentGrant *profileGrant, workspaceDir, grantFile string) (*profileGrantHost, string, error) {
	if parentGrant == nil {
		return nil, "", errors.New("missing parent grant")
	}
	if err := parentGrant.checkCurrent(); err != nil {
		return nil, "", err
	}
	sockDir, err := os.MkdirTemp("", "bp-")
	if err != nil {
		return nil, "", err
	}
	if err := os.Chmod(sockDir, 0o700); err != nil {
		_ = os.RemoveAll(sockDir)
		return nil, "", err
	}
	ctx, cancel := context.WithCancel(context.Background())
	h := &profileGrantHost{
		parentGrant:  parentGrant,
		workspaceDir: workspaceDir,
		sockDir:      sockDir,
		grantFile:    grantFile,
		ctx:          ctx,
		cancel:       cancel,
		grantsByS:    make(map[string]*profileGrant),
	}

	parentMCPSock, err := h.openGrantMCPListener(parentGrant)
	if err != nil {
		h.Close()
		return nil, "", err
	}

	if grantFile != "" {
		if !filepath.IsAbs(grantFile) {
			h.Close()
			return nil, "", errors.New("--grant-file must be an absolute path")
		}
		dSock := filepath.Join(sockDir, "d.sock")
		dLn, err := net.Listen("unix", dSock)
		if err != nil {
			h.Close()
			return nil, "", err
		}
		if err := os.Chmod(dSock, 0o600); err != nil {
			_ = dLn.Close()
			h.Close()
			return nil, "", err
		}
		secret, err := randomHexToken(32)
		if err != nil {
			_ = dLn.Close()
			h.Close()
			return nil, "", err
		}
		h.delegateLn = dLn
		h.delegateSecret = secret
		if err := writeAtomicJSON0600(grantFile, grantDescriptor{
			DelegateSocket: dSock,
			DelegateSecret: secret,
		}); err != nil {
			h.Close()
			return nil, "", err
		}
		h.wg.Add(1)
		go h.serveDelegate()
	}

	return h, parentMCPSock, nil
}

// openGrantMCPListener opens a dedicated 0600 Unix socket that serves ONLY MCP
// JSON-RPC for this single *profileGrant. It has no delegation handler.
func (h *profileGrantHost) openGrantMCPListener(grant *profileGrant) (string, error) {
	if grant == nil {
		return "", errors.New("nil grant")
	}
	if err := grant.checkCurrent(); err != nil {
		return "", err
	}
	sockPath := filepath.Join(h.sockDir, fmt.Sprintf("m%d.sock", h.seq.Add(1)))
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		return "", err
	}
	if err := os.Chmod(sockPath, 0o600); err != nil {
		_ = ln.Close()
		return "", err
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		_ = ln.Close()
		return "", errors.New("grant host closed")
	}
	h.mcpLns = append(h.mcpLns, ln)
	h.grantsByS[sockPath] = grant
	h.mu.Unlock()

	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			h.wg.Add(1)
			go func(c net.Conn) {
				defer h.wg.Done()
				defer c.Close()
				if grant.checkCurrent() != nil {
					return
				}
				_ = namedServer(grant).Run(h.ctx, &sdk.IOTransport{
					Reader: c,
					Writer: c,
				})
			}(conn)
		}
	}()
	return sockPath, nil
}

func (h *profileGrantHost) Close() {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.closed = true
	mcpLns := slices.Clone(h.mcpLns)
	h.mcpLns = nil
	clear(h.grantsByS)
	dLn := h.delegateLn
	h.delegateLn = nil
	h.mu.Unlock()

	if h.grantFile != "" {
		_ = os.Remove(h.grantFile)
	}
	h.cancel()
	if dLn != nil {
		_ = dLn.Close()
	}
	for _, ln := range mcpLns {
		_ = ln.Close()
	}
	h.wg.Wait()
	_ = os.RemoveAll(h.sockDir)
}

func (h *profileGrantHost) serveDelegate() {
	defer h.wg.Done()
	for {
		conn, err := h.delegateLn.Accept()
		if err != nil {
			return
		}
		h.wg.Add(1)
		go func(c net.Conn) {
			defer h.wg.Done()
			h.handleDelegateConn(c)
		}(conn)
	}
}

func (h *profileGrantHost) handleDelegateConn(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	br := bufio.NewReader(conn)
	line, err := br.ReadBytes('\n')
	if err != nil {
		return
	}
	var req delegateWireReq
	if json.Unmarshal(line, &req) != nil || req.Op != "delegate" {
		_ = json.NewEncoder(conn).Encode(delegateWireResp{OK: false, Error: "invalid delegation request"})
		return
	}
	if subtle.ConstantTimeCompare([]byte(req.Secret), []byte(h.delegateSecret)) != 1 {
		_ = json.NewEncoder(conn).Encode(delegateWireResp{OK: false, Error: "unauthorized delegation request"})
		return
	}

	h.mu.Lock()
	closed := h.closed
	h.mu.Unlock()
	if closed {
		_ = json.NewEncoder(conn).Encode(delegateWireResp{OK: false, Error: "parent grant session is closed"})
		return
	}

	// Verify child agent executable/version and isolated effective tools/permissions
	// BEFORE minting the narrowed child grant on parentGrant.root (*os.Root).
	childGrant, _, bindErr := bindVerifiedOpenCodeGrant(h.ctx, req.Profile, h.parentGrant.root, h.parentGrant, req.Agent, h.workspaceDir)
	if bindErr != nil {
		_ = json.NewEncoder(conn).Encode(delegateWireResp{OK: false, Error: bindErr.Error()})
		return
	}
	mcpSock, sockErr := h.openGrantMCPListener(childGrant)
	if sockErr != nil {
		_ = json.NewEncoder(conn).Encode(delegateWireResp{OK: false, Error: sockErr.Error()})
		return
	}
	_ = json.NewEncoder(conn).Encode(delegateWireResp{
		OK:            true,
		MCPSocket:     mcpSock,
		Workspace:     h.workspaceDir,
		ParentProfile: h.parentGrant.name,
		Tools:         slices.Clone(childGrant.tools),
	})
}

func readGrantDescriptor(path string) (grantDescriptor, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return grantDescriptor{}, fmt.Errorf("parent grant unavailable at %q: %w", path, err)
	}
	if !info.Mode().IsRegular() || info.Size() > 16<<10 {
		return grantDescriptor{}, fmt.Errorf("invalid parent grant descriptor %q", path)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return grantDescriptor{}, fmt.Errorf("parent grant descriptor %q must be owner-only (0600)", path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return grantDescriptor{}, err
	}
	var desc grantDescriptor
	if json.Unmarshal(raw, &desc) != nil || !filepath.IsAbs(desc.DelegateSocket) || desc.DelegateSecret == "" {
		return grantDescriptor{}, fmt.Errorf("malformed parent grant descriptor %q", path)
	}
	return desc, nil
}

func requestDelegatedChildGrant(parentFile, childProfile, agent string) (delegateWireResp, error) {
	desc, err := readGrantDescriptor(parentFile)
	if err != nil {
		return delegateWireResp{}, err
	}
	conn, err := net.DialTimeout("unix", desc.DelegateSocket, 5*time.Second)
	if err != nil {
		return delegateWireResp{}, fmt.Errorf("parent grant session unreachable: %w; start a live parent session first", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	if err := json.NewEncoder(conn).Encode(delegateWireReq{
		Op:      "delegate",
		Secret:  desc.DelegateSecret,
		Profile: childProfile,
		Agent:   agent,
	}); err != nil {
		return delegateWireResp{}, err
	}
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		return delegateWireResp{}, fmt.Errorf("read parent grant response: %w", err)
	}
	var resp delegateWireResp
	if json.Unmarshal(line, &resp) != nil {
		return delegateWireResp{}, errors.New("parent endpoint did not return a valid delegation response")
	}
	if !resp.OK {
		return delegateWireResp{}, fmt.Errorf("delegation denied by parent grant: %s", resp.Error)
	}
	return resp, nil
}

func runProfileGrantRelay(stdin io.Reader, stdout io.Writer) error {
	sockPath := strings.TrimSpace(os.Getenv(profileMCPRelaySockEnv))
	_ = os.Unsetenv(profileMCPRelaySockEnv)
	return runProfileGrantRelaySocket(sockPath, stdin, stdout)
}

func runProfileGrantRelaySocket(sockPath string, stdin io.Reader, stdout io.Writer) error {
	if sockPath == "" || !filepath.IsAbs(sockPath) {
		return errors.New("missing or non-absolute MCP relay socket")
	}
	info, err := os.Lstat(sockPath)
	if err != nil || info.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("MCP relay socket unavailable: %v", err)
	}
	conn, err := net.DialTimeout("unix", sockPath, 5*time.Second)
	if err != nil {
		return fmt.Errorf("connect to profile MCP relay socket: %w", err)
	}
	defer conn.Close()

	errCh := make(chan error, 2)
	go func() {
		_, copyErr := io.Copy(conn, stdin)
		if uc, ok := conn.(*net.UnixConn); ok {
			_ = uc.CloseWrite()
		}
		errCh <- copyErr
	}()
	go func() {
		_, copyErr := io.Copy(stdout, conn)
		errCh <- copyErr
	}()
	firstErr := <-errCh
	_ = conn.Close()
	return firstErr
}

func seedIsolatedZaiOpenCodeAuth(dstDataHome string) error {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	candidates := []string{
		filepath.Join(home, ".local", "share", "bashy-managed", "opencode", "auth.json"),
		filepath.Join(home, ".local", "share", "opencode", "auth.json"),
	}
	for _, srcPath := range candidates {
		raw, readErr := os.ReadFile(srcPath)
		if readErr != nil {
			continue
		}
		var all map[string]json.RawMessage
		if json.Unmarshal(raw, &all) != nil {
			continue
		}
		entry, ok := all["zai-coding-plan"]
		if !ok || len(entry) == 0 {
			continue
		}
		filtered, marshalErr := json.Marshal(map[string]json.RawMessage{"zai-coding-plan": entry})
		if marshalErr != nil {
			return marshalErr
		}
		dir := filepath.Join(dstDataHome, "opencode")
		if mkErr := os.MkdirAll(dir, 0o700); mkErr != nil {
			return mkErr
		}
		return os.WriteFile(filepath.Join(dir, "auth.json"), append(filtered, '\n'), 0o600)
	}
	return nil
}

func scrubbedProviderVar(k string) bool {
	ku := strings.ToUpper(k)
	for _, prefix := range []string{
		"ZAI_", "ZHIPU_", "ANTHROPIC_", "OPENAI_", "GEMINI_", "GOOGLE_",
		"MUSE_", "META_", "MOONSHOT_", "KIMI_", "DEEPSEEK_", "BEDROCK_",
		"AWS_", "AZURE_", "CLOUD_ML_", "ZCODE_", "OPENCODE_", "BASHY_PROFILE_",
		"BASHY_MCP_RELAY_",
	} {
		if strings.HasPrefix(ku, prefix) {
			return true
		}
	}
	if strings.HasSuffix(ku, "_API_KEY") || strings.HasSuffix(ku, "_AUTH_TOKEN") ||
		strings.HasSuffix(ku, "_SECRET") || strings.HasSuffix(ku, "_TOKEN") {
		return true
	}
	switch ku {
	case "HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME":
		return true
	}
	return false
}

// buildIsolatedOpenCodeEnv builds the scrubbed participant environment.
// It NEVER carries the parent descriptor, delegate secret, bearer token, or
// ungranted ambient ZAI_API_KEY / ZHIPU_API_KEY secrets. When baseURL != ""
// (local loopback recorder), live credentials and auth.json are omitted completely.
func buildIsolatedOpenCodeEnv(launch agentlaunch.Launch, runDir, baseURL string) ([]string, string, error) {
	parent := os.Environ()
	var zhipuKey string
	if baseURL == "" {
		// Authorize strictly through secrets.ProjectAgentEnvFor (never raw os.Getenv).
		scrubbedParent := secrets.ScrubAgentEnv(parent)
		projected := secrets.ProjectAgentEnvFor(launch.Nick, scrubbedParent, parent, launch.PreserveEnv, launch.CredentialEnvAliases)
		for _, kv := range projected {
			if v, ok := strings.CutPrefix(kv, "ZHIPU_API_KEY="); ok && v != "" {
				zhipuKey = v
			}
		}
	}

	base := chat.ScrubDelegateEnv(secrets.ScrubAgentEnv(parent))
	clean := make([]string, 0, len(base)+16)
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if scrubbedProviderVar(k) {
			continue
		}
		clean = append(clean, kv)
	}

	homeDir := filepath.Join(runDir, "home")
	cfgDir := filepath.Join(runDir, "cfg")
	xdgCfg := filepath.Join(runDir, "xdg-config")
	xdgState := filepath.Join(runDir, "xdg-state")
	xdgData := filepath.Join(runDir, "xdg-data", "bashy-managed")
	for _, d := range []string{homeDir, cfgDir, xdgCfg, xdgState, xdgData} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, "", err
		}
	}
	if baseURL == "" {
		if err := seedIsolatedZaiOpenCodeAuth(xdgData); err != nil {
			return nil, "", err
		}
	}

	cfgPath := filepath.Join(runDir, "opencode.json")
	clean = append(clean,
		"HOME="+homeDir,
		"OPENCODE_CONFIG="+cfgPath,
		"OPENCODE_CONFIG_DIR="+cfgDir,
		"XDG_CONFIG_HOME="+xdgCfg,
		"XDG_STATE_HOME="+xdgState,
		"XDG_DATA_HOME="+xdgData,
		"OPENCODE_DISABLE_AUTOUPDATE=1",
		"OPENCODE_DISABLE_SHARE=1",
		"OPENCODE_DISABLE_MODELS_FETCH=1",
		"OPENCODE_DISABLE_LSP_DOWNLOAD=1",
		"DO_NOT_TRACK=1",
		profileRestrictedParticipantEnv+"=1",
	)
	if zhipuKey != "" {
		clean = append(clean, "ZHIPU_API_KEY="+zhipuKey)
	}
	return clean, zhipuKey, nil
}

func writeIsolatedOpenCodeConfig(cfgPath, selfExe, mcpSockPath string, allowedTools []string, baseURL, apiKey string) ([]string, error) {
	toolsMap := map[string]bool{"*": false}
	permMap := map[string]string{
		"*":                  "deny",
		"external_directory": "deny",
		"doom_loop":          "deny",
	}
	for _, native := range openCodeNativeToolNames {
		toolsMap[native] = false
		permMap[native] = "deny"
	}
	mcpTools := make([]string, 0, len(allowedTools))
	for _, name := range allowedTools {
		mcpName := "profile_" + name
		toolsMap[mcpName] = true
		permMap[mcpName] = "allow"
		mcpTools = append(mcpTools, mcpName)
	}

	doc := map[string]any{
		"$schema":    "https://opencode.ai/config.json",
		"autoupdate": false,
		"share":      "disabled",
		"snapshot":   false,
		"lsp":        false,
		"formatter":  false,
		"tools":      toolsMap,
		"permission": permMap,
	}
	if mcpSockPath != "" {
		// Relay argv contains NO paths, secrets, or tokens; the dedicated
		// per-grant MCP-only socket path travels in the relay's child env,
		// while ZHIPU_API_KEY is explicitly cleared from the MCP subprocess.
		doc["mcp"] = map[string]any{
			"profile": map[string]any{
				"type":    "local",
				"command": []string{selfExe, "mcp", "serve", "--grant-relay"},
				"environment": map[string]string{
					profileMCPRelaySockEnv: mcpSockPath,
					"ZHIPU_API_KEY":        "",
				},
				"enabled": true,
			},
		}
	}

	if baseURL != "" {
		key := apiKey
		if key == "" {
			key = "local-recorder-key"
		}
		doc["provider"] = map[string]any{
			"zai-coding-plan": map[string]any{
				"options": map[string]any{
					"baseURL": baseURL,
					"apiKey":  key,
				},
			},
		}
	}

	return mcpTools, writeAtomicJSON0600(cfgPath, doc)
}

type openCodePermRule struct {
	Permission string `json:"permission"`
	Pattern    string `json:"pattern"`
	Action     string `json:"action"`
}

func effectiveWildcardPermAction(rules []openCodePermRule, perm string) string {
	action := ""
	for _, r := range rules {
		if r.Pattern != "*" {
			continue
		}
		if r.Permission == "*" || r.Permission == perm {
			action = r.Action
		}
	}
	return action
}

// verifyOpenCodeResolvedAgent runs `opencode --pure debug agent build` and
// verifies BOTH the effective tool map (zero native/unlisted tools enabled)
// AND the effective last-match-wins permission rules (wildcard, doom_loop,
// external_directory[*], and all native tools must resolve to "deny", and only
// exact granted profile_<tool> names may resolve to "allow").
func verifyOpenCodeResolvedAgent(ctx context.Context, bin, cwd string, env []string, allowedMCPTools []string) ([]string, error) {
	pctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(pctx, bin, "--pure", "debug", "agent", "build")
	cmd.Dir = cwd
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("verify opencode agent tool inventory: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}
	return validateOpenCodeAgentDebugJSON(stdout.Bytes(), allowedMCPTools)
}

func validateOpenCodeAgentDebugJSON(raw []byte, allowedMCPTools []string) ([]string, error) {
	var resolved struct {
		Tools      map[string]bool    `json:"tools"`
		Permission []openCodePermRule `json:"permission"`
	}
	if err := json.Unmarshal(raw, &resolved); err != nil || resolved.Tools == nil {
		return nil, fmt.Errorf("parse opencode agent tool inventory: %w", err)
	}
	var enabledNative []string
	for name, enabled := range resolved.Tools {
		if !enabled {
			continue
		}
		if slices.Contains(allowedMCPTools, name) {
			continue
		}
		enabledNative = append(enabledNative, name)
	}
	slices.Sort(enabledNative)
	if len(enabledNative) > 0 {
		return enabledNative, fmt.Errorf("opencode left native or unlisted tools enabled (%v); refusing launch", enabledNative)
	}
	if len(resolved.Permission) == 0 {
		return nil, errors.New("opencode agent debug output contained no permission rules; refusing launch")
	}

	mustDeny := append([]string{"*", "external_directory", "doom_loop"}, openCodeNativeToolNames...)
	for _, perm := range mustDeny {
		if got := effectiveWildcardPermAction(resolved.Permission, perm); got != "deny" {
			return nil, fmt.Errorf("opencode effective permission for %q is %q, want \"deny\"; refusing launch", perm, got)
		}
	}
	for _, allowed := range allowedMCPTools {
		if got := effectiveWildcardPermAction(resolved.Permission, allowed); got != "allow" {
			return nil, fmt.Errorf("opencode effective permission for allowed tool %q is %q, want \"allow\"; refusing launch", allowed, got)
		}
	}
	for _, r := range resolved.Permission {
		if r.Pattern == "*" && r.Action != "deny" && !slices.Contains(allowedMCPTools, r.Permission) {
			// Check whether a later rule overrides this rule back to deny.
			if final := effectiveWildcardPermAction(resolved.Permission, r.Permission); final != "deny" {
				return nil, fmt.Errorf("opencode left unlisted permission %q at %q; refusing launch", r.Permission, final)
			}
		}
	}
	return []string{}, nil
}

// bindVerifiedOpenCodeGrant verifies the agent binding, managed OpenCode 1.18.35
// executable version, and isolated effective tools + permissions BEFORE minting
// a *profileGrant via the restricted MCP route.
func bindVerifiedOpenCodeGrant(ctx context.Context, profileName string, root *os.Root, parent *profileGrant, agent, workspaceDir string) (*profileGrant, agentlaunch.Launch, error) {
	launch, err := resolveVerifiedProfileAgent(agent, nil)
	if err != nil {
		return nil, agentlaunch.Launch{}, err
	}
	baseURL, err := validateLoopbackBaseURL(os.Getenv(profileBaseURLEnv))
	if err != nil {
		return nil, agentlaunch.Launch{}, err
	}
	// Pre-validate profile & ancestry narrowing rules before invoking binary checks.
	candidateTools, err := loadNamedProfile(profileName)
	if err != nil {
		return nil, agentlaunch.Launch{}, err
	}
	if parent != nil {
		if err := parent.checkCurrent(); err != nil {
			return nil, agentlaunch.Launch{}, err
		}
		if parent.root != root {
			return nil, agentlaunch.Launch{}, errors.New("child must inherit workspace")
		}
		candidateTools, err = narrowProfile(parent.tools, candidateTools)
		if err != nil {
			return nil, agentlaunch.Launch{}, err
		}
	}

	bin, err := ensureProfileOpenCode(ctx, launch)
	if err != nil {
		return nil, agentlaunch.Launch{}, err
	}
	probeDir, err := os.MkdirTemp("", "bashy-oc-verify-")
	if err != nil {
		return nil, agentlaunch.Launch{}, err
	}
	defer removeWritableAll(probeDir)
	if err := os.Chmod(probeDir, 0o700); err != nil {
		return nil, agentlaunch.Launch{}, err
	}
	env, zhipuKey, err := buildIsolatedOpenCodeEnv(launch, probeDir, baseURL)
	if err != nil {
		return nil, agentlaunch.Launch{}, err
	}
	if _, err := verifyOpenCodeExecutableVersion(ctx, bin, env); err != nil {
		return nil, agentlaunch.Launch{}, err
	}
	selfExe, err := profileSelfExecutable()
	if err != nil || strings.TrimSpace(selfExe) == "" {
		return nil, agentlaunch.Launch{}, fmt.Errorf("locate bashy executable: %w", err)
	}
	mcpTools, err := writeIsolatedOpenCodeConfig(filepath.Join(probeDir, "opencode.json"), selfExe, "", candidateTools, baseURL, zhipuKey)
	if err != nil {
		return nil, agentlaunch.Launch{}, err
	}
	if _, err := verifyOpenCodeResolvedAgent(ctx, bin, workspaceDir, env, mcpTools); err != nil {
		return nil, agentlaunch.Launch{}, err
	}

	grant, err := bindProfile(profileName, root, parent, "mcp")
	if err != nil {
		return nil, agentlaunch.Launch{}, err
	}
	return grant, launch, nil
}

func removeWritableAll(dir string) {
	_ = filepath.WalkDir(dir, func(p string, _ os.DirEntry, err error) error {
		if err == nil {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
	_ = os.RemoveAll(dir)
}

func runOpenCodeProfileTurn(ctx context.Context, mode string, launch agentlaunch.Launch, profile, parentProfile string, allowedTools []string, workspaceDir string, inherited bool, mcpSockPath, prompt string) (profileAgentResult, error) {
	res := profileAgentResult{
		SchemaVersion:      profileAgentSchemaVersion,
		Mode:               mode,
		Client:             "opencode",
		ClientVersion:      verifiedOpenCodeVersion,
		Agent:              launch.Nick,
		Model:              launch.Model,
		Profile:            profile,
		ParentProfile:      parentProfile,
		Tools:              slices.Clone(allowedTools),
		MCPTools:           []string{},
		NativeToolsEnabled: []string{},
		Workspace:          workspaceDir,
		InheritedWorkspace: inherited,
		ToolCalls:          []string{},
	}
	if res.Tools == nil {
		res.Tools = []string{}
	}

	baseURL, err := validateLoopbackBaseURL(os.Getenv(profileBaseURLEnv))
	if err != nil {
		res.ExitCode = 2
		return res, err
	}
	bin, err := ensureProfileOpenCode(ctx, launch)
	if err != nil {
		res.ExitCode = 127
		return res, err
	}
	selfExe, err := profileSelfExecutable()
	if err != nil || strings.TrimSpace(selfExe) == "" {
		res.ExitCode = 2
		return res, fmt.Errorf("locate bashy executable for MCP relay: %w", err)
	}

	runDir, err := os.MkdirTemp("", "bashy-oc-profile-")
	if err != nil {
		res.ExitCode = 1
		return res, err
	}
	defer removeWritableAll(runDir)
	if err := os.Chmod(runDir, 0o700); err != nil {
		res.ExitCode = 1
		return res, err
	}

	env, zhipuKey, err := buildIsolatedOpenCodeEnv(launch, runDir, baseURL)
	if err != nil {
		res.ExitCode = 1
		return res, err
	}
	if _, err := verifyOpenCodeExecutableVersion(ctx, bin, env); err != nil {
		res.ExitCode = 2
		return res, err
	}
	cfgPath := filepath.Join(runDir, "opencode.json")
	mcpTools, err := writeIsolatedOpenCodeConfig(cfgPath, selfExe, mcpSockPath, allowedTools, baseURL, zhipuKey)
	if err != nil {
		res.ExitCode = 1
		return res, err
	}
	res.MCPTools = mcpTools

	enabledNative, err := verifyOpenCodeResolvedAgent(ctx, bin, workspaceDir, env, mcpTools)
	res.NativeToolsEnabled = enabledNative
	if err != nil {
		res.ExitCode = 2
		return res, err
	}
	res.PermissionsChecked = true

	safePrompt := prompt
	if strings.HasPrefix(safePrompt, "-") {
		safePrompt = " " + safePrompt
	}
	cmd := exec.CommandContext(ctx, bin, "--pure", "run", "--format", "json", "--title", "profile-"+profile, "--model", launch.Model, safePrompt)
	cmd.Dir = workspaceDir
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()

	textOut, toolCalls, eventFailure := parseOpenCodeJSONRun(stdout.Bytes(), launch)
	res.ToolCalls = toolCalls
	res.Output = textOut
	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) && exitErr.ExitCode() > 0 {
			res.ExitCode = exitErr.ExitCode()
		} else {
			res.ExitCode = 1
		}
		if res.Output == "" {
			res.Output = strings.TrimSpace(stderr.String())
		}
		return res, fmt.Errorf("opencode profile run failed: %w (%s)", runErr, strings.TrimSpace(stderr.String()))
	}
	if eventFailure != "" {
		res.ExitCode = 1
		return res, fmt.Errorf("opencode reported failure event: %s", eventFailure)
	}
	res.ExitCode = 0
	return res, nil
}

func parseOpenCodeJSONRun(raw []byte, launch agentlaunch.Launch) (text string, toolCalls []string, failure string) {
	toolCalls = []string{}
	if line, failed := agentlaunch.ToolFailure(launch, raw); failed {
		failure = line
	}
	var textParts []string
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 4096), 4<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || !strings.HasPrefix(line, "{") {
			continue
		}
		var ev struct {
			Type string `json:"type"`
			Part struct {
				Type string `json:"type"`
				Text string `json:"text"`
				Tool string `json:"tool"`
			} `json:"part"`
			Error any `json:"error"`
		}
		if json.Unmarshal([]byte(line), &ev) != nil {
			continue
		}
		switch ev.Type {
		case "text":
			if ev.Part.Text != "" {
				textParts = append(textParts, ev.Part.Text)
			}
		case "tool_use":
			if ev.Part.Tool != "" {
				toolCalls = append(toolCalls, ev.Part.Tool)
			}
		case "error":
			if failure == "" {
				failure = line
			}
		}
	}
	return strings.TrimSpace(strings.Join(textParts, "")), toolCalls, failure
}

type profileCLIOpts struct {
	profile     string
	root        string
	agent       string
	prompt      string
	grantFile   string
	parentGrant string
	holdGrant   bool
	asJSON      bool
	timeout     time.Duration
}

func parseProfileAgentCLI(mode string, args []string) (profileCLIOpts, error) {
	if strings.TrimSpace(os.Getenv(profileRestrictedParticipantEnv)) != "" {
		return profileCLIOpts{}, fmt.Errorf("nested bashy %s launch from inside a restricted profile participant is denied", mode)
	}
	var opts profileCLIOpts
	opts.timeout = 5 * time.Minute
	var promptWords []string
	seen := map[string]bool{}

	takeVal := func(flag string, inline string, hasInline bool, idx *int) (string, error) {
		if seen[flag] {
			return "", fmt.Errorf("duplicate %s flag", flag)
		}
		seen[flag] = true
		if hasInline {
			if strings.TrimSpace(inline) == "" {
				return "", fmt.Errorf("%s requires a value", flag)
			}
			return inline, nil
		}
		if *idx+1 >= len(args) || strings.TrimSpace(args[*idx+1]) == "" {
			return "", fmt.Errorf("%s requires a value", flag)
		}
		*idx++
		return args[*idx], nil
	}

	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			promptWords = append(promptWords, args[i+1:]...)
			break
		}
		name, val, hasEq := strings.Cut(a, "=")
		switch name {
		case "--profile":
			v, err := takeVal("--profile", val, hasEq, &i)
			if err != nil {
				return opts, err
			}
			opts.profile = v
		case "--root":
			v, err := takeVal("--root", val, hasEq, &i)
			if err != nil {
				return opts, err
			}
			opts.root = v
		case "--cwd":
			return opts, errors.New("--cwd is not permitted with named command profiles; use --root DIR on a top-level launch or inherit the parent workspace on delegate")
		case "--agent":
			v, err := takeVal("--agent", val, hasEq, &i)
			if err != nil {
				return opts, err
			}
			opts.agent = v
		case "-m", "--instruction":
			v, err := takeVal("--instruction", val, hasEq, &i)
			if err != nil {
				return opts, err
			}
			opts.prompt = v
		case "--grant-file":
			if mode != "chat" {
				return opts, errors.New("--grant-file is only valid on a parent bashy chat launch")
			}
			v, err := takeVal("--grant-file", val, hasEq, &i)
			if err != nil {
				return opts, err
			}
			opts.grantFile = v
		case "--parent-grant", "--parent-socket":
			if mode != "delegate" {
				return opts, errors.New("--parent-grant is only valid on bashy delegate")
			}
			v, err := takeVal("--parent-grant", val, hasEq, &i)
			if err != nil {
				return opts, err
			}
			opts.parentGrant = v
		case "--hold-grant":
			if mode != "chat" {
				return opts, errors.New("--hold-grant is only valid on a parent bashy chat launch")
			}
			if hasEq && val != "true" {
				return opts, errors.New("--hold-grant takes no value")
			}
			opts.holdGrant = true
		case "--json":
			if hasEq && val != "true" {
				return opts, errors.New("--json takes no value")
			}
			opts.asJSON = true
		case "--timeout":
			v, err := takeVal("--timeout", val, hasEq, &i)
			if err != nil {
				return opts, err
			}
			d, err := time.ParseDuration(v)
			if err != nil || d <= 0 {
				return opts, fmt.Errorf("invalid --timeout %q", v)
			}
			opts.timeout = d
		default:
			if strings.HasPrefix(a, "-") {
				return opts, fmt.Errorf("unsupported flag %q for restricted profile %s; supported flags: --profile, --root, --agent, -m/--instruction, --json, --timeout", a, mode)
			}
			if mode == "delegate" && opts.agent == "" && len(promptWords) == 0 {
				opts.agent = a
				continue
			}
			promptWords = append(promptWords, a)
		}
	}

	if len(promptWords) > 0 {
		joined := strings.TrimSpace(strings.Join(promptWords, " "))
		if opts.prompt != "" && joined != "" {
			opts.prompt = strings.TrimSpace(opts.prompt + " " + joined)
		} else if opts.prompt == "" {
			opts.prompt = joined
		}
	}
	if strings.TrimSpace(opts.profile) == "" {
		return opts, fmt.Errorf("restricted %s requires --profile NAME; list profiles with bashy mcp profile list", mode)
	}
	if strings.TrimSpace(opts.prompt) == "" {
		return opts, fmt.Errorf("restricted %s requires a prompt (-m PROMPT or positional task)", mode)
	}
	if opts.holdGrant && opts.grantFile == "" {
		return opts, errors.New("--hold-grant requires --grant-file /abs/path/to/grant.json")
	}
	return opts, nil
}

func emitProfileAgentResult(out io.Writer, asJSON bool, res profileAgentResult) {
	if asJSON {
		data, _ := json.Marshal(res)
		fmt.Fprintln(out, string(data))
		return
	}
	if res.Output != "" {
		fmt.Fprintln(out, res.Output)
	}
}

func runProfileChat(invokedAs string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	opts, err := parseProfileAgentCLI("chat", args)
	if err != nil {
		fmt.Fprintf(stderr, "bashy %s: %v\n", invokedAs, err)
		return 2
	}
	if _, err := resolveVerifiedProfileAgent(opts.agent, nil); err != nil {
		fmt.Fprintf(stderr, "bashy %s: %v\n", invokedAs, err)
		return 2
	}
	workspaceDir, err := validateProfileWorkspaceDir(opts.root)
	if err != nil {
		fmt.Fprintf(stderr, "bashy %s: %v\n", invokedAs, err)
		return 2
	}
	root, err := os.OpenRoot(workspaceDir)
	if err != nil {
		fmt.Fprintf(stderr, "bashy %s: open workspace: %v\n", invokedAs, err)
		return 2
	}
	defer root.Close()

	sigCtx, stopSig := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSig()
	turnCtx, cancel := context.WithTimeout(sigCtx, opts.timeout)
	defer cancel()

	parentGrant, launch, err := bindVerifiedOpenCodeGrant(turnCtx, opts.profile, root, nil, opts.agent, workspaceDir)
	if err != nil {
		fmt.Fprintf(stderr, "bashy %s: %v\n", invokedAs, err)
		return 2
	}
	host, parentMCPSock, err := startProfileGrantHost(parentGrant, workspaceDir, opts.grantFile)
	if err != nil {
		fmt.Fprintf(stderr, "bashy %s: start grant host: %v\n", invokedAs, err)
		return 2
	}
	defer host.Close()

	res, runErr := runOpenCodeProfileTurn(turnCtx, invokedAs, launch, parentGrant.name, "", parentGrant.tools, workspaceDir, false, parentMCPSock, opts.prompt)
	emitProfileAgentResult(stdout, opts.asJSON, res)
	if runErr != nil {
		fmt.Fprintf(stderr, "bashy %s: %v\n", invokedAs, runErr)
		if res.ExitCode > 0 {
			return res.ExitCode
		}
		return 1
	}

	if opts.holdGrant {
		done := make(chan struct{})
		go func() {
			_, _ = io.Copy(io.Discard, stdin)
			close(done)
		}()
		select {
		case <-done:
		case <-sigCtx.Done():
		}
	}
	return 0
}

func runProfileDelegate(args []string, _ io.Reader, stdout, stderr io.Writer) int {
	opts, err := parseProfileAgentCLI("delegate", args)
	if err != nil {
		fmt.Fprintln(stderr, "bashy delegate:", err)
		return 2
	}
	launch, err := resolveVerifiedProfileAgent(opts.agent, nil)
	if err != nil {
		fmt.Fprintln(stderr, "bashy delegate:", err)
		return 2
	}

	sigCtx, stopSig := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSig()
	turnCtx, cancel := context.WithTimeout(sigCtx, opts.timeout)
	defer cancel()

	if opts.parentGrant != "" {
		if opts.root != "" {
			fmt.Fprintln(stderr, "bashy delegate: child must inherit workspace from parent grant; omit --root")
			return 2
		}
		childResp, bindErr := requestDelegatedChildGrant(opts.parentGrant, opts.profile, opts.agent)
		if bindErr != nil {
			fmt.Fprintln(stderr, "bashy delegate:", bindErr)
			return 2
		}
		res, runErr := runOpenCodeProfileTurn(turnCtx, "delegate", launch, opts.profile, childResp.ParentProfile, childResp.Tools, childResp.Workspace, true, childResp.MCPSocket, opts.prompt)
		emitProfileAgentResult(stdout, opts.asJSON, res)
		if runErr != nil {
			fmt.Fprintln(stderr, "bashy delegate:", runErr)
			if res.ExitCode > 0 {
				return res.ExitCode
			}
			return 1
		}
		return 0
	}

	workspaceDir, err := validateProfileWorkspaceDir(opts.root)
	if err != nil {
		fmt.Fprintln(stderr, "bashy delegate:", err)
		return 2
	}
	root, err := os.OpenRoot(workspaceDir)
	if err != nil {
		fmt.Fprintln(stderr, "bashy delegate: open workspace:", err)
		return 2
	}
	defer root.Close()

	grant, verifiedLaunch, err := bindVerifiedOpenCodeGrant(turnCtx, opts.profile, root, nil, opts.agent, workspaceDir)
	if err != nil {
		fmt.Fprintln(stderr, "bashy delegate:", err)
		return 2
	}
	host, mcpSock, err := startProfileGrantHost(grant, workspaceDir, "")
	if err != nil {
		fmt.Fprintln(stderr, "bashy delegate: start grant host:", err)
		return 2
	}
	defer host.Close()

	res, runErr := runOpenCodeProfileTurn(turnCtx, "delegate", verifiedLaunch, grant.name, "", grant.tools, workspaceDir, false, mcpSock, opts.prompt)
	emitProfileAgentResult(stdout, opts.asJSON, res)
	if runErr != nil {
		fmt.Fprintln(stderr, "bashy delegate:", runErr)
		if res.ExitCode > 0 {
			return res.ExitCode
		}
		return 1
	}
	return 0
}
