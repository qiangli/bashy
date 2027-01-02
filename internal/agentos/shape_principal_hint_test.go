package agentos

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qiangli/bash/shell"
	"github.com/qiangli/yoke/pkg/shape"
)

func TestShapePrincipalHintRoundTrip(t *testing.T) {
	t.Setenv("BASHY_PRINCIPAL", "")
	t.Setenv("USER", `Test Person's $(not-a-command)`)
	oldExec, oldActor := shapeCLIExecute, shapeAuthoredActor
	defer func() { shapeCLIExecute = oldExec; shapeAuthoredActor = oldActor }()
	ran := false
	shapeCLIExecute = func(context.Context, shapeCLIRequest) (any, error) { ran = true; return nil, nil }
	cmd := bashyShapeCmd()
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	cookiePath := filepath.Join(t.TempDir(), "cookie")
	if e := os.WriteFile(cookiePath, []byte("private-cookie-content-never-read"), 0600); e != nil {
		t.Fatal(e)
	}
	request := `Change "Hello" in C:\demo\index.html; $(do-not-run)`
	cmd.SetArgs([]string{"wish", "hello-world", request, "--from", `C:\Demo Folder\candidate`, "--cookie-file", cookiePath, "--json"})
	err := cmd.Execute()
	if err == nil || ran {
		t.Fatal("missing principal executed")
	}
	if strings.Contains(err.Error(), "private-cookie-content-never-read") {
		t.Fatal("cookie content exposed")
	}
	_, line, ok := strings.Cut(err.Error(), "run: ")
	if !ok {
		t.Fatal(err)
	}
	argv, e := shell.Fields(line, nil)
	if e != nil {
		t.Fatal(e)
	}
	if len(argv) < 3 || strings.Join(argv[:3], " ") != "bashy shape wish" {
		t.Fatalf("bad command %q", argv)
	}
	shapeAuthoredActor = func(string) (string, error) { return "unchanged-agent", nil }
	shapeCLIExecute = func(_ context.Context, r shapeCLIRequest) (any, error) {
		ran = true
		if r.User != `Test Person's $(not-a-command)` || r.Request != request || r.From != `C:\Demo Folder\candidate` || r.Actor != "unchanged-agent" || r.CookieFile != cookiePath {
			t.Fatalf("replay changed %+v", r)
		}
		return nil, nil
	}
	replay := bashyShapeCmd()
	replay.SetOut(&bytes.Buffer{})
	replay.SetArgs(argv[2:])
	if e := replay.Execute(); e != nil || !ran {
		t.Fatalf("replay: %v", e)
	}
}

func TestShapePrincipalHintDoesNotAuthorizeApprove(t *testing.T) {
	t.Setenv("BASHY_PRINCIPAL", "")
	t.Setenv("USER", "synthetic-person")
	oldExec, oldActor := shapeCLIExecute, shapeAuthoredActor
	defer func() { shapeCLIExecute = oldExec; shapeAuthoredActor = oldActor }()
	calls := 0
	shapeAuthoredActor = func(string) (string, error) { return "synthetic-agent", nil }
	shapeCLIExecute = func(_ context.Context, r shapeCLIRequest) (any, error) {
		calls++
		if r.Actor != "synthetic-agent" {
			t.Fatal("hint changed actor")
		}
		// Existing authority still sees the caller's principal, not the app owner's.
		return nil, (shape.Service{App: shape.App{Name: "hello-world"}}).AuthorizeApproval(shape.Caller{Principal: r.User, Actor: r.Actor}, "different-owner")
	}
	cmd := bashyShapeCmd()
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetArgs([]string{"approve", "hello-world", "candidate"})
	err := cmd.Execute()
	if err == nil || calls != 0 {
		t.Fatal("missing-user approve executed")
	}
	_, line, _ := strings.Cut(err.Error(), "run: ")
	argv, e := shell.Fields(line, nil)
	if e != nil {
		t.Fatal(e)
	}
	cmd = bashyShapeCmd()
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetArgs(argv[2:])
	if e := cmd.Execute(); !errors.Is(e, shape.ErrUnauthorized) || calls != 1 {
		t.Fatalf("authority changed: %v calls=%d", e, calls)
	}
}
