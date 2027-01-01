package agentos

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/feed/gitstore"
	"github.com/qiangli/yoke/pkg/fleet/cloudboxfake"
	"github.com/qiangli/yoke/pkg/social"
	"github.com/qiangli/yoke/pkg/weave"
)

type circleStorageTransport func(*http.Request) (*http.Response, error)

func (f circleStorageTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestMCPCircleStorageRepairs(t *testing.T) {
	// The store runs the git bashy provisions, so the fixture does too. A
	// host with no git is a venue defect, not a reason to skip.
	if out, err := exec.Command(gitstore.Bin(), "--version").CombinedOutput(); err != nil {
		t.Fatalf("no usable git for the store (%s): %v\n%s", gitstore.Bin(), err, out)
	}
	ringDir(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("BASHY_HOME", home)
	t.Setenv("BASHY_FLEET_DIR", filepath.Join(home, "fleet"))
	// The owner: no agent name and no agent principal (see runAgentOSTests).
	t.Setenv("BASHY_AGENT", "")
	t.Setenv("BASHY_PRINCIPAL", "")
	const address = "https://github.com/fixture/example.git"
	const owner = "owner@example.invalid"
	repo := filepath.Join(t.TempDir(), "example.git")
	const missingAddress = "https://store.example.invalid/missing.git"
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command(gitstore.Bin(), args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "gitconfig"))
	t.Setenv("GIT_CONFIG_COUNT", "0")
	t.Setenv("BASHY_SECRETS_TOKEN", "vault-fixture")
	t.Setenv("BASHY_API_KEY", "")
	git("init", "--bare", "--initial-branch=main", repo)
	git("config", "--global", "url."+filepath.ToSlash(repo)+".insteadOf", address)
	git("config", "--global", "url."+filepath.ToSlash(filepath.Join(t.TempDir(), "missing.git"))+".insteadOf", missingAddress)
	box := cloudboxfake.New(t)
	t.Setenv("BASHY_CLOUDBOX_URL", box.URL())
	t.Setenv("BASHY_FLEET_TOKEN", box.AddOwner(owner))
	box.SeedProfile(owner, social.Profile{ID: "owner", Visibility: social.VisibilityMembers, Cards: map[string]social.Card{
		"team": {DisplayName: "Team", Links: []string{"https://example.invalid/about"}},
	}})

	created, protected := false, false
	transport := http.DefaultTransport
	http.DefaultTransport = circleStorageTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method == "GET" && r.URL.String() == box.URL()+"/api/v1/secrets/github-circle-fixture.example" && r.Header.Get("Authorization") == "Bearer vault-fixture" {
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"value":"provider-fixture"}`)), Request: r}, nil
		}
		if r.URL.Host != "api.github.com" {
			return transport.RoundTrip(r)
		}
		status, payload := 200, ""
		switch r.Method + " " + r.URL.Path {
		case "GET /repos/fixture/example":
			if created {
				payload = `{"visibility":"private"}`
			} else {
				status, payload = 404, `{}`
			}
		case "GET /user":
			payload = `{"login":"fixture"}`
		case "POST /user/repos":
			created = true
			status, payload = 201, `{"visibility":"private"}`
		case "GET /repos/fixture/example/collaborators":
			payload = `[{"login":"fixture"},{"login":"member"}]`
		case "GET /repos/fixture/example/rules/branches/main":
			payload = `[]`
			if protected {
				payload = `[{"type":"non_fast_forward"}]`
			}
		case "POST /repos/fixture/example/rulesets":
			protected = true
			status, payload = 201, `{}`
		default:
			return nil, fmt.Errorf("unexpected provider request %s %s", r.Method, r.URL.Path)
		}
		return &http.Response{
			StatusCode: status, Header: make(http.Header),
			Body: io.NopCloser(strings.NewReader(payload)), Request: r,
		}, nil
	})
	t.Cleanup(func() { http.DefaultTransport = transport })

	useMCPSocialFixtureCLI(t)
	ctx, cs, _ := mcpFrontClient(t, mcpVerbOptions(t, "priv", "all"))
	setArgs := map[string]any{"circle": "team", "address": address, "create": true, "json": true}
	got := mcpVerbDecode(t, mcpSessionCall(t, ctx, cs, "profile_storage_set", setArgs))
	if got.ExitCode != 0 || !created || !protected || !strings.Contains(got.Stdout, `"push_verified":true`) ||
		!strings.Contains(got.Stdout, "Every member of this circle can read every message kept here.") {
		t.Fatalf("MCP set = %+v", got)
	}
	adopt := runMCPSocialFixtureCLI(ctx, []string{"profile", "storage", "set", "team", "--address", address})
	if adopt.ExitCode != 0 || !strings.Contains(adopt.Stdout, "fixture, member") {
		t.Fatalf("CLI adopt = %+v", adopt)
	}
	verifyArgs := map[string]any{"circle": "team", "reader": "member", "json": true}
	verify := func() {
		t.Helper()
		want := runMCPSocialFixtureCLI(ctx, []string{"profile", "storage", "verify", "team", "--reader", "member", "--json"})
		got := mcpVerbDecode(t, mcpSessionCall(t, ctx, cs, "profile_storage_verify", verifyArgs))
		if want.ExitCode != 0 || !reflect.DeepEqual(got, want) || !strings.Contains(got.Stdout, `"share_list":"verified"`) {
			t.Fatalf("verify CLI = %+v, MCP = %+v", want, got)
		}
	}
	verify()

	for _, tc := range []struct {
		circle, reader, cause string
	}{
		{"empty", "", "hub-storage-not-configured"},
		{"team", "outside", "share list check failed"},
	} {
		res := runMCPSocialFixtureCLI(ctx, []string{"profile", "storage", "verify", tc.circle, "--reader", tc.reader})
		if res.ExitCode == 0 || !strings.Contains(res.Stderr, tc.cause) {
			t.Fatalf("verify failure = %+v, want %q", res, tc.cause)
		}
	}

	failedAddress := runMCPSocialFixtureCLI(ctx, []string{"profile", "storage", "verify", "--address", missingAddress})
	if failedAddress.ExitCode == 0 || !strings.Contains(failedAddress.Stderr, "address check failed") {
		t.Fatalf("address failure = %+v", failedAddress)
	}

	hook := filepath.Join(repo, "hooks", "pre-receive")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	verifyWrite := []string{"profile", "storage", "verify", "team", "--write"}
	failure := runMCPSocialFixtureCLI(ctx, verifyWrite)
	if failure.ExitCode == 0 || !strings.Contains(failure.Stderr, "credential check failed") ||
		!strings.Contains(failure.Stderr, "bashy profile storage verify") {
		t.Fatalf("write failure = %+v", failure)
	}
	if err := os.Remove(hook); err != nil {
		t.Fatal(err)
	}
	if repaired := runMCPSocialFixtureCLI(ctx, verifyWrite); repaired.ExitCode != 0 {
		t.Fatalf("write after repair = %+v", repaired)
	}
}

func TestInboxStorageWarningKeepsLocalMail(t *testing.T) {
	isolateUnifiedInbox(t)
	t.Setenv("BASHY_HOME", t.TempDir())
	t.Setenv("BASHY_MAILBOX_DIR", t.TempDir())
	missing := filepath.Join(t.TempDir(), "missing.git")
	// A failed pull from this account's own circle is an actionable warning.
	box := cloudboxfake.New(t)
	const owner = "owner@example.invalid"
	t.Setenv("BASHY_CLOUDBOX_URL", box.URL())
	t.Setenv("BASHY_FLEET_TOKEN", box.AddOwner(owner))
	t.Setenv(social.StorageTestOverride, "1")
	box.SeedProfile(owner, social.Profile{ID: "owner", Visibility: social.VisibilityMembers, Cards: map[string]social.Card{
		"team": {Links: []string{missing + "#bashy-circle-storage=team"}},
	}})
	deliverSessionMail = weave.DeliverRemoteMail
	if err := bus.PostMessage(bus.Post{From: "human", To: inboxTestReader, Body: "retained local mail"}); err != nil {
		t.Fatal(err)
	}
	out, stderr, err := runInboxCmd(t, "--as", inboxTestReader)
	if err != nil || !strings.Contains(out, "retained local mail") {
		t.Fatalf("inbox = %q, %v", out, err)
	}
	if !strings.Contains(stderr, "hub-storage-unreachable") || !strings.Contains(stderr, "bashy profile storage verify --address") {
		t.Fatalf("storage warning = %q", stderr)
	}
}
