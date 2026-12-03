package main

// The sign-in tests next door prove what a token does: it is stored, it is
// refreshed, it is revoked. This file proves what it does not do. One probe
// drives a whole sign-in life — attach, sign in, grant, call, refresh, remove
// — keeping every surface a person or an agent can read, and fails if any
// issued access or refresh token value appears in a single one of them.
//
// Two self-checks keep it from passing for free: the needles must be the exact
// values the authorization server issued and the stored set holds, and the same
// byte search must find them in the vault, which is the one place they belong.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// --- the surfaces ----------------------------------------------------------

// A surface is one thing that can be read back: a stream, a log, a file under
// HOME, or the output of a command that renders a record.
type surface struct {
	what string
	data []byte
}

// leakProbe is the signin harness with everything written kept, rather than
// only inspected. Both of bashy's audit layers are turned on: the compliance
// trail (BASHY_AUDIT, one chained record per dispatched command, which carries
// resolved argv) and the engine's raw event log (BASHY_AUDIT_LOG, one event per
// simple command, builtins included). An argument is where a credential leaks
// into a log, and those two are where an argument lands.
type leakProbe struct {
	*signinHarness
	stdout, stderr bytes.Buffer
	audit, engine  string // the two audit logs, outside HOME so they are read by name
	approvals      string
}

func newLeakProbe(t *testing.T) *leakProbe {
	h := newSigninHarness(t)
	// A whole life plus a sweep of every surface runs more commands than one
	// round trip, so it needs more than the shared one-minute budget. Nothing
	// else about the harness changes.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	t.Cleanup(cancel)
	h.ctx = ctx

	logs := t.TempDir()
	p := &leakProbe{
		signinHarness: h,
		audit:         filepath.Join(logs, "audit.jsonl"),
		engine:        filepath.Join(logs, "engine-audit.jsonl"),
		approvals:     os.Getenv("TOOLBOX_FAKE_APPROVALS"),
	}
	t.Setenv("BASHY_AUDIT", p.audit)
	t.Setenv("BASHY_AUDIT_LOG", p.engine)
	return p
}

// run executes the toolbox and keeps the two streams apart, so a leak is named
// by the stream it reached. The harness transcript is fed as well, so nothing
// the shared check looks at goes missing.
func (p *leakProbe) run(args ...string) ([]byte, int) {
	p.t.Helper()
	cmd := exec.CommandContext(p.ctx, "./bin/toolbox", args...)
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	status := 0
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			p.t.Fatalf("toolbox %v: %v\n%s", args, err, errs.String())
		}
		status = exit.ExitCode()
	}
	p.stdout.Write(out.Bytes())
	p.stderr.Write(errs.Bytes())
	p.log.add(out.Bytes())
	p.log.add(errs.Bytes())
	return out.Bytes(), status
}

func (p *leakProbe) must(args ...string) []byte {
	p.t.Helper()
	out, status := p.run(args...)
	if status != 0 {
		p.t.Fatalf("toolbox %v exited %d\n%s", args, status, out)
	}
	return out
}

// signin plays the person's browser through the shared harness, then keeps that
// run's two streams apart too.
func (p *leakProbe) signin(args ...string) (map[string]any, int) {
	p.t.Helper()
	fields, _, status := p.signinHarness.signin(args...)
	p.stdout.Write(p.lastStdout)
	p.stderr.Write(p.lastStderr)
	return fields, status
}

// bashy runs a bashy verb and keeps whatever it wrote, success or not: a
// refusal's message is a surface too, and after a removal there is no record
// left to read, which is itself the answer.
func (p *leakProbe) bashy(args ...string) []byte {
	p.t.Helper()
	out, _ := exec.CommandContext(p.ctx, "bashy", args...).CombinedOutput()
	return out
}

// written is every surface the flow leaves behind unasked: the two streams,
// both audit logs, everything under HOME (the registry, the toolbox record, the
// approvals, every cache bashy writes) and the approval store beside it. The
// vault is left out on purpose — it is the one place a token belongs, and
// findable checks it separately.
func (p *leakProbe) written() []surface {
	p.t.Helper()
	all := []surface{{"stdout", p.stdout.Bytes()}, {"stderr", p.stderr.Bytes()}}
	for _, log := range []struct{ what, path string }{
		{"the compliance audit log", p.audit},
		{"the engine audit log", p.engine},
	} {
		data, err := os.ReadFile(log.path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			p.t.Fatalf("reading %s: %v", log.what, err)
		}
		all = append(all, surface{log.what, data})
	}
	all = append(all, p.walk("HOME", os.Getenv("HOME"))...)
	all = append(all, p.walk("the approval store", p.approvals)...)
	return all
}

// walk reads every regular file under a root as its own surface, so a failure
// names the file a token was written to. A file this test cannot read would be
// a hole in the sweep rather than a pass: the tree belongs to the test's own
// user, so it reports one instead of skipping it.
func (p *leakProbe) walk(what, root string) []surface {
	p.t.Helper()
	var all []surface
	var unread []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		switch {
		case errors.Is(err, os.ErrNotExist):
			return nil // it went away between the listing and the read
		case err != nil:
			unread = append(unread, path)
			return nil
		case !entry.Type().IsRegular():
			// A directory, symlink, socket or device holds no value of its own.
			return nil
		}
		data, readErr := os.ReadFile(path)
		if errors.Is(readErr, os.ErrNotExist) {
			return nil
		}
		if readErr != nil {
			unread = append(unread, path)
			return nil
		}
		all = append(all, surface{what + ":" + strings.TrimPrefix(path, root), data})
		return nil
	})
	if err != nil {
		p.t.Fatalf("walking %s: %v", what, err)
	}
	if len(unread) != 0 {
		p.t.Fatalf("the sweep of %s could not read %v, so it proves nothing about them", what, unread)
	}
	return all
}

// rendered is what an agent asking the host reads back: the toolbox's own
// record of the attachment, the registered command's record (the one every
// agent on the host can list), and the compliance trail as `bashy inspect audit
// export` hands it over as evidence.
func (p *leakProbe) rendered(name string) []surface {
	p.t.Helper()
	record, _ := p.run("list", "--json")
	return []surface{
		{"the toolbox record (toolbox list --json)", record},
		{"the registered command's record (bashy commands show)", p.bashy("commands", "show", name, "--json")},
		{"the exported audit trail (bashy inspect audit export)", p.bashy("inspect", "audit", "export")},
	}
}

// --- the checks ------------------------------------------------------------

// issued is every token value the authorization server has handed out so far:
// the needles. A revoked one stays a needle — a dead token in a log is still a
// token in a log.
func (p *leakProbe) issued() []string {
	p.t.Helper()
	var tokens []string
	p.auth.read(func(f *fakeAuthServer) { tokens = slices.Clone(f.issued) })
	return tokens
}

// clean is the assertion: no issued token value appears in any surface. It
// refuses to run with fewer needles than the stage should have produced, so a
// flow that quietly took no token cannot pass by having nothing to look for.
func (p *leakProbe) clean(stage string, want int, groups ...[]surface) {
	p.t.Helper()
	tokens := p.issued()
	if len(tokens) < want {
		p.t.Fatalf("%s: the authorization server issued %d tokens, want at least %d to look for",
			stage, len(tokens), want)
	}
	for _, group := range groups {
		for _, s := range group {
			for _, token := range tokens {
				if bytes.Contains(s.data, []byte(token)) {
					p.t.Fatalf("%s: the token %q reached %s", stage, token, s.what)
				}
			}
		}
	}
}

// findable is the positive control. The live token set does live in the vault,
// its values are ones the server issued, and the same byte search clean uses
// must find them there. Without this, "no token anywhere" could only mean the
// needles were never real.
func (p *leakProbe) findable(stage, name string) {
	p.t.Helper()
	stored, err := os.ReadFile(vaultPath(p.vault, oauthSecretNameForTest(name)))
	if err != nil {
		p.t.Fatalf("%s: the sign-in is not in the vault: %v", stage, err)
	}
	set := p.tokenSet(name)
	issued := p.issued()
	for _, key := range []string{"access_token", "refresh_token"} {
		value, ok := set[key].(string)
		if !ok || value == "" {
			p.t.Fatalf("%s: the stored set holds no %s: %v", stage, key, set)
		}
		if !bytes.Contains(stored, []byte(value)) {
			p.t.Fatalf("%s: the search cannot find the %s where it does live", stage, key)
		}
		if !slices.Contains(issued, value) {
			p.t.Fatalf("%s: the stored %s is not one the authorization server issued, "+
				"so the sweep is looking for the wrong values", stage, key)
		}
	}
}

// auditing is the other positive control: the compliance trail recorded this
// flow. An audit log nothing ever wrote to would make the audit half of this
// test vacuous.
func (p *leakProbe) auditing() {
	p.t.Helper()
	data, err := os.ReadFile(p.audit)
	if err != nil {
		p.t.Fatalf("the compliance audit wrote no log at %s: %v", p.audit, err)
	}
	if !bytes.Contains(data, []byte(`"action":"exec"`)) {
		p.t.Fatalf("the compliance audit recorded no dispatched command, so the sweep of it "+
			"proves nothing: %q", data[:min(len(data), 400)])
	}
}

// --- the test --------------------------------------------------------------

// TestNoTokenReachesAReadableSurface is the absence half of the sign-in
// acceptance: stdout, stderr, the audit record and the toolbox record are
// captured across sign-in, call, refresh and rm, and no access or refresh token
// value may appear in any of them.
func TestNoTokenReachesAReadableSurface(t *testing.T) {
	p := newLeakProbe(t)
	const name = "leak-probe"
	endpoint := p.app.base + "/mcp"

	// Attach. The first sign-in only raises the approval, and takes no token.
	p.must("add", endpoint, "--name", name, "--json")
	pending, status := p.signin("signin", name, "--scope", "tools.read", "--no-browser", "--json")
	if status != 6 || pending["approval"] == nil {
		t.Fatalf("signin without an approval exited %d: %v", status, pending)
	}
	decideApproval(t, p.ctx, "allow", pending["approval"].(string))

	// Sign in for real: one token pair exists from here on.
	fields, status := p.signin("signin", name, "--scope", "tools.read", "--no-browser", "--json")
	if status != 0 || fields["signed_in"] != true {
		t.Fatalf("signin exited %d: %v", status, fields)
	}
	p.findable("after the sign-in", name)
	p.clean("after the sign-in", 2, p.written())

	// Grant, which is where the approval records what this tool may do.
	var grant map[string]any
	out, status := p.run("grant", name, "--json")
	if err := json.Unmarshal(out, &grant); err != nil || status != 6 || grant["approval"] == nil {
		t.Fatalf("grant expected an approval and exit 6, got %d: %v\n%s", status, err, out)
	}
	decideApproval(t, p.ctx, "allow", grant["approval"].(string))
	p.must("grant", name, "--json")

	// A call carries the access token to the app server, and nowhere else.
	if out, status := p.run("call", name, "step", "--json"); status != 0 {
		t.Fatalf("call exited %d\n%s", status, out)
	}
	if seen := p.app.tokens(); len(seen) == 0 || seen[len(seen)-1] != p.tokenSet(name)["access_token"] {
		t.Fatalf("the app server saw %v, want the stored access token", seen)
	}
	p.clean("after the call", 2, p.written())

	// Expire the stored set so the next call refreshes: a second pair is
	// minted, and the first pair stays a needle.
	p.rewriteTokenSet(name, func(set map[string]any) {
		set["expires_at"] = time.Now().Add(-time.Minute).Unix()
	})
	if out, status := p.run("call", name, "step", "--json"); status != 0 {
		t.Fatalf("call after a refresh exited %d\n%s", status, out)
	}
	p.auth.read(func(f *fakeAuthServer) {
		if f.refreshes != 1 {
			t.Fatalf("expected one refresh, got %d", f.refreshes)
		}
	})
	p.findable("after the refresh", name)
	p.clean("after the refresh", 4, p.written(), p.rendered(name))

	// Removal revokes both tokens and deletes the vault entry. Everything that
	// was ever issued is still searched for.
	var removed map[string]any
	if err := json.Unmarshal(p.must("rm", name, "--json"), &removed); err != nil {
		t.Fatal(err)
	}
	if removed["removed"] != true || removed["revoked"] != true {
		t.Fatalf("rm: %v", removed)
	}
	if _, err := os.Stat(vaultPath(p.vault, oauthSecretNameForTest(name))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rm left the token set behind: %v", err)
	}
	p.auditing()
	p.clean("after the removal", 4, p.written(), p.rendered(name))
}
