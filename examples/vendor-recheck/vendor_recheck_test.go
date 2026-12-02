// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package vendorrecheck

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

var (
	buildOnce sync.Once
	buildBin  string
	buildErr  error
)

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func bashyBin(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake HTTP Bash# fixture is exercised on the Unix test legs")
	}
	buildOnce.Do(func() {
		dir, err := os.MkdirTemp("", "vendor-recheck-bin-*")
		if err != nil {
			buildErr = err
			return
		}
		buildBin = filepath.Join(dir, "bashy")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "go", "build", "-o", buildBin, "./cmd/bashy")
		cmd.Dir = repoRoot(t)
		if work := filepath.Join(filepath.Dir(cmd.Dir), "go.work"); fileExists(work) {
			cmd.Env = append(os.Environ(), "GOWORK="+work)
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			buildErr = fmt.Errorf("%w\n%s", err, out)
		}
	})
	if buildErr != nil {
		t.Fatalf("build bashy: %v", buildErr)
	}
	return buildBin
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

type report struct {
	Schema        string `json:"schema"`
	ReadOnly      bool   `json:"read_only"`
	Facts         []fact `json:"facts"`
	PersonRun     []item `json:"person_run"`
	SuggestedDiff string `json:"suggested_diff"`
}

type fact struct {
	Vendor     string `json:"vendor"`
	Fact       string `json:"fact"`
	URL        string `json:"url"`
	Status     string `json:"status"`
	HTTPStatus string `json:"http_status"`
	FinalURL   string `json:"final_url"`
	Digest     string `json:"digest"`
}

type item struct {
	Vendor string `json:"vendor"`
	Step   string `json:"step"`
}

func run(t *testing.T, catalog, previous string, jsonOutput bool) (string, int) {
	t.Helper()
	args := []string{"--bashsharp", filepath.Join(repoRoot(t), "examples", "vendor-recheck", "vendor-recheck.bsh"), "--catalog", catalog, "--timeout", "5"}
	if previous != "" {
		args = append(args, "--previous", previous)
	}
	if jsonOutput {
		args = append(args, "--json")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bashyBin(t), args...)
	cmd.Env = append(os.Environ(), "BASHY_HINTS=off", "VENDOR_RECHECK_TODAY=2026-12-01", "VENDOR_RECHECK_BASHY_BIN="+bashyBin(t))
	out, err := cmd.CombinedOutput()
	if err == nil {
		return string(out), 0
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return string(out), ee.ExitCode()
	}
	t.Fatalf("run vendor-recheck: %v", err)
	return "", -1
}

func TestFakeCatalogAndHTTPProduceAllStatusesWithoutEditing(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "<main><h1>Stable</h1><p>same text</p></main>")
	})
	mux.HandleFunc("/changed", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "<main><h1>Changed</h1><p>new text</p></main>")
	})
	mux.HandleFunc("/stale", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "old but reachable") })
	mux.HandleFunc("/download", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/ok", http.StatusFound) })
	mux.HandleFunc("/gone", func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "gone", http.StatusServiceUnavailable) })
	srv := httptest.NewServer(mux)
	defer srv.Close()

	dir := t.TempDir()
	catalog := filepath.Join(dir, "catalog.yaml")
	catalogText := fmt.Sprintf(`alpha:
  title: Alpha Assistant
  level: L1
  reference: %s/changed
  free_tier:
    verified: docs 2026-11-20
    sources: [%s/ok, %s/gone]
  automation:
    verified: docs 2026-10-01
    sources: [%s/stale]
  desktop:
    macos: {status: available, url: "%s/download"}
    verified: docs 2026-11-20
`, srv.URL, srv.URL, srv.URL, srv.URL, srv.URL)
	if err := os.WriteFile(catalog, []byte(catalogText), 0o644); err != nil {
		t.Fatal(err)
	}
	before := sha256.Sum256([]byte(catalogText))

	first, code := run(t, catalog, "", true)
	if code != 0 {
		t.Fatalf("initial report exit %d:\n%s", code, first)
	}
	var initial report
	if err := json.Unmarshal([]byte(first), &initial); err != nil {
		t.Fatalf("decode initial report: %v\n%s", err, first)
	}
	previous := filepath.Join(dir, "previous.json")
	priorFacts := make([]map[string]any, 0, len(initial.Facts))
	for _, f := range initial.Facts {
		digest := f.Digest
		if strings.HasSuffix(f.URL, "/changed") {
			digest = strings.Repeat("0", 64)
		}
		priorFacts = append(priorFacts, map[string]any{"vendor": f.Vendor, "fact": f.Fact, "url": f.URL, "digest": digest})
	}
	priorBytes, _ := json.Marshal(map[string]any{"schema": "bashy-vendor-recheck-v1", "facts": priorFacts})
	if err := os.WriteFile(previous, priorBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	out, code := run(t, catalog, previous, true)
	if code != 0 {
		t.Fatalf("comparison report exit %d:\n%s", code, out)
	}
	var got report
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("decode report: %v\n%s", err, out)
	}
	if got.Schema != "bashy-vendor-recheck-v1" || !got.ReadOnly {
		t.Fatalf("report identity/read-only = %q/%v", got.Schema, got.ReadOnly)
	}
	statuses := map[string]bool{}
	for _, f := range got.Facts {
		statuses[f.Status] = true
		if strings.HasSuffix(f.URL, "/download") && !strings.HasSuffix(f.FinalURL, "/ok") {
			t.Errorf("redirect final URL = %q", f.FinalURL)
		}
	}
	for _, want := range []string{"OK", "CHANGED", "UNREACHABLE", "STALE"} {
		if !statuses[want] {
			t.Errorf("missing status %s in %#v", want, got.Facts)
		}
	}
	if len(got.PersonRun) != 1 || !strings.Contains(got.PersonRun[0].Step, "call its hosts tool, read-only") {
		t.Fatalf("person-run L1 step = %#v", got.PersonRun)
	}
	for _, want := range []string{"diff --git", "alpha.automation.verified", "+ verified: docs 2026-12-01"} {
		if !strings.Contains(got.SuggestedDiff, want) {
			t.Errorf("suggested diff missing %q:\n%s", want, got.SuggestedDiff)
		}
	}
	afterBytes, err := os.ReadFile(catalog)
	if err != nil {
		t.Fatal(err)
	}
	after := sha256.Sum256(afterBytes)
	if hex.EncodeToString(before[:]) != hex.EncodeToString(after[:]) {
		t.Fatal("vendor-recheck edited the catalog")
	}

	markdown, code := run(t, catalog, previous, false)
	if code != 0 {
		t.Fatalf("markdown report exit %d:\n%s", code, markdown)
	}
	for _, want := range []string{"# Vendor recheck — 2026-12-01", "| CHANGED |", "## Person-run live checks", "```diff"} {
		if !strings.Contains(markdown, want) {
			t.Errorf("markdown missing %q:\n%s", want, markdown)
		}
	}
}

func TestSkillFenceDocumentsReadOnlyMonthlyReview(t *testing.T) {
	body, err := os.ReadFile(filepath.Join(repoRoot(t), "examples", "vendor-recheck", "vendor-recheck.bsh"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"~~~skill as guide", "name: vendor-recheck", "once a month", "--previous",
		"OK", "CHANGED", "UNREACHABLE", "STALE", "never applies it",
		"person-run", "call its hosts tool, read-only",
	} {
		if !strings.Contains(string(body), want) {
			t.Errorf("skill fence missing %q", want)
		}
	}
}
