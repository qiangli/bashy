package account_test

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/accounts"
	"github.com/qiangli/yoke/pkg/accounts/accountstest"
	"github.com/qiangli/yoke/pkg/secrets"
)

// A-1: account CLI paths never print an account's credential value.
func TestAccountPathsNeverPrintSecretValue(t *testing.T) {
	store := accounts.Open(filepath.Join(t.TempDir(), "accounts.json"))
	reg := accounts.NewRegistry()

	run := func(args ...string) (string, string, error) {
		t.Helper()
		var out, errOut bytes.Buffer
		cmd := accounts.NewAccountCmd(accounts.WithStore(store), accounts.WithRegistry(reg))
		cmd.SetOut(&out)
		cmd.SetErr(&errOut)
		cmd.SetArgs(args)
		err := cmd.Execute()
		accountstest.AssertNoSecret(t, out.String(), errOut.String(), err)
		return out.String(), errOut.String(), err
	}

	// Seed a resolved account referencing a secret handle (canary is never stored or echoed).
	seeded, err := store.Add(accounts.Account{
		Alias:             "fake-do",
		Category:          accounts.DigitalOcean,
		Provider:          "digitalocean",
		ProviderAccountID: "fake-do-1",
		Username:          "alice",
		Status:            accounts.Resolved,
		Connections: []accounts.Connection{{
			ID:            "main",
			CredentialRef: "secret:fake-do-token",
		}},
	})
	if err != nil {
		t.Fatalf("seed account: %v", err)
	}
	id := seeded.ID

	// Also verify account add never echoes a secret.
	if _, _, err := run("add", "fake-do-2", "--kind", "digitalocean", "--user", "bob", "--credential", "secret:fake-do-2-token", "--json"); err != nil {
		t.Fatalf("account add: %v", err)
	}

	// list, show, resolve --for must emit safe metadata and credential_ref only.
	for _, args := range [][]string{
		{"list", "--json"},
		{"show", id, "--json"},
		{"resolve", id, "--for", "list", "--json"},
	} {
		out, _, err := run(args...)
		if err != nil {
			t.Fatalf("account %v: %v", args, err)
		}
		accountstest.AssertNoSecret(t, out)
		if strings.Contains(args[0], "resolve") {
			var res struct {
				Selection accounts.Selection `json:"selection"`
			}
			if err := json.Unmarshal([]byte(out), &res); err != nil {
				t.Fatalf("decode resolve envelope: %v", err)
			}
			if res.Selection.CredentialRef != "secret:fake-do-token" {
				t.Fatalf("resolve credential_ref = %q, want secret:fake-do-token", res.Selection.CredentialRef)
			}
		}
	}

	// Materialize with a fake vault resolver stays in-process and never contaminates account records.
	m := accounts.Materializer{
		SecretGet: func(name string) (string, error) {
			return accountstest.CanarySecret, nil
		},
	}
	cred, err := m.Materialize(context.Background(), accounts.Selection{CredentialRef: "secret:fake-do-token"}, accounts.DigitalOcean)
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	if cred.Token != accountstest.CanarySecret {
		t.Fatalf("materialize did not return expected fake token in-process")
	}
	// Re-checking show confirms the store itself never captured the materialized value.
	showOut, _, err := run("show", id, "--json")
	if err != nil {
		t.Fatalf("account show after materialize: %v", err)
	}
	accountstest.AssertNoSecret(t, showOut)
}

// A-2: in an agent session, credential-shaped env vars are stripped and
// plaintext reveal verbs are refused.
func TestAgentSessionStripsEnvAndRefusesReveal(t *testing.T) {
	// ScrubAgentEnv fails closed even without a vault projection map.
	in := []string{
		"PATH=/usr/bin:/bin",
		"HOME=/tmp/fake-home",
		"DHNT_API_KEY=" + accountstest.CanarySecret,
		"DIGITALOCEAN_TOKEN=" + accountstest.CanarySecret,
		"CUSTOM_SECRET=" + accountstest.CanarySecret,
		"SAFE_VAR=hello",
	}
	scrubbed := secrets.ScrubAgentEnv(in)
	for _, entry := range scrubbed {
		if strings.Contains(entry, accountstest.CanarySecret) {
			t.Fatalf("ScrubAgentEnv leaked canary in %q", entry)
		}
	}
	if !slices.Contains(scrubbed, "SAFE_VAR=hello") {
		t.Fatalf("ScrubAgentEnv dropped non-secret variable: %v", scrubbed)
	}

	// CheckReveal refuses both agent callers (even if interactive=true) and non-interactive callers.
	for _, agentEnv := range [][]string{
		{"BASHY_PRINCIPAL=dhnt:agent/fake-agent", "PATH=/usr/bin:/bin"},
		{"BASHY_AGENT_ID=fake-agent", "PATH=/usr/bin:/bin"},
		{"BASHY_AGENT_BINDING=fake-binding", "PATH=/usr/bin:/bin"},
	} {
		if err := secrets.CheckReveal(agentEnv, true); err == nil {
			t.Fatalf("CheckReveal allowed agent caller %v with interactive=true", agentEnv)
		}
	}
	if err := secrets.CheckReveal(nil, false); err == nil {
		t.Fatal("CheckReveal allowed non-interactive caller")
	}
	if err := secrets.CheckReveal([]string{"PATH=/usr/bin:/bin"}, true); err != nil {
		t.Fatalf("CheckReveal refused interactive non-agent caller: %v", err)
	}
}
