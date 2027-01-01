package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/coreutils/tool"
	"github.com/qiangli/yoke/external/sphere"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/fleet/cloudboxfake"
	"github.com/qiangli/yoke/pkg/social"
)

func TestMCPSocialSchemaCoverage(t *testing.T) {
	ringDir(t)
	check := func(opts yokemcp.Options) []string {
		t.Helper()
		definitions, err := mcpToolDefinitions(opts)
		if err != nil {
			t.Fatal(err)
		}
		published := map[string]map[string]any{}
		for _, definition := range definitions {
			schema, _ := definition.InputSchema.(map[string]any)
			properties, _ := schema["properties"].(map[string]any)
			if _, generic := properties["args"]; !generic && schema["additionalProperties"] == false {
				published[definition.Name] = properties
			}
		}
		var missing []string
		for _, verb := range []string{"profile", "contacts", "sphere"} {
			schemas := cobraSchemas(verb)
			if _, ok := schemas[verb]; !ok {
				missing = append(missing, verb)
			}
			for path, schema := range schemas {
				if path == "sphere" {
					continue
				}
				props := published[socialMCPName(path)]
				if props == nil {
					missing = append(missing, path)
					continue
				}
				for _, flag := range schema.Flags {
					_, exists := props[flag.Name]
					if path == "profile visibility" && flag.Name == "owner-secret" {
						_, writeExists := published["profile_visibility_set"][flag.Name]
						if exists || !writeExists {
							t.Error("only the visibility write tool should have an owner-secret property")
						}
						continue
					}
					switch flag.Name {
					case "master", "token", "herald":
						if exists {
							t.Errorf("%s exposes reserved flag --%s", path, flag.Name)
						}
					default:
						if !exists {
							t.Errorf("%s has no schema property for --%s", path, flag.Name)
						}
					}
				}
			}
		}
		slices.Sort(missing)
		return missing
	}
	opts := mcpVerbOptions(t, "", "default")
	if missing := check(opts); len(missing) != 0 {
		t.Fatalf("social commands missing schema-backed MCP tools: %s", strings.Join(missing, ", "))
	}
	registered := opts.Registered
	opts.Registered = func() []yokemcp.RegisteredCommand {
		return slices.DeleteFunc(registered(), func(cmd yokemcp.RegisteredCommand) bool {
			return cmd.Name == "sphere_chat_read"
		})
	}
	if missing := check(opts); !slices.Equal(missing, []string{"sphere chat read"}) {
		t.Fatalf("coverage guard with sphere_chat_read hidden returned %v", missing)
	}
}

// The pinned peer adapter keeps its chat constructor private. Compare its
// public Cobra help to the subtree Bashy can project into MCP.
func TestMCPSocialSphereSchemaMatchesCLI(t *testing.T) {
	help := func(args ...string) string {
		t.Helper()
		cmd := sphere.NewSphereCmd()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetArgs(append(args, "--help"))
		if err := cmd.ExecuteContext(t.Context()); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	schemas := cobraSchemas("sphere")
	if _, ok := schemas["sphere chat"]; !ok {
		t.Fatal("sphere chat has no schema")
	}
	_, section, ok := strings.Cut(help("chat"), "Available Commands:\n")
	if !ok {
		t.Fatal("sphere chat help has no subcommand list")
	}
	section, _, _ = strings.Cut(section, "\n\n")
	for _, line := range strings.Split(section, "\n") {
		name, _, _ := strings.Cut(strings.TrimSpace(line), " ")
		if name == "" || name == "help" {
			continue
		}
		path := "sphere chat " + name
		schema, ok := schemas[path]
		if !ok {
			t.Errorf("%s has no Cobra schema", path)
			continue
		}
		_, flags, _ := strings.Cut(help("chat", name), "Flags:\n")
		for _, line := range strings.Split(flags, "\n") {
			_, flag, ok := strings.Cut(line, "--")
			if !ok {
				continue
			}
			flag = strings.Fields(flag)[0]
			if flag == "help" {
				continue
			}
			if !slices.ContainsFunc(schema.Flags, func(f tool.ArgFlag) bool { return f.Name == flag }) {
				t.Errorf("%s --%s has no Cobra schema flag", path, flag)
			}
		}
	}
}

func TestMCPSocialReadParity(t *testing.T) {
	ringDir(t)
	home := t.TempDir()
	box := cloudboxfake.New(t)
	const owner = "owner@example.invalid"
	pairing := box.PairHost(t, box.AddOwner(owner), "fixture-desk")
	configureMCPSocialFixture(t, home, box.URL(), owner, pairing)
	box.SeedProfile(owner, social.Profile{ID: "self", Visibility: social.VisibilityPrivate,
		Cards: map[string]social.Card{"team": {DisplayName: "Team card"}, "public": {DisplayName: "Public card"}},
	})
	box.SeedProfile("contact@example.invalid", social.Profile{
		ID: "contact", Visibility: social.VisibilityPublic,
		Cards: map[string]social.Card{"public": {DisplayName: "Example Contact", Emails: []string{"contact@example.invalid"}}},
	})
	if out := runMCPSocialFixtureCLI(t.Context(), []string{"contacts", "add", "contact"}); out.ExitCode != 0 {
		t.Fatalf("cache fixture failed: %v", out.Stderr)
	}

	outpost := filepath.Join(home, "fixture-outpost")
	if runtime.GOOS != "windows" {
		if err := os.WriteFile(outpost, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("OUTPOST_BIN", outpost)
	}
	useMCPSocialFixtureCLI(t)
	ctx, cs, _ := mcpFrontClient(t, mcpVerbOptions(t, "", "default"))
	for _, tc := range []struct {
		name string
		args map[string]any
		argv []string
	}{
		{"profile_show", map[string]any{"json": true}, []string{"profile", "show", "--json"}},
		{"profile_show", map[string]any{"json": true, "circle": "team"}, []string{"profile", "show", "--json", "--circle", "team"}},
		{"profile_show", map[string]any{"json": true, "public": true}, []string{"profile", "show", "--json", "--public"}},
		{"profile_show", map[string]any{"json": true, "who": "contact"}, []string{"profile", "show", "--json", "contact"}},
		{"profile_visibility", map[string]any{}, []string{"profile", "visibility"}},
		{"contacts_list", map[string]any{"json": true}, []string{"contacts", "list", "--json"}},
		{"contacts_show", map[string]any{"name": "contact"}, []string{"contacts", "show", "contact"}},
		{"contacts_export", map[string]any{"format": "json"}, []string{"contacts", "export", "--format=json"}},
		{"contacts_reach", map[string]any{"name": "contact", "json": true}, []string{"contacts", "reach", "--json", "contact"}},
		{"contacts_scope_list", map[string]any{"json": true}, []string{"contacts", "scope", "list", "--json"}},
		{"contacts_log", map[string]any{}, []string{"contacts", "log"}},
		{"sphere_chat_read", map[string]any{"contact": "contact@example.invalid", "since": "last", "json": true}, []string{"sphere", "chat", "read", "--since=last", "--json", "contact@example.invalid"}},
		{"sphere_chat_list", map[string]any{"json": true}, []string{"sphere", "chat", "list", "--json"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if runtime.GOOS == "windows" && tc.argv[0] == "sphere" {
				t.Skip("the fake outpost executable is a POSIX shell script")
			}
			want := runMCPSocialFixtureCLI(ctx, tc.argv)
			got := mcpVerbDecode(t, mcpSessionCall(t, ctx, cs, tc.name, tc.args))
			if want.ExitCode != 0 || !reflect.DeepEqual(got, want) {
				t.Fatalf("MCP = %#v, CLI = %#v", got, want)
			}
		})
	}
}

func TestMCPSocialWriteGates(t *testing.T) {
	ringDir(t)
	exec := fakeMCPVerb(t)
	ctx, cs, _ := mcpFrontClient(t, mcpVerbOptions(t, "", "default"))
	for name, args := range map[string]map[string]any{
		"profile_set":            {"fields": `["display_name=Owner"]`},
		"profile_visibility_set": {"level": "public"},
		"profile_grant_list":     {"owner-secret": "profile-owner"},
		"profile_grant_revoke":   {"owner-secret": "profile-owner", "id": "grant-id"},
		"profile_card_set":       {"fields": `["display_name=Team"]`, "circle": "team"},
		"profile_card_remove":    {"circle": "team"},
		"profile_card_agent_add": {"name": "@steward", "skills": `[{"sentence":"bashy inbox"}]`, "autonomous": "read", "approval": "write", "response": "hourly"},
		"profile_sign-in":        {"provider": "facebook"},
		"profile_card_agent_rm":  {"name": "@steward"},
		"profile_storage_set":    {"circle": "team", "address": "https://github.com/fixture/example.git"},
		"profile_storage_verify": {"circle": "team"},
		"profile_embed":          {"url": "https://example.invalid"},
		"circle_store_set":       {"circle": "team", "kind": "git", "address": "https://github.com/fixture/example.git"},
		"circle_store_verify":    {"circle": "team"},
		"contacts_sync":          {},
		"contacts_add":           {"id_or_url": "contact"},
		"contacts_reach_herald":  {"name": "contact"},
		"contacts_scope_allow":   {"agent": "agent", "action": "chat", "target": "contact"},
		"contacts_scope_deny":    {"agent": "agent", "action": "chat", "target": "contact"},
		"sphere_chat_send":       {"contact": "contact", "text": "hello"},
	} {
		t.Run(name, func(t *testing.T) {
			result := mcpSessionCall(t, ctx, cs, name, args)
			gated := mcpGatedDecode(t, result)
			if !result.IsError || gated.State != yokemcp.GatedState || !slices.Contains(gated.Effects, atlas.EffPriv) {
				t.Fatalf("unexpected write result: %+v", result)
			}
		})
	}
	ctx, cs, _ = mcpFrontClient(t, mcpVerbOptions(t, "destroy,spend,cred,priv", "peer"))
	legacy := mcpVerbDecode(t, mcpSessionCall(t, ctx, cs, "peer", map[string]any{
		"args": []string{"chat", "send", "contact", "hello"},
	}))
	if legacy.ExitCode == 0 || !strings.Contains(legacy.Stderr, "sphere_chat") {
		t.Fatalf("generic peer chat reply = %+v", legacy)
	}
	if exec.Calls != 0 {
		t.Fatal("a denied tool reached the command runner")
	}
	ctx, cs, _ = mcpFrontClient(t, mcpVerbOptions(t, "priv", "profile_set"))
	_ = mcpSessionCall(t, ctx, cs, "profile_set", map[string]any{
		"fields": `["display_name=Owner","links=https://example.invalid"]`, "json": true,
	})
	want := []string{"profile", "set", "--json", "--", "display_name=Owner", "links=https://example.invalid"}
	if exec.Calls != 1 || !slices.Equal(exec.Argv[1:], want) {
		t.Fatalf("granted write argv = %v, want %v", exec.Argv[1:], want)
	}
}

func TestMCPSocialScopedCredentialStaysOffWire(t *testing.T) {
	ringDir(t)
	box := cloudboxfake.New(t)
	const owner = "owner@example.invalid"
	const scoped = "fixture-scoped-profile-credential"
	pairing := box.PairHost(t, box.AddOwner(owner), "fixture-desk")
	box.SeedProfile(owner, social.Profile{ID: "self", Visibility: social.VisibilityPrivate})
	scopedWrite := make(chan bool, 1)
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/v1/secrets/profile-write-"):
			_ = json.NewEncoder(w).Encode(map[string]string{"value": scoped})
		case r.Method == http.MethodPut && r.URL.Path == "/api/v1/profile":
			scopedWrite <- r.Header.Get("Authorization") == "Bearer "+scoped
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(map[string]string{"code": scoped, "error": scoped})
		default:
			box.Master.Config.Handler.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(hub.Close)
	home := t.TempDir()
	configureMCPSocialFixture(t, home, hub.URL, owner, pairing)
	t.Setenv("BASHY_SECRETS_TOKEN", "fixture-vault")
	auditPath := filepath.Join(home, "audit.jsonl")
	t.Setenv("BASHY_AUDIT", auditPath)
	useMCPSocialFixtureCLI(t)
	opts, err := mcpOptions("priv", "profile_visibility_set")
	if err != nil {
		t.Fatal(err)
	}
	replies := make(chan []byte, 1)
	opts.Policy.Execute = func(ctx context.Context, _ *mcpsdk.CallToolRequest, next func(context.Context) (mcpsdk.Result, error)) (mcpsdk.Result, error) {
		result, err := next(ctx)
		_, _, record := mcpGatewayOutcome(result, err)
		replies <- record
		return result, err
	}
	ctx, cs, _ := mcpFrontClient(t, opts)
	res := mcpSessionCall(t, ctx, cs, "profile_visibility_set", map[string]any{"level": "public"})
	select {
	case sent := <-scopedWrite:
		if !sent || !res.IsError {
			t.Fatal("the fixture did not exercise a scoped write refused by the hub")
		}
	default:
		t.Fatal("the scoped grant did not reach the profile endpoint")
	}
	wire, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	audit, err := os.ReadFile(auditPath)
	if err != nil || len(audit) == 0 {
		t.Fatalf("missing MCP audit record: %v", err)
	}
	for label, data := range map[string][]byte{"model-visible tool result": wire, "gateway reply record": <-replies, "audit log": audit} {
		if bytes.Contains(data, []byte(scoped)) || bytes.Contains(data, []byte(pairing)) {
			t.Errorf("credential leaked to %s", label)
		}
	}
}

func TestMCPSocialNamedOwnerTools(t *testing.T) {
	ringDir(t)
	box := cloudboxfake.New(t)
	const owner = "owner@example.invalid"
	key := box.AddOwner(owner)
	box.SeedProfile(owner, social.Profile{ID: "self", Visibility: social.VisibilityPrivate})
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/secrets/profile-owner" {
			_ = json.NewEncoder(w).Encode(map[string]string{"value": key})
			return
		}
		box.Master.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(hub.Close)
	home := t.TempDir()
	configureMCPSocialFixture(t, home, hub.URL, owner, "")
	t.Setenv("BASHY_SECRETS_TOKEN", "fixture-vault")
	auditPath := filepath.Join(home, "audit.jsonl")
	t.Setenv("BASHY_AUDIT", auditPath)
	useMCPSocialFixtureCLI(t)
	opts, err := mcpOptions("priv", "default")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cs, _ := mcpFrontClient(t, opts)
	for _, tc := range []struct {
		tool string
		args map[string]any
		want string
	}{
		{"profile_visibility_set", map[string]any{"level": "members", "owner-secret": "profile-owner", "json": true}, "\"visibility\":\"members\""},
		{"profile_grant_list", map[string]any{"owner-secret": "profile-owner", "json": true}, "[]"},
	} {
		res := mcpSessionCall(t, ctx, cs, tc.tool, tc.args)
		got := mcpVerbDecode(t, res)
		if res.IsError || got.ExitCode != 0 || !strings.Contains(got.Stdout, tc.want) {
			t.Fatalf("%s failed against the unpaired owner fixture", tc.tool)
		}
		wire, err := json.Marshal(res)
		if err != nil || bytes.Contains(wire, []byte(key)) {
			t.Fatalf("%s result did not keep the credential private", tc.tool)
		}
	}
	audit, err := os.ReadFile(auditPath)
	if err != nil || len(audit) == 0 || bytes.Contains(audit, []byte(key)) {
		t.Fatal("missing MCP audit or leaked owner credential")
	}
}

func configureMCPSocialFixture(t *testing.T, home, hub, owner, pairing string) {
	t.Helper()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_FLEET_DIR", filepath.Join(home, "fleet"))
	t.Setenv("BASHY_CLOUDBOX_URL", hub)
	t.Setenv("BASHY_FLEET_TOKEN", "unrelated-shell-credential")
	// The caller is the owner: no agent name and no agent principal. The
	// suite clears the other agent signals (runAgentOSTests).
	t.Setenv("BASHY_AGENT", "")
	t.Setenv("BASHY_PRINCIPAL", "")
	t.Setenv("BASHY_API_KEY", "")
	dir := filepath.Join(home, "outpost")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	record, err := json.Marshal(map[string]any{"cloudbox": map[string]string{
		"portal_url": hub, "owner_email": owner, "token": pairing,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "agent.json"), record, 0o600); err != nil {
		t.Fatal(err)
	}
}

func useMCPSocialFixtureCLI(t *testing.T) {
	t.Helper()
	old := mcpVerbExec
	t.Cleanup(func() { mcpVerbExec = old })
	mcpVerbExec = func(ctx context.Context, argv []string, _, _ string) (string, string, int) {
		out := runMCPSocialFixtureCLI(ctx, argv[1:])
		return out.Stdout, out.Stderr, out.ExitCode
	}
}

func runMCPSocialFixtureCLI(ctx context.Context, argv []string) yokemcp.RunToolOutput {
	var out, stderr bytes.Buffer
	var exit int
	if argv[0] == "sphere" {
		child := exec.CommandContext(ctx, os.Args[0], append([]string{"-test.run=^TestMCPSocialSphereChild$", "--"}, argv[1:]...)...)
		child.Stdout, child.Stderr = &out, &stderr
		if err := child.Run(); err != nil {
			exit = 1
			if child.ProcessState != nil {
				exit = child.ProcessState.ExitCode()
			} else {
				fmt.Fprintln(&stderr, err)
			}
		}
	} else {
		cmd := cobraVerb(argv[0])
		cmd.SetOut(&out)
		cmd.SetErr(&stderr)
		cmd.SetArgs(argv[1:])
		if err := cmd.ExecuteContext(ctx); err != nil {
			fmt.Fprintln(&stderr, err)
			exit = fleet.ExitCode(err)
		}
	}
	return yokemcp.RunToolOutput{Stdout: out.String(), Stderr: stderr.String(), ExitCode: exit}
}

// Sphere attaches the daemon to process stdio, so this fixture uses a child.
func TestMCPSocialSphereChild(t *testing.T) {
	start := slices.Index(os.Args, "--")
	if start < 0 {
		return
	}
	cmd := sphere.NewSphereCmd()
	cmd.SetArgs(os.Args[start+1:])
	cmd.SetOut(os.Stdout)
	cmd.SetErr(os.Stderr)
	if err := cmd.ExecuteContext(t.Context()); err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func TestMCPRecipientCommandDispatch(t *testing.T) {
	ringDir(t)
	exec := fakeMCPVerb(t)
	for _, tc := range []struct {
		name string
		args map[string]any
		argv []string
	}{
		{"chat_recipient", map[string]any{"name": "@Known Contact"}, []string{"chat", "recipient", "--", "@Known Contact"}},
		{"chat_send", map[string]any{"name": "@Known Contact", "text": "--as is part of the message"}, []string{"chat", "send", "--", "@Known Contact", "--as is part of the message"}},
		{"member_invite", map[string]any{"email": "contact@example.invalid", "circle": "team"}, []string{"member", "invite", "--circle", "team", "--", "contact@example.invalid"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cs, _ := mcpFrontClient(t, mcpVerbOptions(t, "priv", tc.name))
			before := exec.Calls
			result := mcpSessionCall(t, ctx, cs, tc.name, tc.args)
			if got := mcpVerbDecode(t, result); got.ExitCode != 7 || exec.Calls != before+1 || !slices.Equal(exec.Argv[1:], tc.argv) {
				t.Fatalf("calls=%d argv=%v result=%v, want %v", exec.Calls-before, exec.Argv, result, tc.argv)
			}
		})
	}
}
