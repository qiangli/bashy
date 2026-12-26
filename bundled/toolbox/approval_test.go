package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Keep the real Bashy for the launcher, registry and other commands. Only
// approve goes to the test process, so the examples also run on older Bashy.
func fakeBashyApprove(t *testing.T) {
	t.Helper()
	bashy := os.Getenv("BASHY")
	if bashy == "" {
		bashy = "bashy"
	}
	bashy, err := exec.LookPath(bashy)
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	wrapper := filepath.Join(dir, "bashy")
	// secret joins approve in the fixture only for a test that asks for a
	// vault, so every other test keeps the real secret store's behaviour.
	if err := os.WriteFile(wrapper, []byte(`#!/bin/sh
if [ "$1" = approve ]; then
    shift
    exec "$TOOLBOX_TEST_EXE" -test.run='^TestBashyApproveFixture$' -- "$@"
fi
if [ "$1" = secret ] && [ -n "${TOOLBOX_FAKE_VAULT:-}" ]; then
    shift
    exec "$TOOLBOX_TEST_EXE" -test.run='^TestBashySecretFixture$' -- "$@"
fi
exec "$TOOLBOX_REAL_BASHY" "$@"
`), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TOOLBOX_TEST_EXE", exe)
	t.Setenv("TOOLBOX_REAL_BASHY", bashy)
	t.Setenv("TOOLBOX_FAKE_APPROVALS", dir)
	t.Setenv("BASHY", wrapper)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

type fakeNeed struct {
	Kind, Title, Key, Recommend string
	Refs, Risk, Options         []string
}

type fakeApproval struct {
	ID, State, Source string
	Need              *fakeNeed
}

func TestBashyApproveFixture(t *testing.T) {
	dir := os.Getenv("TOOLBOX_FAKE_APPROVALS")
	i := slices.Index(os.Args, "--")
	if dir == "" || i < 0 {
		return
	}
	if err := runFakeApprove(dir, os.Args[i+1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

func runFakeApprove(dir string, args []string) error {
	verb := args[0]
	switch verb {
	case "request":
		log, err := os.OpenFile(filepath.Join(dir, "requests"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(log, strings.Join(args, " "))
		if err := errors.Join(err, log.Close()); err != nil {
			return err
		}
		if os.Getenv("TOOLBOX_OLD_APPROVE") != "" && slices.Contains(args, "--kind") {
			return errors.New("unknown flag: --kind")
		}
		n := &fakeNeed{}
		flags := flag.NewFlagSet(verb, flag.ContinueOnError)
		flags.StringVar(&n.Kind, "kind", "", "")
		flags.StringVar(&n.Title, "title", "", "")
		flags.StringVar(&n.Key, "key", "", "")
		flags.StringVar(&n.Recommend, "recommend", "", "")
		for name, dst := range map[string]*[]string{"ref": &n.Refs, "risk": &n.Risk, "option": &n.Options} {
			flags.Func(name, "", func(value string) error {
				*dst = append(*dst, value)
				return nil
			})
		}
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if n.Kind != "approval" || n.Key == "" || flags.NArg() != 0 {
			return errors.New("fixture expected a typed approval without argv")
		}
		record := fakeApproval{ID: n.Key, State: "pending", Source: "needs", Need: n}
		if err := writeFakeApproval(dir, record); err != nil {
			return err
		}
		_, err = fmt.Fprintln(os.Stdout, record.ID)
		return err
	case "show", "allow", "deny":
		key := strings.TrimPrefix(args[1], "key:")
		data, err := os.ReadFile(filepath.Join(dir, key+".json"))
		if errors.Is(err, os.ErrNotExist) && verb == "show" {
			if os.Getenv("TOOLBOX_OLD_APPROVE") != "" {
				return fmt.Errorf("ask: no pending request matching %q (0 pending) — `bashy ask ls`", args[1])
			}
			return fmt.Errorf("ask: no needs request with key %q", key)
		}
		if err != nil {
			return err
		}
		if verb == "show" {
			_, err := os.Stdout.Write(data)
			return err
		}
		// The fake has no delegation. Like Bashy, it only lets the human
		// answer this typed request.
		if strings.TrimSpace(os.Getenv("BASHY_AGENT")) != "" {
			return errors.New("approve: only the human this request is for, or their delegate inside its scope, may answer it")
		}
		var record fakeApproval
		if err := json.Unmarshal(data, &record); err != nil {
			return err
		}
		record.State = verb
		return writeFakeApproval(dir, record)
	default:
		return fmt.Errorf("unexpected approve command %q", verb)
	}
}

func writeFakeApproval(dir string, record fakeApproval) error {
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, record.ID+".json"), data, 0600)
}

func checkApproval(t *testing.T, ctx context.Context, id, title string, refs, risk []string) {
	t.Helper()
	out, status := runFixture(t, ctx, "bashy", "approve", "show", id, "--json")
	var approval fakeApproval
	if err := json.Unmarshal(out, &approval); err != nil || status != 0 ||
		approval.State != "pending" || approval.Source != "needs" || approval.Need == nil {
		t.Fatalf("unexpected approval (exit %d): %v\n%s", status, err, out)
	}
	need := approval.Need
	if need.Kind != "approval" || need.Title != title || need.Recommend != "allow" ||
		!slices.Equal(need.Options, []string{"allow:Allow"}) ||
		!slices.Equal(need.Refs, refs) || !slices.Equal(need.Risk, risk) {
		t.Fatalf("unexpected typed request: %+v", need)
	}
}

func checkUnsupportedApproval(t *testing.T, ctx context.Context, args ...string) {
	t.Helper()
	t.Setenv("TOOLBOX_OLD_APPROVE", "1")
	out, err := exec.CommandContext(ctx, "./bin/toolbox", args...).CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 ||
		!strings.Contains(string(out), "Bashy built from commit 851b4c4f or later") {
		t.Fatalf("older Bashy: %v\n%s", err, out)
	}
	log, err := os.ReadFile(filepath.Join(os.Getenv("TOOLBOX_FAKE_APPROVALS"), "requests"))
	if err != nil || strings.Count(string(log), "\n") != 1 ||
		!strings.HasPrefix(string(log), "request --kind approval ") {
		t.Fatalf("expected only the typed request: %v\n%s", err, log)
	}
}
