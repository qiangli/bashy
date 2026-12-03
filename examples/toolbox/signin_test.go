package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// --- the fake vault --------------------------------------------------------

// TestBashySecretFixture stands in for `bashy secret` so the sign-in round
// trip needs no cloudbox vault. One file per secret, 0600, outside HOME, so a
// test can also prove what did and did not reach it.
func TestBashySecretFixture(t *testing.T) {
	dir := os.Getenv("TOOLBOX_FAKE_VAULT")
	i := slices.Index(os.Args, "--")
	if dir == "" || i < 0 {
		return
	}
	if err := runFakeSecret(dir, os.Args[i+1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

func vaultPath(dir, name string) string {
	return filepath.Join(dir, strings.ReplaceAll(name, "/", "_"))
}

func runFakeSecret(dir string, args []string) error {
	switch args[0] {
	case "set":
		// Like bashy, the value arrives on stdin and never as an argument.
		if len(args) != 2 {
			return errors.New("fixture expects: secret set NAME with the value on stdin")
		}
		value, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
		if err != nil {
			return err
		}
		if len(value) == 0 {
			return errors.New("secret set read an empty value")
		}
		return os.WriteFile(vaultPath(dir, args[1]), value, 0600)
	case "rm":
		if len(args) != 2 {
			return errors.New("fixture expects: secret rm NAME")
		}
		if err := os.Remove(vaultPath(dir, args[1])); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("secret: %q not found", args[1])
			}
			return err
		}
		return nil
	case "exec":
		if len(args) < 4 || args[2] != "--" {
			return errors.New("fixture expects: secret exec NAME=ENV -- CMD [ARGS]")
		}
		name, env, ok := strings.Cut(args[1], "=")
		if !ok {
			return errors.New("fixture expects an explicit NAME=ENV binding")
		}
		value, err := os.ReadFile(vaultPath(dir, name))
		if err != nil {
			return fmt.Errorf("secret: %q not found", name)
		}
		child := exec.Command(args[3], args[4:]...)
		child.Env = append(os.Environ(), env+"="+string(value))
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		return child.Run()
	}
	return fmt.Errorf("unexpected secret command %q", args[0])
}

// --- the fake authorization server ----------------------------------------

type fakeGrant struct {
	clientID, challenge, redirect, scope, resource string
}

// fakeAuthServer is a standards-only authorization server: RFC 8414
// metadata, RFC 7591 registration, an RFC 7636 authorization endpoint that
// refuses a flow without state or S256, RFC 6749 code and refresh grants and
// RFC 7009 revocation. It knows nothing about any vendor, and neither does
// the toolbox code it exercises.
type fakeAuthServer struct {
	t      *testing.T
	server *httptest.Server
	base   string

	mu          sync.Mutex
	clients     map[string]fakeGrant
	codes       map[string]fakeGrant
	access      map[string]string
	refresh     map[string]fakeGrant
	issued      []string
	revoked     []string
	refreshes   int
	expiresIn   int64
	noS256      bool
	wrongIssuer bool
	scopes      []string
}

func newFakeAuthServer(t *testing.T) *fakeAuthServer {
	f := &fakeAuthServer{
		t: t, clients: map[string]fakeGrant{}, codes: map[string]fakeGrant{},
		access: map[string]string{}, refresh: map[string]fakeGrant{},
		expiresIn: 3600, scopes: []string{"tools.read", "tools.call", "admin"},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/oauth-authorization-server", f.metadata)
	mux.HandleFunc("/register", f.register)
	mux.HandleFunc("/authorize", f.authorize)
	mux.HandleFunc("/token", f.token)
	mux.HandleFunc("/revoke", f.revoke)
	f.server = httptest.NewServer(mux)
	f.base = f.server.URL
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeAuthServer) set(change func(*fakeAuthServer)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f)
}

func (f *fakeAuthServer) read(look func(*fakeAuthServer)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	look(f)
}

func (f *fakeAuthServer) metadata(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	issuer := f.base
	if f.wrongIssuer {
		issuer = "https://somewhere.invalid"
	}
	methods := []string{"S256"}
	if f.noS256 {
		methods = []string{"plain"}
	}
	writeJSON(w, map[string]any{
		"issuer":                                issuer,
		"authorization_endpoint":                f.base + "/authorize",
		"token_endpoint":                        f.base + "/token",
		"registration_endpoint":                 f.base + "/register",
		"revocation_endpoint":                   f.base + "/revoke",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":      methods,
		"token_endpoint_auth_methods_supported": []string{"none"},
		"scopes_supported":                      f.scopes,
	})
}

func (f *fakeAuthServer) register(w http.ResponseWriter, r *http.Request) {
	var request struct {
		ClientName   string   `json:"client_name"`
		RedirectURIs []string `json:"redirect_uris"`
		GrantTypes   []string `json:"grant_types"`
		AuthMethod   string   `json:"token_endpoint_auth_method"`
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err := json.Unmarshal(body, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_client_metadata", "unparseable")
		return
	}
	if len(request.RedirectURIs) != 1 || !isLoopbackRedirect(request.RedirectURIs[0]) {
		writeError(w, http.StatusBadRequest, "invalid_redirect_uri", "a native client registers one loopback redirect")
		return
	}
	// A public client must not ask for a secret-based auth method.
	if request.AuthMethod != "none" {
		writeError(w, http.StatusBadRequest, "invalid_client_metadata", "expected a public client")
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	id := fmt.Sprintf("client-%d", len(f.clients)+1)
	f.clients[id] = fakeGrant{clientID: id, redirect: request.RedirectURIs[0]}
	writeJSON(w, map[string]any{"client_id": id, "redirect_uris": request.RedirectURIs,
		"token_endpoint_auth_method": "none"})
}

func (f *fakeAuthServer) authorize(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	f.mu.Lock()
	defer f.mu.Unlock()
	client, known := f.clients[query.Get("client_id")]
	switch {
	case !known:
		http.Error(w, "unknown client", http.StatusBadRequest)
		return
	case query.Get("response_type") != "code":
		http.Error(w, "unsupported response_type", http.StatusBadRequest)
		return
	case query.Get("redirect_uri") != client.redirect:
		http.Error(w, "redirect_uri does not match the registration", http.StatusBadRequest)
		return
	case query.Get("state") == "":
		http.Error(w, "the flow carried no state", http.StatusBadRequest)
		return
	case query.Get("code_challenge") == "" || query.Get("code_challenge_method") != "S256":
		http.Error(w, "the flow carried no S256 PKCE challenge", http.StatusBadRequest)
		return
	}
	code := fmt.Sprintf("code-%d", len(f.codes)+1)
	f.codes[code] = fakeGrant{clientID: client.clientID, challenge: query.Get("code_challenge"),
		redirect: query.Get("redirect_uri"), scope: query.Get("scope"), resource: query.Get("resource")}
	target, err := url.Parse(query.Get("redirect_uri"))
	if err != nil {
		http.Error(w, "bad redirect", http.StatusBadRequest)
		return
	}
	target.RawQuery = url.Values{"code": {code}, "state": {query.Get("state")}}.Encode()
	http.Redirect(w, r, target.String(), http.StatusFound)
}

func (f *fakeAuthServer) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "unparseable form")
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var grant fakeGrant
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		code := r.PostForm.Get("code")
		found, known := f.codes[code]
		if !known {
			writeError(w, http.StatusBadRequest, "invalid_grant", "unknown code")
			return
		}
		delete(f.codes, code) // single use
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if base64.RawURLEncoding.EncodeToString(sum[:]) != found.challenge {
			writeError(w, http.StatusBadRequest, "invalid_grant", "the code_verifier does not match")
			return
		}
		if r.PostForm.Get("redirect_uri") != found.redirect ||
			r.PostForm.Get("client_id") != found.clientID {
			writeError(w, http.StatusBadRequest, "invalid_grant", "the exchange does not match the flow")
			return
		}
		grant = found
	case "refresh_token":
		found, known := f.refresh[r.PostForm.Get("refresh_token")]
		if !known {
			writeError(w, http.StatusBadRequest, "invalid_grant", "unknown refresh token")
			return
		}
		if r.PostForm.Get("client_id") != found.clientID {
			writeError(w, http.StatusBadRequest, "invalid_grant", "the refresh is for another client")
			return
		}
		f.refreshes++
		grant = found
	default:
		writeError(w, http.StatusBadRequest, "unsupported_grant_type", "")
		return
	}
	access := fmt.Sprintf("access-token-%d", len(f.issued)+1)
	refresh := fmt.Sprintf("refresh-token-%d", len(f.issued)+1)
	f.issued = append(f.issued, access, refresh)
	f.access[access] = grant.clientID
	f.refresh[refresh] = grant
	answer := map[string]any{"access_token": access, "refresh_token": refresh,
		"token_type": "Bearer", "expires_in": f.expiresIn}
	if grant.scope != "" {
		answer["scope"] = grant.scope
	}
	writeJSON(w, answer)
}

func (f *fakeAuthServer) revoke(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "unparseable form")
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	token := r.PostForm.Get("token")
	f.revoked = append(f.revoked, token)
	delete(f.access, token)
	delete(f.refresh, token)
	// RFC 7009: the answer is an empty 200 whether or not the token was live.
	w.WriteHeader(http.StatusOK)
}

func (f *fakeAuthServer) live(token string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.access[token]
	return ok
}

func isLoopbackRedirect(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" {
		return false
	}
	host, _, err := net.SplitHostPort(u.Host)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func writeJSON(w http.ResponseWriter, body map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, code, description string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": code, "error_description": description})
}

// --- the fake protected MCP server ----------------------------------------

// protectedServer is an MCP endpoint that answers unauthenticated requests
// with a Bearer challenge pointing at its RFC 9728 metadata, which is how an
// app server asks to be signed in to.
type protectedServer struct {
	server *httptest.Server
	base   string
	auth   *fakeAuthServer

	mu   sync.Mutex
	seen []string
}

func newProtectedServer(t *testing.T, auth *fakeAuthServer) *protectedServer {
	p := &protectedServer{auth: auth}
	upstream := mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return counterServer() }, nil)
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/oauth-protected-resource", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{
			"resource":              p.base + "/mcp",
			"authorization_servers": []string{auth.base},
			"scopes_supported":      []string{"tools.read", "tools.call"},
		})
	})
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token != "" {
			p.mu.Lock()
			if len(p.seen) == 0 || p.seen[len(p.seen)-1] != token {
				p.seen = append(p.seen, token)
			}
			p.mu.Unlock()
		}
		if token == "" || !auth.live(token) {
			w.Header().Set("WWW-Authenticate", fmt.Sprintf(
				`Bearer resource_metadata="%s/.well-known/oauth-protected-resource"`, p.base))
			writeError(w, http.StatusUnauthorized, "invalid_token", "sign in first")
			return
		}
		upstream.ServeHTTP(w, r)
	})
	p.server = httptest.NewServer(mux)
	p.base = p.server.URL
	t.Cleanup(p.server.Close)
	return p
}

func (p *protectedServer) tokens() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.seen)
}

// --- the harness -----------------------------------------------------------

// transcript collects every byte the toolbox wrote, so one assertion at the
// end can prove no token ever reached an output or a log.
type transcript struct {
	mu   sync.Mutex
	text bytes.Buffer
}

func (x *transcript) add(data []byte) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.text.Write(data)
}

func (x *transcript) String() string {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.text.String()
}

type signinHarness struct {
	t     *testing.T
	ctx   context.Context
	auth  *fakeAuthServer
	app   *protectedServer
	vault string
	log   *transcript
	// stray, when set, knocks on the loopback callback before the browser
	// reaches it.
	stray func(redirect string)
	// lastStdout and lastStderr are the most recent signin run's two streams,
	// kept apart as well as in the transcript so a test can tell which one a
	// value reached.
	lastStdout, lastStderr []byte
}

func newSigninHarness(t *testing.T) *signinHarness {
	ctx := isolatedToolbox(t)
	vault := t.TempDir()
	t.Setenv("TOOLBOX_FAKE_VAULT", vault)
	auth := newFakeAuthServer(t)
	return &signinHarness{t: t, ctx: ctx, auth: auth, app: newProtectedServer(t, auth),
		vault: vault, log: &transcript{}}
}

// run captures the output as well as returning it, so nothing escapes the
// no-token-anywhere check at the end of a test.
func (h *signinHarness) run(args ...string) ([]byte, int) {
	h.t.Helper()
	cmd := exec.CommandContext(h.ctx, "./bin/toolbox", args...)
	out, err := cmd.CombinedOutput()
	h.log.add(out)
	status := 0
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		status = exit.ExitCode()
	} else if err != nil {
		h.t.Fatalf("toolbox %v: %v\n%s", args, err, out)
	}
	return out, status
}

func (h *signinHarness) must(args ...string) []byte {
	h.t.Helper()
	out, status := h.run(args...)
	if status != 0 {
		h.t.Fatalf("toolbox %v exited %d\n%s", args, status, out)
	}
	return out
}

// signin drives the whole flow: it starts `toolbox signin`, plays the part of
// the person's browser on the address the toolbox prints, and returns the
// envelope plus the authorization address that was opened.
func (h *signinHarness) signin(args ...string) (map[string]any, string, int) {
	h.t.Helper()
	cmd := exec.CommandContext(h.ctx, "./bin/toolbox", args...)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	pipe, err := cmd.StderrPipe()
	if err != nil {
		h.t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		h.t.Fatal(err)
	}
	opened := make(chan string, 1)
	var stderr bytes.Buffer
	done := make(chan struct{})
	go func() {
		defer close(done)
		scanner := bufio.NewScanner(pipe)
		for scanner.Scan() {
			line := scanner.Text()
			stderr.WriteString(line + "\n")
			if strings.HasPrefix(line, h.auth.base+"/authorize?") {
				select {
				case opened <- line:
				default:
				}
			}
		}
	}()
	address := ""
	select {
	case address = <-opened:
		if h.stray != nil {
			opened, err := url.Parse(address)
			if err != nil {
				h.t.Fatal(err)
			}
			h.stray(opened.Query().Get("redirect_uri"))
		}
		h.browse(address)
	case <-done:
		// The run ended before any browser step (a preview, a refusal or a
		// pending approval).
	case <-time.After(30 * time.Second):
		h.t.Fatal("toolbox signin printed no authorization address")
	}
	status := 0
	if err := cmd.Wait(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			h.t.Fatalf("toolbox signin: %v\n%s", err, stderr.String())
		}
		status = exit.ExitCode()
	}
	<-done
	h.log.add(stdout.Bytes())
	h.log.add(stderr.Bytes())
	h.lastStdout, h.lastStderr = stdout.Bytes(), stderr.Bytes()
	fields := map[string]any{}
	if stdout.Len() != 0 {
		if err := json.Unmarshal(stdout.Bytes(), &fields); err != nil {
			h.t.Fatalf("signin envelope: %v\n%s", err, stdout.String())
		}
	}
	return fields, address, status
}

// browse is the person's browser: it follows the authorization address and
// the loopback redirect behind it, exactly as a browser would.
func (h *signinHarness) browse(address string) {
	h.t.Helper()
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Get(address)
	if err != nil {
		h.t.Fatalf("browsing %s: %v", address, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		h.t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "Signed in") {
		h.t.Fatalf("the sign-in page answered %s: %s", resp.Status, body)
	}
	// The redirect lands on this machine, not anywhere else.
	if !isLoopbackRedirect(strings.SplitN(resp.Request.URL.String(), "?", 2)[0]) {
		h.t.Fatalf("the browser was redirected off the loopback: %s", resp.Request.URL)
	}
}

func (h *signinHarness) tokenSet(name string) map[string]any {
	h.t.Helper()
	data, err := os.ReadFile(vaultPath(h.vault, oauthSecretNameForTest(name)))
	if err != nil {
		h.t.Fatalf("the sign-in was not stored in bashy secret: %v", err)
	}
	if bytes.ContainsAny(data, "\r\n") {
		h.t.Fatalf("the stored token set is not one line: %q", data)
	}
	var set map[string]any
	if err := json.Unmarshal(data, &set); err != nil {
		h.t.Fatalf("stored token set: %v", err)
	}
	return set
}

func (h *signinHarness) rewriteTokenSet(name string, change func(map[string]any)) {
	h.t.Helper()
	set := h.tokenSet(name)
	change(set)
	data, err := json.Marshal(set)
	if err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(vaultPath(h.vault, oauthSecretNameForTest(name)), data, 0600); err != nil {
		h.t.Fatal(err)
	}
}

func oauthSecretNameForTest(name string) string { return "toolbox/" + name + "/oauth" }

// checkNoTokenEscaped is the story's third acceptance: no token in logs,
// output, records or anything an agent can read. The vault is excluded — it
// is the one place a token belongs.
func (h *signinHarness) checkNoTokenEscaped(name string) {
	h.t.Helper()
	var tokens []string
	h.auth.read(func(f *fakeAuthServer) { tokens = slices.Clone(f.issued) })
	if len(tokens) == 0 {
		h.t.Fatal("the fake authorization server issued no token to look for")
	}
	text := h.log.String()
	for _, token := range tokens {
		if strings.Contains(text, token) {
			h.t.Fatalf("a token reached the toolbox output or log: %s", token)
		}
	}
	// The registered command's record is what every agent on the host reads.
	record, status := h.run("list", "--json")
	if status != 0 {
		h.t.Fatalf("list exited %d", status)
	}
	// A removed tool has no record left to read, which is also the answer.
	shown, err := exec.CommandContext(h.ctx, "bashy", "commands", "show", name, "--json").CombinedOutput()
	if err != nil {
		shown = nil
	}
	for _, token := range tokens {
		if bytes.Contains(record, []byte(token)) {
			h.t.Fatalf("a token reached the toolbox record: %s", token)
		}
		if bytes.Contains(shown, []byte(token)) {
			h.t.Fatalf("a token reached the registered command's record: %s", token)
		}
	}
	// And nothing under HOME, which holds the approvals, the registry and
	// every cache the toolbox and bashy write.
	home := os.Getenv("HOME")
	err = filepath.WalkDir(home, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		for _, token := range tokens {
			if bytes.Contains(data, []byte(token)) {
				return fmt.Errorf("a token was written to %s", strings.TrimPrefix(path, home))
			}
		}
		return nil
	})
	if err != nil {
		h.t.Fatal(err)
	}
}

// --- the tests -------------------------------------------------------------

// TestSigninRoundTrip is the story's acceptance: discovery, a loopback
// redirect with state and PKCE, the exchange, the token in bashy secret, a
// call that carries it, a refresh when it expires, and revocation on removal.
func TestSigninRoundTrip(t *testing.T) {
	h := newSigninHarness(t)
	const name = "signin-probe"
	endpoint := h.app.base + "/mcp"

	// A server that answers with a Bearer challenge attaches, and says so.
	added := decodeTool(t, h.must("add", endpoint, "--name", name, "--json"))
	if added.Name != name || added.Kind != "mcp" || added.Granted {
		t.Fatalf("add: %+v", added)
	}
	var addFields map[string]any
	if err := json.Unmarshal(h.must("add", endpoint, "--name", "preview-probe", "--dry-run", "--json"), &addFields); err != nil {
		t.Fatal(err)
	}
	if addFields["signin_required"] != true {
		t.Fatalf("add did not report that a sign-in is needed: %v", addFields)
	}

	// Nothing happens at the authorization server until the person allows it.
	pending, _, status := h.signin("signin", name, "--scope", "tools.read", "--no-browser", "--json")
	if status != 6 || pending["approval"] == nil || pending["signed_in"] != false {
		t.Fatalf("signin without an approval exited %d: %v", status, pending)
	}
	if pending["issuer"] != h.auth.base {
		t.Fatalf("signin reported issuer %v, want %v", pending["issuer"], h.auth.base)
	}
	if _, err := os.Stat(vaultPath(h.vault, oauthSecretNameForTest(name))); err == nil {
		t.Fatal("a pending sign-in stored a token")
	}
	h.auth.read(func(f *fakeAuthServer) {
		if len(f.clients) != 0 || len(f.issued) != 0 {
			t.Fatalf("a pending sign-in reached the authorization server: %+v", f.clients)
		}
	})
	checkApproval(t, h.ctx, pending["approval"].(string), "signin "+name,
		[]string{"address:" + endpoint, "commit:", "licence:", "kind:mcp",
			"effects:read,write,exec,net", "issuer:" + h.auth.base,
			"redirect:http://127.0.0.1/toolbox-callback", "scopes:tools.read"},
		[]string{"credentials"})
	decideApproval(t, h.ctx, "allow", pending["approval"].(string))

	fields, address, status := h.signin("signin", name, "--scope", "tools.read", "--no-browser", "--json")
	if status != 0 || fields["signed_in"] != true {
		t.Fatalf("signin exited %d: %v", status, fields)
	}
	if fields["issuer"] != h.auth.base {
		t.Fatalf("signin issuer: %v", fields["issuer"])
	}
	// Narrowest scopes: only what was asked for, and only what was granted.
	if scopes, ok := fields["scopes"].([]any); !ok || len(scopes) != 1 || scopes[0] != "tools.read" {
		t.Fatalf("signin recorded scopes %v, want [tools.read]", fields["scopes"])
	}

	// State and PKCE on the flow, and a redirect that cannot leave the host.
	opened, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	query := opened.Query()
	if query.Get("state") == "" || query.Get("code_challenge") == "" ||
		query.Get("code_challenge_method") != "S256" {
		t.Fatalf("the authorization address lacked state or S256 PKCE: %s", opened.RawQuery)
	}
	if query.Get("scope") != "tools.read" || query.Get("resource") != endpoint {
		t.Fatalf("the authorization address asked for %q at %q", query.Get("scope"), query.Get("resource"))
	}
	if !isLoopbackRedirect(query.Get("redirect_uri")) ||
		!strings.HasSuffix(query.Get("redirect_uri"), "/toolbox-callback") {
		t.Fatalf("redirect_uri was not a loopback callback: %s", query.Get("redirect_uri"))
	}
	// The client was registered dynamically: no vendor id is built in.
	h.auth.read(func(f *fakeAuthServer) {
		if len(f.clients) != 1 {
			t.Fatalf("expected one dynamically registered client, got %d", len(f.clients))
		}
	})

	// The token set is in bashy secret, and in no record.
	set := h.tokenSet(name)
	if set["access_token"] == "" || set["refresh_token"] == "" {
		t.Fatalf("stored token set: %v", set)
	}

	// Granting and calling: the call carries the access token.
	grantTool(t, h.ctx, name)
	called := h.must("call", name, "step", "--json")
	var result struct{ Result counterResult }
	if err := json.Unmarshal(called, &result); err != nil || result.Result.Count != 1 {
		t.Fatalf("call through a sign-in: %v\n%s", err, called)
	}
	first := set["access_token"].(string)
	if seen := h.app.tokens(); len(seen) == 0 || seen[len(seen)-1] != first {
		t.Fatalf("the app server saw %v, want the stored access token", seen)
	}
	h.auth.read(func(f *fakeAuthServer) {
		if f.refreshes != 0 {
			t.Fatalf("a live token was refreshed %d times", f.refreshes)
		}
	})

	// Refresh on expiry: the next call renews before it connects.
	h.rewriteTokenSet(name, func(set map[string]any) {
		set["expires_at"] = time.Now().Add(-time.Minute).Unix()
	})
	called = h.must("call", name, "step", "--json")
	if err := json.Unmarshal(called, &result); err != nil || result.Result.Count != 1 {
		t.Fatalf("call after a refresh: %v\n%s", err, called)
	}
	h.auth.read(func(f *fakeAuthServer) {
		if f.refreshes != 1 {
			t.Fatalf("expected one refresh, got %d", f.refreshes)
		}
	})
	renewed := h.tokenSet(name)
	second, ok := renewed["access_token"].(string)
	if !ok || second == first {
		t.Fatalf("the refresh did not replace the access token: %v", renewed)
	}
	if expiry, ok := renewed["expires_at"].(float64); !ok || int64(expiry) <= time.Now().Unix() {
		t.Fatalf("the refreshed set kept a stale expiry: %v", renewed["expires_at"])
	}
	if seen := h.app.tokens(); seen[len(seen)-1] != second {
		t.Fatalf("the app server saw %v, want the refreshed token", seen)
	}

	h.checkNoTokenEscaped(name)

	// Removal revokes the grant and deletes the token set.
	var removed map[string]any
	if err := json.Unmarshal(h.must("rm", name, "--json"), &removed); err != nil {
		t.Fatal(err)
	}
	if removed["removed"] != true || removed["revoked"] != true {
		t.Fatalf("rm: %v", removed)
	}
	if _, err := os.Stat(vaultPath(h.vault, oauthSecretNameForTest(name))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rm left the token set behind: %v", err)
	}
	h.auth.read(func(f *fakeAuthServer) {
		if !slices.Contains(f.revoked, second) || !slices.Contains(f.revoked, renewed["refresh_token"].(string)) {
			t.Fatalf("rm revoked %v, want both live tokens", f.revoked)
		}
	})
	h.checkNoTokenEscaped(name)
}

// A preview reaches the authorization server's metadata and stops there: no
// client is registered, no browser opens and nothing is stored.
func TestSigninDryRunChangesNothing(t *testing.T) {
	h := newSigninHarness(t)
	const name = "preview-signin"
	h.must("add", h.app.base+"/mcp", "--name", name, "--json")
	fields, address, status := h.signin("signin", name, "--dry-run", "--no-browser", "--json")
	if status != 0 || fields["dry_run"] != true || fields["signed_in"] != false {
		t.Fatalf("signin --dry-run exited %d: %v", status, fields)
	}
	if address != "" {
		t.Fatalf("a preview opened %s", address)
	}
	if fields["issuer"] != h.auth.base {
		t.Fatalf("a preview did not report the issuer it found: %v", fields)
	}
	// RFC 9728 metadata is reported so a person can pick narrower scopes.
	available, ok := fields["scopes_available"].([]any)
	if !ok || len(available) != 2 {
		t.Fatalf("a preview did not report the resource's scopes: %v", fields)
	}
	h.auth.read(func(f *fakeAuthServer) {
		if len(f.clients) != 0 || len(f.issued) != 0 {
			t.Fatal("a preview registered a client or took a token")
		}
	})
	if entries, err := os.ReadDir(h.vault); err != nil || len(entries) != 0 {
		t.Fatalf("a preview wrote to the vault: %v %v", entries, err)
	}
	log, err := os.ReadFile(filepath.Join(os.Getenv("TOOLBOX_FAKE_APPROVALS"), "requests"))
	if err == nil && len(log) != 0 {
		t.Fatalf("a preview raised an approval: %s", log)
	}
}

// A local MCP server command has no browser sign-in: the flow needs an
// endpoint a browser can reach.
func TestSigninRefusesLocalServer(t *testing.T) {
	h := newSigninHarness(t)
	const name = "local-probe"
	h.must("add", name, "--", "bashy", "mcp", "serve", "--tools", "echo")
	out, status := h.run("signin", name, "--json")
	if status != 1 || !bytes.Contains(out, []byte("hosted MCP endpoint")) {
		t.Fatalf("signin on a local server exited %d\n%s", status, out)
	}
}

// An authorization server that does not hold to its own identity, or does not
// offer PKCE S256, is refused before anything is opened or stored.
func TestSigninRefusesUntrustworthyServer(t *testing.T) {
	for _, probe := range []struct {
		name, want string
		break_     func(*fakeAuthServer)
	}{
		{"mismatched-issuer", "no authorization server", func(f *fakeAuthServer) { f.wrongIssuer = true }},
		{"no-pkce", "no authorization server", func(f *fakeAuthServer) { f.noS256 = true }},
	} {
		t.Run(probe.name, func(t *testing.T) {
			h := newSigninHarness(t)
			h.auth.set(probe.break_)
			h.must("add", h.app.base+"/mcp", "--name", probe.name, "--json")
			out, status := h.run("signin", probe.name, "--json")
			if status != 1 || !bytes.Contains(out, []byte(probe.want)) {
				t.Fatalf("signin exited %d\n%s", status, out)
			}
			if entries, err := os.ReadDir(h.vault); err != nil || len(entries) != 0 {
				t.Fatalf("a refused sign-in wrote to the vault: %v %v", entries, err)
			}
		})
	}
}

// A sign-in whose stored token set is gone, or expired with nothing to
// refresh from, refuses the call and says how to fix it; it never calls the
// app server without a credential.
func TestCallWithoutALiveSignin(t *testing.T) {
	h := newSigninHarness(t)
	const name = "stale-signin"
	endpoint := h.app.base + "/mcp"
	h.must("add", endpoint, "--name", name, "--json")
	pending, _, status := h.signin("signin", name, "--no-browser", "--json")
	if status != 6 {
		t.Fatalf("signin exited %d: %v", status, pending)
	}
	decideApproval(t, h.ctx, "allow", pending["approval"].(string))
	if _, _, status := h.signin("signin", name, "--no-browser", "--json"); status != 0 {
		t.Fatalf("signin exited %d", status)
	}
	grantTool(t, h.ctx, name)

	// Expired, with the refresh token removed: nothing to renew from.
	h.rewriteTokenSet(name, func(set map[string]any) {
		set["expires_at"] = time.Now().Add(-time.Minute).Unix()
		delete(set, "refresh_token")
	})
	out, status := h.run("call", name, "step", "--json")
	if status != 1 || !bytes.Contains(out, []byte("expired")) ||
		!bytes.Contains(out, []byte("toolbox signin "+name)) {
		t.Fatalf("call with an expired sign-in exited %d\n%s", status, out)
	}

	// Gone from the vault altogether.
	if err := os.Remove(vaultPath(h.vault, oauthSecretNameForTest(name))); err != nil {
		t.Fatal(err)
	}
	out, status = h.run("call", name, "step", "--json")
	if status != 1 || !bytes.Contains(out, []byte("not signed in")) {
		t.Fatalf("call with no sign-in exited %d\n%s", status, out)
	}
	h.checkNoTokenEscaped(name)
}

// Every flow carries its own state and PKCE challenge, so one authorization
// address can never be replayed into another sign-in.
func TestSigninFlowsAreFresh(t *testing.T) {
	h := newSigninHarness(t)
	var addresses []string
	for _, name := range []string{"fresh-one", "fresh-two"} {
		h.must("add", h.app.base+"/mcp", "--name", name, "--json")
		pending, _, status := h.signin("signin", name, "--no-browser", "--json")
		if status != 6 {
			t.Fatalf("signin %s exited %d: %v", name, status, pending)
		}
		decideApproval(t, h.ctx, "allow", pending["approval"].(string))
		fields, address, status := h.signin("signin", name, "--no-browser", "--json")
		if status != 0 || fields["signed_in"] != true {
			t.Fatalf("signin %s exited %d: %v", name, status, fields)
		}
		addresses = append(addresses, address)
	}
	first, err := url.Parse(addresses[0])
	if err != nil {
		t.Fatal(err)
	}
	second, err := url.Parse(addresses[1])
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"state", "code_challenge", "redirect_uri"} {
		if first.Query().Get(key) == "" || first.Query().Get(key) == second.Query().Get(key) {
			t.Fatalf("%s was empty or reused across flows: %q", key, first.Query().Get(key))
		}
	}
	// A state short enough to guess is no protection.
	if len(first.Query().Get("state")) < 20 {
		t.Fatalf("state is only %d characters", len(first.Query().Get("state")))
	}
	// The challenge is a 43-character base64url S256 digest, never the
	// verifier itself sent in the clear.
	challenge := first.Query().Get("code_challenge")
	digest, err := base64.RawURLEncoding.DecodeString(challenge)
	if err != nil || len(digest) != sha256.Size {
		t.Fatalf("code_challenge %q is not a base64url S256 digest: %v", challenge, err)
	}
}

// The loopback callback belongs to one flow: a request carrying another state
// is answered and discarded, and the sign-in it tried to hijack still
// completes.
func TestCallbackRefusesAnotherState(t *testing.T) {
	h := newSigninHarness(t)
	const name = "stray-callback"
	h.must("add", h.app.base+"/mcp", "--name", name, "--json")
	pending, _, status := h.signin("signin", name, "--no-browser", "--json")
	if status != 6 {
		t.Fatalf("signin exited %d: %v", status, pending)
	}
	decideApproval(t, h.ctx, "allow", pending["approval"].(string))

	// Knock on the callback with somebody else's state before the browser
	// gets there.
	h.stray = func(redirect string) {
		stray := redirect + "?code=stolen&state=another-flow"
		resp, err := http.Get(stray)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest ||
			!strings.Contains(string(body), "did not come from") {
			t.Fatalf("a stray callback answered %s: %s", resp.Status, body)
		}
	}
	fields, _, status := h.signin("signin", name, "--no-browser", "--json")
	if status != 0 || fields["signed_in"] != true {
		t.Fatalf("a stray callback broke the sign-in (exit %d): %v", status, fields)
	}
	// The exchange used the real flow's code, not the stray one.
	h.auth.read(func(f *fakeAuthServer) {
		if len(f.issued) != 2 {
			t.Fatalf("expected one token pair, got %v", f.issued)
		}
	})
}
