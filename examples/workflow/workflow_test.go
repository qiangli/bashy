// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

// Tests for the workflow Bash# command: every starter is valid YAML with the
// fields an agent needs, names only roles that its links declare, and the
// owner's copy is created once and then preferred.
package workflow

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

var starters = []string{"group-shaping", "meeting", "hand-off", "share-and-shape", "auto-issue-resolution", "video-production"}

var (
	buildOnce sync.Once
	buildBin  string
	buildErr  error
)

func moduleRoot(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	dir := filepath.Dir(file)
	for {
		if _, err := os.Stat(filepath.Join(dir, "cmd", "bashy")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("bashy repository root (cmd/bashy) not found above test file")
		}
		dir = parent
	}
}

// bashyBin is WORKFLOW_TEST_BASHY when set (an already built candidate), else
// a build of ./cmd/bashy.
func bashyBin(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture paths")
	}
	if bin := os.Getenv("WORKFLOW_TEST_BASHY"); bin != "" {
		return bin
	}
	buildOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		dir, err := os.MkdirTemp("", "workflow-*")
		if err != nil {
			buildErr = err
			return
		}
		bin := filepath.Join(dir, "bashy")
		cmd := exec.CommandContext(ctx, "go", "build", "-o", bin, "./cmd/bashy")
		cmd.Dir = moduleRoot(t)
		if out, err := cmd.CombinedOutput(); err != nil {
			buildErr = &buildError{err, string(out)}
			return
		}
		buildBin = bin
	})
	if buildErr != nil {
		t.Fatalf("build ./cmd/bashy: %v", buildErr)
	}
	return buildBin
}

type buildError struct {
	err error
	out string
}

func (e *buildError) Error() string { return e.err.Error() + "\n" + e.out }

func run(t *testing.T, home string, args ...string) (string, int) {
	t.Helper()
	script := filepath.Join(moduleRoot(t), "examples", "workflow", "workflow.bsh")
	cmd := exec.Command(bashyBin(t), append([]string{"--bashsharp", script}, args...)...)
	cmd.Env = append(os.Environ(), "BASHY_HOME="+home, "BASHY_HINTS=off")
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return string(out), code
}

type workflowDef struct {
	Name     string `yaml:"name"`
	Summary  string `yaml:"summary"`
	Minimum  string `yaml:"minimum"`
	Timebox  string `yaml:"timebox"`
	Overdue  string `yaml:"overdue"`
	Contacts []struct {
		Name        string   `yaml:"name"`
		Route       string   `yaml:"route"`
		Credentials []string `yaml:"credentials"`
		Holder      string   `yaml:"holder"`
	} `yaml:"contacts"`
	ProvenBy []string          `yaml:"proven_by"`
	Roles    map[string]string `yaml:"roles"`
	Links    []struct {
		Role  string `yaml:"role"`
		Agent string `yaml:"agent"`
	} `yaml:"links"`
	Steps []struct {
		ID       string `yaml:"id"`
		Actor    string `yaml:"actor"`
		Via      string `yaml:"via"`
		Does     string `yaml:"does"`
		Expect   string `yaml:"expect"`
		Escalate string `yaml:"escalate"`
		Contact  string `yaml:"contact"`
	} `yaml:"steps"`
}

func TestStartersAreCompleteRecipes(t *testing.T) {
	home := t.TempDir()
	out, code := run(t, home, "list")
	if code != 0 || strings.Fields(out) == nil {
		t.Fatalf("list: exit %d: %s", code, out)
	}
	for _, name := range starters {
		if !strings.Contains(out, name) {
			t.Errorf("list misses %s:\n%s", name, out)
		}
		text, code := run(t, home, "show", name)
		if code != 0 {
			t.Fatalf("show %s: exit %d: %s", name, code, text)
		}
		var w workflowDef
		if err := yaml.Unmarshal([]byte(text), &w); err != nil {
			t.Fatalf("%s is not valid YAML: %v\n%s", name, err, text)
		}
		if w.Timebox == "" || !strings.Contains(w.Overdue, "escalate") {
			t.Errorf("%s: every workflow must be time-bounded with an overdue escalation: timebox %q overdue %q", name, w.Timebox, w.Overdue)
		}
		contacts := map[string]bool{}
		for _, c := range w.Contacts {
			if c.Name == "" || c.Route == "" {
				t.Errorf("%s: contact needs a name and a route (holder defaults to the admin, else the owner): %+v", name, c)
			}
			for _, cred := range c.Credentials {
				if !strings.Contains(cred, "secret name") {
					t.Errorf("%s contact %s: credentials are secret names only, got %q", name, c.Name, cred)
				}
			}
			contacts[c.Name] = true
		}
		for _, st := range w.Steps {
			if st.Contact != "" && !contacts[st.Contact] {
				t.Errorf("%s step %q: contact %q is not declared", name, st.ID, st.Contact)
			}
		}
		if !strings.Contains(w.Minimum, "one person") || !strings.Contains(w.Minimum, "one assistant") {
			t.Errorf("%s: must declare that one person and one assistant suffice, got %q", name, w.Minimum)
		}
		if w.Name != name || w.Summary == "" || len(w.ProvenBy) == 0 || len(w.Links) == 0 || len(w.Steps) == 0 {
			t.Fatalf("%s: missing name, summary, proven_by, links or steps: %+v", name, w)
		}
		actors := map[string]bool{"owner": true, "owner-policy": true, "outsider": true}
		for r := range w.Roles {
			actors[r] = true
		}
		for _, l := range w.Links {
			if l.Role == "" || l.Agent == "" {
				t.Errorf("%s: link without role or agent: %+v", name, l)
			}
			actors[l.Role] = true
		}
		for _, s := range w.Steps {
			if s.ID == "" || s.Actor == "" || s.Via == "" || s.Does == "" || s.Expect == "" {
				t.Errorf("%s step %q: missing id, actor, via, does or expect", name, s.ID)
			}
			if !actors[s.Actor] {
				t.Errorf("%s step %q: actor %q is not a declared role or link", name, s.ID, s.Actor)
			}
		}
	}
}

func TestInitWritesTheOwnersCopyOnce(t *testing.T) {
	home := t.TempDir()
	if out, code := run(t, home, "init", "meeting"); code != 0 {
		t.Fatalf("init: exit %d: %s", code, out)
	}
	dest := filepath.Join(home, "workflows", "meeting.yaml")
	if err := os.WriteFile(dest, []byte("name: meeting\nsummary: reshaped by the owner\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, _ := run(t, home, "show", "meeting"); !strings.Contains(out, "reshaped by the owner") {
		t.Fatalf("show does not prefer the owner's copy:\n%s", out)
	}
	if out, code := run(t, home, "init", "meeting"); code != 1 || !strings.Contains(out, "owner's copy") {
		t.Fatalf("second init must refuse: exit %d: %s", code, out)
	}
	if out, _ := run(t, home, "list"); !strings.Contains(out, "meeting (owner copy)") {
		t.Fatalf("list does not mark the owner's copy:\n%s", out)
	}
	if _, code := run(t, home, "init", "meeting", "--force"); code != 0 {
		t.Fatal("init --force must replace the copy")
	}
	if out, _ := run(t, home, "show", "meeting"); strings.Contains(out, "reshaped by the owner") {
		t.Fatal("--force did not restore the starter")
	}
}

func TestUsageAndUnknownNames(t *testing.T) {
	home := t.TempDir()
	for _, args := range [][]string{{}, {"show"}, {"bogus"}, {"init", "meeting", "--nope"}} {
		if _, code := run(t, home, args...); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
	if _, code := run(t, home, "show", "nope"); code != 1 {
		t.Error("show of an unknown workflow must exit 1")
	}
	if _, code := run(t, home, "init", "nope"); code != 1 {
		t.Error("init of a non-starter must exit 1")
	}
	if out, code := run(t, home, "--skill"); code != 0 || !strings.Contains(out, "name: workflow") || !strings.Contains(out, "Roles are personas") || !strings.Contains(out, "No role has a fixed count") || !strings.Contains(out, "time-bounded") || !strings.Contains(out, "Points of contact") || !strings.Contains(out, "default point of contact is the admin, or the owner") {
		t.Errorf("--skill: exit %d: %s", code, out)
	}
}
