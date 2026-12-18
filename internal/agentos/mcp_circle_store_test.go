package agentos

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/yoke/pkg/fleet/cloudboxfake"
	"github.com/qiangli/yoke/pkg/social"
)

func TestMemberCircleStoreHelpReachesYoke(t *testing.T) {
	ringDir(t)
	out, err := runFleetVerb(t, "member", "store", "--help")
	if err != nil {
		t.Fatalf("member store --help: %v\n%s", err, out)
	}
	for _, want := range []string{"Set, show, verify or unlink a circle's backing store", "set", "show", "verify"} {
		if !strings.Contains(out, want) {
			t.Errorf("member store --help missing %q:\n%s", want, out)
		}
	}
	setHelp, err := runFleetVerb(t, "member", "store", "set", "--help")
	if err != nil {
		t.Fatalf("member store set --help: %v\n%s", err, setHelp)
	}
	for _, want := range []string{"--kind", "--address", "--owner-secret"} {
		if !strings.Contains(setHelp, want) {
			t.Errorf("member store set --help missing %q:\n%s", want, setHelp)
		}
	}
	schemas := cobraSchemas("member")
	for _, path := range []string{"member store", "member store set", "member store show", "member store verify"} {
		if _, ok := schemas[path]; !ok {
			t.Errorf("member schema missing %q", path)
		}
	}
}

func TestMCPCircleStoreDefaultProfileAndSchemas(t *testing.T) {
	ringDir(t)
	opts := mcpVerbOptions(t, "", "default")
	definitions, err := mcpToolDefinitions(opts)
	if err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]*mcpsdk.Tool, len(definitions))
	for _, def := range definitions {
		byName[def.Name] = def
	}

	requiredNames := func(schema map[string]any) []string {
		var out []string
		switch req := schema["required"].(type) {
		case []string:
			out = slices.Clone(req)
		case []any:
			for _, v := range req {
				if s, ok := v.(string); ok {
					out = append(out, s)
				}
			}
		}
		slices.Sort(out)
		return out
	}

	metaEffects := func(def *mcpsdk.Tool) []string {
		raw, _ := json.Marshal(def)
		var wire struct {
			Meta struct {
				Effects []string `json:"bashy.effects"`
			} `json:"_meta"`
		}
		if err := json.Unmarshal(raw, &wire); err != nil {
			t.Fatal(err)
		}
		return wire.Meta.Effects
	}

	wantStorageWriteEffects := metaEffects(byName["profile_storage_set"])
	wantReadEffects := metaEffects(byName["profile_show"])

	for _, tc := range []struct {
		name      string
		required  []string
		wantProps []string
		banProps  []string
		effects   []string
	}{
		{
			name:      "circle_store_set",
			required:  []string{"circle"},
			wantProps: []string{"circle", "kind", "address", "owner_secret"},
			banProps:  []string{"token", "master", "owner-secret", "args"},
			effects:   wantStorageWriteEffects,
		},
		{
			name:      "circle_store_show",
			required:  nil,
			wantProps: []string{"circle"},
			banProps:  []string{"token", "master", "owner_secret", "owner-secret", "args"},
			effects:   wantReadEffects,
		},
		{
			name:      "circle_store_verify",
			required:  []string{"circle"},
			wantProps: []string{"circle"},
			banProps:  []string{"token", "master", "owner_secret", "owner-secret", "args"},
			effects:   wantStorageWriteEffects,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !isSocialMCPTool(tc.name) {
				t.Errorf("isSocialMCPTool(%q) = false, want true", tc.name)
			}
			def := byName[tc.name]
			if def == nil {
				t.Fatalf("%s missing from default MCP profile", tc.name)
			}
			schema, _ := def.InputSchema.(map[string]any)
			if schema["additionalProperties"] != false {
				t.Fatalf("%s schema additionalProperties = %v, want false", tc.name, schema["additionalProperties"])
			}
			props, _ := schema["properties"].(map[string]any)
			for _, prop := range tc.wantProps {
				if _, ok := props[prop]; !ok {
					t.Errorf("%s missing schema property %q (got %v)", tc.name, prop, props)
				}
			}
			for _, prop := range tc.banProps {
				if _, ok := props[prop]; ok {
					t.Errorf("%s unexpectedly exposes property %q", tc.name, prop)
				}
			}
			if gotReq := requiredNames(schema); !slices.Equal(gotReq, tc.required) {
				t.Errorf("%s required = %v, want %v", tc.name, gotReq, tc.required)
			}
			if gotEff := metaEffects(def); !slices.Equal(gotEff, tc.effects) {
				t.Errorf("%s effects = %v, want %v", tc.name, gotEff, tc.effects)
			}
		})
	}
}

func TestMCPCircleStoreArgvAndOwnerSecret(t *testing.T) {
	ringDir(t)
	exec := fakeMCPVerb(t)
	ctx, cs, _ := mcpFrontClient(t, mcpVerbOptions(t, "priv", "default"))

	for _, tc := range []struct {
		label string
		tool  string
		args  map[string]any
		argv  []string
	}{
		{
			label: "set with owner_secret",
			tool:  "circle_store_set",
			args: map[string]any{
				"circle":       "team",
				"kind":         "git",
				"address":      "https://github.com/fixture/example.git",
				"owner_secret": "owner-cred",
			},
			argv: []string{"member", "store", "set", "--address", "https://github.com/fixture/example.git", "--kind", "git", "--owner-secret", "owner-cred", "--", "team"},
		},
		{
			label: "set drive kind",
			tool:  "circle_store_set",
			args: map[string]any{
				"circle":  "family",
				"kind":    "drive",
				"address": "rclone:fixture:circle-family",
			},
			argv: []string{"member", "store", "set", "--address", "rclone:fixture:circle-family", "--kind", "drive", "--", "family"},
		},
		{
			label: "show all circles",
			tool:  "circle_store_show",
			args:  map[string]any{},
			argv:  []string{"member", "store", "show", "--"},
		},
		{
			label: "show single circle json",
			tool:  "circle_store_show",
			args:  map[string]any{"circle": "team", "json": true},
			argv:  []string{"member", "store", "show", "--json", "--", "team"},
		},
		{
			label: "verify circle",
			tool:  "circle_store_verify",
			args:  map[string]any{"circle": "team"},
			argv:  []string{"member", "store", "verify", "--", "team"},
		},
	} {
		t.Run(tc.label, func(t *testing.T) {
			before := exec.Calls
			res := mcpSessionCall(t, ctx, cs, tc.tool, tc.args)
			got := mcpVerbDecode(t, res)
			var gotArgv []string
			if len(exec.Argv) > 1 {
				gotArgv = exec.Argv[1:]
			}
			if got.ExitCode != 7 || exec.Calls != before+1 || !slices.Equal(gotArgv, tc.argv) {
				t.Fatalf("calls=%d argv=%v, want %v", exec.Calls-before, gotArgv, tc.argv)
			}
			for _, arg := range gotArgv {
				if arg == "--token" || strings.HasPrefix(arg, "--token=") || arg == "--owner_secret" || strings.HasPrefix(arg, "--owner_secret=") {
					t.Fatalf("forbidden flag %q in argv %v", arg, gotArgv)
				}
			}
		})
	}

	before := exec.Calls
	_, err := cs.CallTool(ctx, &mcpsdk.CallToolParams{
		Name:      "circle_store_set",
		Arguments: map[string]any{"circle": "team", "token": "raw-secret-token"},
	})
	if err == nil && exec.Calls != before {
		t.Fatalf("token argument was accepted and reached runner: calls=%d", exec.Calls-before)
	}
	if exec.Calls != before {
		t.Fatalf("runner invoked with disallowed token argument: argv=%v", exec.Argv[1:])
	}
}

func TestMCPCircleStoreRefusalAndReadParity(t *testing.T) {
	ringDir(t)
	box := cloudboxfake.New(t)
	const owner = "owner@example.invalid"
	ownerKey := box.AddOwner(owner)
	pairing := box.PairHost(t, ownerKey, "fixture-desk")
	const storeAddr = "https://store.example.invalid/configured.git"
	box.SeedProfile(owner, social.Profile{
		ID:         "self",
		Visibility: social.VisibilityMembers,
		Cards: map[string]social.Card{
			"configured": {DisplayName: "Configured", Links: []string{storeAddr + "#bashy-circle-storage=configured"}},
			"team":       {DisplayName: "Team"},
		},
	})
	var secretFetched bool
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/secrets/circle-owner" {
			secretFetched = true
			_ = json.NewEncoder(w).Encode(map[string]string{"value": ownerKey})
			return
		}
		box.Master.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(hub.Close)

	home := t.TempDir()
	configureMCPSocialFixture(t, home, hub.URL, owner, pairing)
	t.Setenv("BASHY_SECRETS_TOKEN", "fixture-vault")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "gitconfig"))
	t.Setenv("GIT_CONFIG_KEY_0", "url."+filepath.ToSlash(filepath.Join(t.TempDir(), "missing.git"))+".insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://store.example.invalid/missing.git")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	auditPath := filepath.Join(home, "audit.jsonl")
	t.Setenv("BASHY_AUDIT", auditPath)
	useMCPSocialFixtureCLI(t)

	// Read parity in the unprivileged default profile (no --allow priv needed for show).
	readCtx, readCS, _ := mcpFrontClient(t, mcpVerbOptions(t, "", "default"))
	for _, tc := range []struct {
		label string
		args  map[string]any
		argv  []string
		want  string
	}{
		{
			label: "show all",
			args:  map[string]any{"json": true},
			argv:  []string{"member", "store", "show", "--json"},
			want:  storeAddr,
		},
		{
			label: "show configured circle",
			args:  map[string]any{"circle": "configured", "json": true},
			argv:  []string{"member", "store", "show", "--json", "configured"},
			want:  `"kind":"git"`,
		},
	} {
		t.Run(tc.label, func(t *testing.T) {
			want := runMCPSocialFixtureCLI(readCtx, tc.argv)
			got := mcpVerbDecode(t, mcpSessionCall(t, readCtx, readCS, "circle_store_show", tc.args))
			if want.ExitCode != 0 || !reflect.DeepEqual(got, want) || !strings.Contains(got.Stdout, tc.want) {
				t.Fatalf("MCP = %+v, CLI = %+v", got, want)
			}
		})
	}

	// Refusal text passes through verbatim for set, show, and verify, and owner_secret never leaks.
	opts, err := mcpOptions("priv", "default")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cs, _ := mcpFrontClient(t, opts)
	for _, tc := range []struct {
		label string
		tool  string
		args  map[string]any
		argv  []string
		want  string
	}{
		{
			label: "dhnt refused",
			tool:  "circle_store_set",
			args:  map[string]any{"circle": "team", "kind": "dhnt", "owner_secret": "circle-owner"},
			argv:  []string{"member", "store", "set", "--kind", "dhnt", "--owner-secret", "circle-owner", "--", "team"},
			want:  `store kind "dhnt" is not built yet`,
		},
		{
			label: "public circle refused",
			tool:  "circle_store_set",
			args:  map[string]any{"circle": "public", "kind": "git", "address": "https://github.com/fixture/example.git"},
			argv:  []string{"member", "store", "set", "--address", "https://github.com/fixture/example.git", "--kind", "git", "--", "public"},
			want:  `circle "public" is public and cannot have a private backing store`,
		},
		{
			label: "show missing store refused",
			tool:  "circle_store_show",
			args:  map[string]any{"circle": "team"},
			argv:  []string{"member", "store", "show", "--", "team"},
			want:  `circle "team" has no backing store configured; use bashy member store set 'team' --kind git --address HTTPS_URL`,
		},
		{
			label: "verify missing store refused",
			tool:  "circle_store_verify",
			args:  map[string]any{"circle": "team"},
			argv:  []string{"member", "store", "verify", "--", "team"},
			want:  `circle "team" has no backing store configured; use bashy member store set 'team' --kind git --address HTTPS_URL`,
		},
	} {
		t.Run(tc.label, func(t *testing.T) {
			want := runMCPSocialFixtureCLI(ctx, tc.argv)
			res := mcpSessionCall(t, ctx, cs, tc.tool, tc.args)
			got := mcpVerbDecode(t, res)
			if !res.IsError || got.ExitCode == 0 || !reflect.DeepEqual(got, want) || !strings.Contains(got.Stderr, tc.want) {
				t.Fatalf("MCP = %+v (isError=%v), CLI = %+v, want %q", got, res.IsError, want, tc.want)
			}
			wire, err := json.Marshal(res)
			if err != nil || bytes.Contains(wire, []byte(ownerKey)) {
				t.Fatalf("%s leaked owner credential on wire", tc.tool)
			}
		})
	}

	// Named owner_secret resolves inside `member store set` and never leaks to wire or audit.
	res := mcpSessionCall(t, ctx, cs, "circle_store_set", map[string]any{
		"circle":       "team",
		"kind":         "git",
		"address":      "https://store.example.invalid/missing.git",
		"owner_secret": "circle-owner",
	})
	if !res.IsError || !secretFetched {
		t.Fatalf("expected missing-repo refusal after resolving owner_secret (secretFetched=%v), got %+v", secretFetched, res)
	}
	wire, err := json.Marshal(res)
	if err != nil || bytes.Contains(wire, []byte(ownerKey)) {
		t.Fatalf("circle_store_set leaked owner credential on wire")
	}
	audit, err := os.ReadFile(auditPath)
	if err != nil || len(audit) == 0 || bytes.Contains(audit, []byte(ownerKey)) {
		t.Fatalf("missing MCP audit or leaked owner credential: err=%v", err)
	}
}
