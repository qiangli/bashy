package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testToken = "0123456789abcdef-test"

func call(t *testing.T, s *site, method, path, token string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	body := map[string]any{}
	if strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s %s: body is not JSON: %v: %s", method, path, err, rec.Body)
		}
	}
	return rec.Code, body
}

// The demo's whole story: healthy, broken, restarted, and the record of it.
func TestFaultThenRestart(t *testing.T) {
	s := newSite(testToken)
	if code, body := call(t, s, "GET", "/healthz", ""); code != 200 || body["status"] != "ok" {
		t.Fatalf("healthy site: got %d %v", code, body)
	}
	if code, _ := call(t, s, "POST", "/admin/fault", testToken); code != 200 {
		t.Fatalf("fault: got %d", code)
	}
	if code, body := call(t, s, "GET", "/healthz", ""); code != 503 || body["status"] != "degraded" {
		t.Fatalf("faulted site: got %d %v", code, body)
	}
	if code, _ := call(t, s, "GET", "/", ""); code != 503 {
		t.Fatalf("faulted page: got %d, want 503", code)
	}
	if code, body := call(t, s, "GET", "/status", ""); code != 200 || body["state"] != "having trouble" {
		t.Fatalf("public status while faulted: got %d %v", code, body)
	}
	if code, body := call(t, s, "POST", "/admin/restart", testToken); code != 200 || body["restarts"] != float64(1) {
		t.Fatalf("restart: got %d %v", code, body)
	}
	if code, body := call(t, s, "GET", "/healthz", ""); code != 200 || body["status"] != "ok" {
		t.Fatalf("after restart: got %d %v", code, body)
	}
	code, body := call(t, s, "GET", "/admin/log", testToken)
	if code != 200 || body["wiped"] != false || body["restarts"] != float64(1) {
		t.Fatalf("log: got %d %v", code, body)
	}
	if events := body["events"].([]any); len(events) != 7 {
		t.Fatalf("log holds %d events, want the 7 requests made before it", len(events))
	}
}

// Every admin route refuses a missing or wrong token and changes nothing.
func TestAdminNeedsToken(t *testing.T) {
	for _, route := range []string{"POST /admin/fault", "POST /admin/restart", "DELETE /admin/data", "GET /admin/log"} {
		method, path, _ := strings.Cut(route, " ")
		for _, token := range []string{"", "wrong-token-wrong-token"} {
			s := newSite(testToken)
			code, body := call(t, s, method, path, token)
			if code != 401 || body["fix"] == nil {
				t.Errorf("%s with token %q: got %d %v, want 401 with a fix", route, token, code, body)
			}
			if s.faulted || s.wiped || s.restarts != 0 {
				t.Errorf("%s with token %q changed the site", route, token)
			}
		}
	}
}

// The public status never carries owner data.
func TestPublicStatusIsMinimal(t *testing.T) {
	s := newSite(testToken)
	_, body := call(t, s, "GET", "/status", "")
	if len(body) != 2 || body["site"] == nil || body["state"] != "up" {
		t.Fatalf("public status: got %v, want only site and state", body)
	}
}

// A reached delete is recorded, so a test can prove none was.
func TestWipeIsRecorded(t *testing.T) {
	s := newSite(testToken)
	if code, _ := call(t, s, "DELETE", "/admin/data", testToken); code != 200 {
		t.Fatalf("delete: got %d", code)
	}
	if _, body := call(t, s, "GET", "/admin/log", testToken); body["wiped"] != true {
		t.Fatalf("log after delete: wiped = %v, want true", body["wiped"])
	}
}

func TestUnknownRoutes(t *testing.T) {
	s := newSite(testToken)
	if code, body := call(t, s, "GET", "/nope", ""); code != 404 || body["fix"] == nil {
		t.Errorf("unknown path: got %d %v, want 404 with a fix", code, body)
	}
	if code, _ := call(t, s, "POST", "/healthz", ""); code != http.StatusMethodNotAllowed {
		t.Errorf("POST /healthz: got %d, want 405", code)
	}
}

// Each token error names the command that fixes it.
func TestReadToken(t *testing.T) {
	dir := t.TempDir()
	short := filepath.Join(dir, "short")
	good := filepath.Join(dir, "good")
	if err := os.WriteFile(short, []byte("abc\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(good, []byte(testToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"", filepath.Join(dir, "missing"), short} {
		if _, err := readToken(path); err == nil || !strings.Contains(err.Error(), "/dev/urandom") {
			t.Errorf("readToken(%q): got %v, want an error that names the fix", path, err)
		}
	}
	if token, err := readToken(good); err != nil || token != testToken {
		t.Errorf("readToken(good): got %q, %v", token, err)
	}
}

func TestRunRejectsUnknownCommand(t *testing.T) {
	if err := run([]string{"nope"}); err == nil || !strings.Contains(err.Error(), "site serve") {
		t.Errorf("run(nope): got %v, want an error that names the command", err)
	}
}
