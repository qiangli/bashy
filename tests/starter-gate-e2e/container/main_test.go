package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qiangli/bashy/tests/starter-gate-e2e/recipe"
)

func TestContainerRecipeInstallsGitBeforeScratchBase(t *testing.T) {
	recipe := containerRecipe("locked-base-id")
	base := strings.Index(recipe, "FROM locked-base-id\n")
	install := strings.Index(recipe, "RUN apt-get update")
	copyGit := strings.Index(recipe, "COPY --from=git-tools / /\n")
	if install < 0 || base < install || copyGit < base || strings.Contains(recipe[base:], "apt-get") || !strings.Contains(recipe[base:], "RUN chmod 0755 /root\n") {
		t.Fatalf("package manager runs in the scratch base or git is not copied: %s", recipe)
	}
}

func TestVisitorNegativeRequiresRefusalAndNoSend(t *testing.T) {
	path := filepath.Join(t.TempDir(), "evidence.json")
	valid := `{"result":"FAIL","mode":"seated","platform":"linux/amd64","mutation":"visitor-questions-off","recipe":{"row":"visitor-aoc"},"decisions":{"visitor_opt_out":"refused at site_request; circle store HEAD unchanged; zero local visitor rooms; no admin/contractor send"},"cases":[{"name":"site_setup","status":"PASS"},{"name":"visitor_open_site","status":"PASS"},{"name":"visitor_question","status":"FAIL"}]}`
	for _, tc := range []struct {
		name, data string
		pass       bool
	}{
		{"expected", valid, true},
		{"wrong-stage", strings.ReplaceAll(valid, "visitor_question\"", "request\""), false},
		{"missing-no-send", strings.ReplaceAll(valid, "circle store HEAD unchanged", "not checked"), false},
		{"unexpected-success", strings.Replace(valid, `"result":"FAIL"`, `"result":"PASS"`, 1), false},
		{"dispatched", strings.Replace(valid, `"cases":[`, `"cases":[{"name":"dispatch","status":"PASS"},`, 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tc.data), 0600); err != nil {
				t.Fatal(err)
			}
			if err := validateVisitorNegative(path); (err == nil) != tc.pass {
				t.Fatalf("pass=%v err=%v", tc.pass, err)
			}
		})
	}
}

func TestWorkflowsContinueAndSeparateOptIn(t *testing.T) {
	for _, failed := range []string{"main", "no-owner-delegation", "answering-no-delegation"} {
		t.Run(failed, func(t *testing.T) {
			var seen []string
			err := runWorkflows(func(m string) error {
				seen = append(seen, m)
				if m == failed || (m == "" && failed == "main") {
					return errors.New("unexpected outcome")
				}
				return nil
			})
			if len(seen) != 7 || seen[6] != "answering-no-delegation" {
				t.Fatalf("stopped early: %v", seen)
			}
			if err == nil || !strings.Contains(err.Error(), failed) {
				t.Fatalf("missing named failure: %v", err)
			}
		})
	}
}

func TestMainDoesNotRequireIsolatedAnsweringCase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "evidence.json")
	data := `{"result":"PASS","mode":"seated","platform":"linux/amd64","cases":[
	{"name":"vacant_steward_refused","status":"PASS"},
	{"name":"steward_live","status":"PASS"},
	{"name":"dispatch_zero_model","status":"PASS"},
	{"name":"harness_question","status":"PASS"},
	{"name":"approval_by_genie","status":"PASS"},
	{"name":"after_change","status":"PASS"},
	{"name":"harness_question_answering_on","status":"NOT_RUN"}]}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if err := validatePositive(path, "", nil, "fixture"); err != nil {
		t.Fatal(err)
	}
	if err := validatePositive(path, "answering-on", nil, "fixture"); err == nil {
		t.Fatal("answering-on passed without its required case")
	}
}

func TestRecipeWorkflowsContinueAfterNamedFailure(t *testing.T) {
	var seen []string
	err := runAllWorkflows(func(name string) error {
		seen = append(seen, name)
		if name == "recipe-solo" {
			return errors.New("request: self dispatch unsupported")
		}
		return nil
	})
	want := []string{"recipe-solo", "recipe-solo-no-owner-delegation", "recipe-aoc", "recipe-owner-admin", "recipe-visitor-aoc", "recipe-visitor-aoc-questions-off", "recipe-paid-work", "recipe-published", "", "start-cap", "no-approval", "no-owner-delegation", "no-identity", "answering-on", "answering-no-delegation", "members"}
	if strings.Join(seen, ",") != strings.Join(want, ",") || err == nil || !strings.Contains(err.Error(), "recipe-solo") {
		t.Fatalf("workflows=%v err=%v", seen, err)
	}
}

func TestRecipeCannotPassOnLegacyEvidence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "evidence.json")
	data := `{"result":"PASS","mode":"seated","platform":"linux/amd64","cases":[]}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if err := validatePositive(path, "recipe-aoc", nil, "fixture"); err == nil {
		t.Fatal("missing recipe stages accepted")
	}
	if err := validateRecipeNegative(path, "solo"); err == nil {
		t.Fatal("positive evidence accepted as negative")
	}
}

func TestRecipeNegativeRejectsAnEarlierFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "negative.json")
	data := `{"result":"FAIL","mode":"seated","platform":"linux/amd64","mutation":"no-owner-delegation","recipe":{"row":"solo"},"owner_approval_pending":true,"owner_delegation_refusal":"no delegation from owner; bashy approve delegate --to owner-genie --kind approval","cases":[{"name":"request","status":"FAIL"}]}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if err := validateRecipeNegative(path, "solo"); err == nil {
		t.Fatal("earlier product failure accepted as delegation negative")
	}
}

func TestGateCacheIsPersistentKeyedAndOutsideAccountState(t *testing.T) {
	t.Setenv("STARTER_GATE_CACHE", "")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	a, err := gateCacheDir("sha256:0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := gateCacheDir("sha256:0123456789abcdef")
	c, _ := gateCacheDir("sha256:fedcba9876543210")
	if a != b || a == c || !strings.HasSuffix(a, "0123456789ab") {
		t.Fatalf("cache must be stable per base and new per base: %s %s %s", a, b, c)
	}
	for _, sub := range []string{"go-build", "gomod", "bin", "npm"} {
		if fi, err := os.Stat(filepath.Join(a, sub)); err != nil || fi.Mode().Perm() != 0o777 || fi.Mode()&os.ModeSticky == 0 {
			t.Fatalf("%s must be mode 1777 for the container account: %v %v", sub, fi.Mode(), err)
		}
	}
	got := strings.Join(warmCacheArgs(a), " ")
	for _, want := range []string{a + ":/gate-cache:rw", "GOCACHE=/gate-cache/go-build", "GOMODCACHE=/gate-cache/gomod", "BASHY_BIN_CACHE=/gate-cache/bin", "npm_config_cache=/gate-cache/npm"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %s", want, got)
		}
	}
	if strings.Contains(got, "HOME=") {
		t.Fatalf("the shared cache must never set HOME or XDG_CACHE_HOME (session sockets and registries live there): %s", got)
	}
	t.Setenv("STARTER_GATE_CACHE", "relative/dir")
	if _, err := gateCacheDir("sha256:x"); err == nil {
		t.Fatal("a relative STARTER_GATE_CACHE must be refused")
	}
}

func TestPublishedEvidenceRequiresEachCaseAndCandidate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.json")
	commits := map[string]string{"bashy": "fixture", "yoke": "fixture"}
	decisions := map[string]string{}
	for _, tag := range recipe.PublishedReleases() {
		commits[tag] = "revision-" + tag
		decisions[tag] = "candidate-" + tag
	}
	var cases []map[string]string
	for _, name := range recipe.PublishedCases() {
		cases = append(cases, map[string]string{"name": name, "status": "PASS"})
	}
	check := func(want bool) {
		t.Helper()
		data, err := json.Marshal(map[string]any{"result": "PASS", "mode": "seated", "platform": "linux/amd64", "commits": commits, "decisions": decisions, "cases": cases})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if err := validatePositive(path, "recipe-published", nil, "fixture"); (err == nil) != want {
			t.Fatalf("wanted pass=%t: %v", want, err)
		}
	}
	check(true)
	cases[0], cases[1] = cases[1], cases[0]
	cases[0]["status"] = "NOT_RUN"
	check(false)
	cases[0]["status"] = "PASS"
	delete(decisions, "tracker/publish")
	check(false)
	decisions["tracker/publish"] = "candidate"
	cases[0] = cases[1]
	check(false)
}
