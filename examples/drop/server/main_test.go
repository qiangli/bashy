package main

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

const tok = "k7m2qx"

func newDrop(t *testing.T, max int64) (*httptest.Server, string) {
	t.Helper()
	dir := t.TempDir()
	ts := httptest.NewServer((&server{dir: dir, token: tok, max: max}).handler())
	t.Cleanup(ts.Close)
	return ts, dir
}

func upload(t *testing.T, url string, files map[string]string) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		w, _ := mw.CreateFormFile("file", n)
		io.WriteString(w, files[n])
	}
	mw.Close()
	resp, err := http.Post(url+"api/upload", mw.FormDataContentType(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func saved(t *testing.T, resp *http.Response) []string {
	t.Helper()
	var out struct{ Saved []string }
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out.Saved
}

func TestTokenGuardsEveryRoute(t *testing.T) {
	ts, _ := newDrop(t, 1<<20)
	for _, p := range []string{"/", "/t/", "/t/wrong/", "/t/wrong/api/files", "/t/" + tok[:5] + "/", "/api/files"} {
		resp, err := http.Get(ts.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 404 {
			t.Errorf("GET %s = %d, want 404", p, resp.StatusCode)
		}
	}
	resp, err := http.Get(ts.URL + "/t/" + tok + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), "<title>Drop</title>") {
		t.Fatalf("page = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("Referrer-Policy = %q", got)
	}
}

func TestUploadDownloadRoundTrip(t *testing.T) {
	ts, dir := newDrop(t, 1<<20)
	base := ts.URL + "/t/" + tok + "/"
	resp := upload(t, base, map[string]string{"a.txt": "hello", "b b.bin": "\x00\x01\x02"})
	if resp.StatusCode != 200 {
		t.Fatalf("upload = %d", resp.StatusCode)
	}
	if got := saved(t, resp); strings.Join(got, ",") != "a.txt,b b.bin" {
		t.Fatalf("saved = %v", got)
	}
	for name, want := range map[string]string{"a.txt": "hello", "b b.bin": "\x00\x01\x02"} {
		r, err := http.Get(base + "f/" + strings.ReplaceAll(name, " ", "%20"))
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if r.StatusCode != 200 || string(got) != want {
			t.Errorf("%s = %d %q", name, r.StatusCode, got)
		}
		if !strings.HasPrefix(r.Header.Get("Content-Disposition"), "attachment") {
			t.Errorf("%s not an attachment", name)
		}
	}
	// The list API shape.
	r, _ := http.Get(base + "api/files")
	var l struct {
		SchemaVersion string     `json:"schema_version"`
		Items         []fileInfo `json:"items"`
	}
	json.NewDecoder(r.Body).Decode(&l)
	r.Body.Close()
	if l.SchemaVersion != "bashy-drop-v1" || len(l.Items) != 2 {
		t.Fatalf("list = %+v", l)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 2 {
		t.Errorf("dir holds %d entries, want 2 (no temp files left)", len(ents))
	}
}

func TestNamesCannotEscape(t *testing.T) {
	ts, dir := newDrop(t, 1<<20)
	base := ts.URL + "/t/" + tok + "/"
	resp := upload(t, base, map[string]string{"../../evil.txt": "x", `C:\Users\me\win.txt`: "y"})
	if resp.StatusCode != 200 {
		t.Fatalf("upload = %d", resp.StatusCode)
	}
	if got := strings.Join(saved(t, resp), ","); got != "evil.txt,win.txt" {
		t.Fatalf("saved = %s", got)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(filepath.Dir(dir)), "evil.txt")); err == nil {
		t.Fatal("file written outside the drop directory")
	}
	for _, bad := range []string{"..", ".drop-x.part"} {
		r := upload(t, base, map[string]string{bad: "z"})
		if r.StatusCode != 400 {
			t.Errorf("name %q = %d, want 400", bad, r.StatusCode)
		}
	}
	// Download paths: encoded separators and dot segments never leave dir.
	os.WriteFile(filepath.Join(filepath.Dir(dir), "secret"), []byte("s"), 0o600)
	for _, p := range []string{"f/..%2Fsecret", "f/%2E%2E", "f/.drop-x.part"} {
		r, err := http.Get(base + p)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if r.StatusCode == 200 || strings.Contains(string(b), "s") && len(b) == 1 {
			t.Errorf("GET %s = %d %q", p, r.StatusCode, b)
		}
	}
	// A symlink inside the drop is not followed.
	if err := os.Symlink(filepath.Join(filepath.Dir(dir), "secret"), filepath.Join(dir, "link")); err == nil {
		r, _ := http.Get(base + "f/link")
		r.Body.Close()
		if r.StatusCode != 404 {
			t.Errorf("symlink served: %d", r.StatusCode)
		}
	}
}

func TestOversizeIsRefusedWithoutLeftovers(t *testing.T) {
	ts, dir := newDrop(t, 1024)
	resp := upload(t, ts.URL+"/t/"+tok+"/", map[string]string{"big.bin": strings.Repeat("x", 4096)})
	if resp.StatusCode != 413 {
		t.Fatalf("oversize = %d, want 413", resp.StatusCode)
	}
	b, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(b), "--max-mb") {
		t.Errorf("error does not name the fix: %s", b)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 0 {
		t.Errorf("left %d entries behind", len(ents))
	}
}

func TestSameNameKeepsBoth(t *testing.T) {
	ts, dir := newDrop(t, 1<<20)
	base := ts.URL + "/t/" + tok + "/"
	upload(t, base, map[string]string{"r.tar.gz": "one"})
	resp := upload(t, base, map[string]string{"r.tar.gz": "two"})
	if got := saved(t, resp); len(got) != 1 || got[0] != "r.tar (1).gz" {
		t.Fatalf("saved = %v", got)
	}
	a, _ := os.ReadFile(filepath.Join(dir, "r.tar.gz"))
	b, _ := os.ReadFile(filepath.Join(dir, "r.tar (1).gz"))
	if string(a) != "one" || string(b) != "two" {
		t.Fatalf("contents %q %q", a, b)
	}
}

func TestCrossSiteUploadRefused(t *testing.T) {
	ts, _ := newDrop(t, 1<<20)
	req, _ := http.NewRequest("POST", ts.URL+"/t/"+tok+"/api/upload", strings.NewReader(""))
	req.Header.Set("Origin", "http://evil.example")
	req.Header.Set("Content-Type", "multipart/form-data; boundary=x")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Fatalf("cross-origin upload = %d, want 403", resp.StatusCode)
	}
}

// The CLI verbs against a live server: send, list, get, and the refusals.
func TestCLIVerbs(t *testing.T) {
	ts, _ := newDrop(t, 1<<20)
	url := ts.URL + "/t/" + tok + "/"
	work := t.TempDir()
	src := filepath.Join(work, "note.txt")
	os.WriteFile(src, []byte("from the cli"), 0o644)
	var out, errb bytes.Buffer
	if code := run([]string{"send", url, src}, &out, &errb); code != 0 {
		t.Fatalf("send = %d: %s", code, errb.String())
	}
	if !strings.Contains(out.String(), "sent note.txt") {
		t.Fatalf("send out = %q", out.String())
	}
	out.Reset()
	if code := run([]string{"list", url, "--json"}, &out, &errb); code != 0 || !strings.Contains(out.String(), `"note.txt"`) {
		t.Fatalf("list = %d %q", code, out.String())
	}
	dest := filepath.Join(work, "copy.txt")
	if code := run([]string{"get", url, "note.txt", "-o", dest}, &out, &errb); code != 0 {
		t.Fatalf("get = %d: %s", code, errb.String())
	}
	if b, _ := os.ReadFile(dest); string(b) != "from the cli" {
		t.Fatalf("got %q", b)
	}
	errb.Reset()
	if code := run([]string{"get", url, "note.txt", "-o", dest}, &out, &errb); code != 1 || !strings.Contains(errb.String(), "--force") {
		t.Fatalf("overwrite not refused: %d %q", code, errb.String())
	}
	errb.Reset()
	if code := run([]string{"list", ts.URL + "/t/wrongtoken/"}, &out, &errb); code != 1 || !strings.Contains(errb.String(), "code is wrong") {
		t.Fatalf("wrong token: %d %q", code, errb.String())
	}
	if code := run([]string{"send", "not-a-url", src}, &out, &errb); code != 2 {
		t.Fatalf("bad url = %d, want 2", code)
	}
}

func TestCodeIsShortAndTypeable(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		c := newCode()
		if len(c) != 6 || strings.Trim(c, codeAlphabet) != "" {
			t.Fatalf("code %q", c)
		}
		seen[c] = true
	}
	if len(seen) < 195 {
		t.Fatalf("codes repeat: %d distinct of 200", len(seen))
	}
	for _, bad := range "01ilo" {
		if strings.ContainsRune(codeAlphabet, bad) {
			t.Errorf("alphabet has look-alike %q", bad)
		}
	}
	// A phone may capitalize what the person types.
	ts, _ := newDrop(t, 1<<20)
	r, err := http.Get(ts.URL + "/t/" + strings.ToUpper(tok) + "/")
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != 200 {
		t.Fatalf("upper-case code = %d", r.StatusCode)
	}
}

func TestWrongCodesLockTheAddressOut(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	s := &server{dir: t.TempDir(), token: tok, max: 1 << 20}
	s.guard.now = func() time.Time { return now }
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	get := func(code string) int {
		r, err := http.Get(ts.URL + "/t/" + code + "/")
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return r.StatusCode
	}
	for i := 0; i < maxFails; i++ {
		if c := get("aaaaaa"); c != 404 {
			t.Fatalf("guess %d = %d, want 404", i, c)
		}
	}
	// Locked: even the right code is refused, so guessing cannot continue.
	if c := get(tok); c != 429 {
		t.Fatalf("after %d wrong codes the right one = %d, want 429", maxFails, c)
	}
	now = now.Add(lockFor + time.Second)
	if c := get(tok); c != 200 {
		t.Fatalf("after the lockout = %d, want 200", c)
	}
}
