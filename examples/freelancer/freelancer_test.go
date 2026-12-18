package freelancer

// Sprint 926 S2: paid-work contract A-07 and A-08. A loopback fake of the
// Freelancer.com API and a fake `bashy approve` stand in for the site and
// the owner; no real account, no real money.

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

var (
	buildOnce sync.Once
	buildBin  string
	buildErr  error
)

func here(t *testing.T) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	return filepath.Dir(file)
}

// bashyBin builds the product binary once (the script's own interpreter).
func bashyBin(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fake approve script")
	}
	buildOnce.Do(func() {
		d, err := os.MkdirTemp("", "s926-freelancer-*")
		if err != nil {
			buildErr = err
			return
		}
		buildBin = filepath.Join(d, "bashy")
		root := filepath.Dir(filepath.Dir(here(t)))
		c := exec.Command("go", "build", "-o", buildBin, "./cmd/bashy")
		c.Dir = root
		if w := filepath.Join(filepath.Dir(root), "go.work"); fileExists(w) {
			c.Env = append(os.Environ(), "GOWORK="+w)
		}
		if out, err := c.CombinedOutput(); err != nil {
			buildErr = &buildError{err, string(out)}
		}
	})
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	return buildBin
}

type buildError struct {
	err error
	out string
}

func (e *buildError) Error() string { return e.err.Error() + "\n" + e.out }

// goEnv keeps the build caches of the caller, so the script's Go fence does
// not rebuild from nothing under the test's fresh HOME.
func goEnv(t *testing.T) []string {
	t.Helper()
	var env []string
	for _, k := range []string{"GOCACHE", "GOMODCACHE", "GOPATH", "GOTOOLCHAIN", "GOFLAGS"} {
		if v, err := exec.Command("go", "env", k).Output(); err == nil {
			env = append(env, k+"="+strings.TrimSpace(string(v)))
		}
	}
	return env
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

// fakeApprove answers `approve show key:K --json` from $FAKE_APPROVE/K.json
// and `approve request` by writing a pending view there. Every call is logged.
const fakeApprove = `#!/bin/sh
printf '%s\n' "$*" >> "$FAKE_APPROVE/log"
[ "$1" = approve ] || exit 40
case "$2" in
  show) k=${3#key:}; [ -f "$FAKE_APPROVE/$k.json" ] || exit 1; cat "$FAKE_APPROVE/$k.json" ;;
  request)
    shift 2; title= key= ref=
    while [ $# -gt 0 ]; do case $1 in --title) title=$2; shift 2;; --key) key=$2; shift 2;; --ref) ref=$2; shift 2;; *) shift;; esac; done
    printf '{"source":"needs","state":"pending","need":{"key":"%s","kind":"decision","title":"%s","refs":["%s"],"risk":["money"]}}\n' "$key" "$title" "$ref" > "$FAKE_APPROVE/$key.json"
    echo '{}' ;;
  *) exit 41 ;;
esac
`

type fakeSite struct {
	mu     sync.Mutex
	writes []string
	reads  []string
	token  string
}

func (f *fakeSite) handler(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("freelancer-oauth-v1") != "tok-owner" {
		http.Error(w, `{"status":"error"}`, http.StatusUnauthorized)
		return
	}
	body, _ := io.ReadAll(r.Body)
	line := r.Method + " " + r.URL.RequestURI() + " " + string(body)
	if r.Method == http.MethodGet {
		f.reads = append(f.reads, line)
	} else {
		f.writes = append(f.writes, line)
	}
	result := `{"id":101}`
	if strings.HasSuffix(r.URL.Path, "/bids/") {
		result = `{"bids":[{"id":7,"bidder_id":55,"amount":600,"description":"I will shape it"},{"id":8,"bidder_id":56,"amount":750}]}`
	}
	io.WriteString(w, `{"status":"success","result":`+result+`}`)
}

func (f *fakeSite) counts() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.writes), len(f.reads)
}

type rig struct {
	t     *testing.T
	site  *fakeSite
	srv   *httptest.Server
	home  string
	appr  string
	door  string
	noTok bool
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{t: t, site: &fakeSite{}, home: t.TempDir(), appr: t.TempDir()}
	r.srv = httptest.NewServer(http.HandlerFunc(r.site.handler))
	t.Cleanup(r.srv.Close)
	r.door = filepath.Join(t.TempDir(), "fake-bashy")
	if err := os.WriteFile(r.door, []byte(fakeApprove), 0o755); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *rig) run(args ...string) (map[string]any, string, int) {
	r.t.Helper()
	c := exec.Command(bashyBin(r.t), append([]string{"--bashsharp", filepath.Join(here(r.t), "freelancer.bsh")}, args...)...)
	c.Dir = here(r.t)
	c.Env = append(goEnv(r.t), "PATH="+os.Getenv("PATH"), "HOME="+r.home, "BASHY_HOME="+filepath.Join(r.home, ".bashy"),
		"BASHY_HINTS=off", "FREELANCER_API="+r.srv.URL+"/api", "FREELANCER_BASHY="+r.door, "FAKE_APPROVE="+r.appr)
	if !r.noTok {
		c.Env = append(c.Env, "FREELANCER_TOKEN=tok-owner")
	}
	var stderr strings.Builder
	c.Stderr = &stderr
	out, err := c.Output()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		r.t.Fatalf("%v: %v", args, err)
	}
	var doc map[string]any
	if line := strings.TrimSpace(string(out)); line != "" {
		if err := json.Unmarshal([]byte(line), &doc); err != nil {
			r.t.Fatalf("%v: output is not one JSON document: %q (stderr %s)", args, out, stderr.String())
		}
	}
	return doc, stderr.String(), code
}

// decide sets the owner's answer on a raised approval.
func (r *rig) decide(key, state, option string) {
	r.t.Helper()
	path := filepath.Join(r.appr, key+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		r.t.Fatalf("no approval raised for %s: %v", key, err)
	}
	var v map[string]any
	if err := json.Unmarshal(data, &v); err != nil {
		r.t.Fatal(err)
	}
	v["state"] = state
	v["decision"] = map[string]any{"option_id": option}
	data, _ = json.Marshal(v)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) approveCalls() string {
	data, _ := os.ReadFile(filepath.Join(r.appr, "log"))
	return string(data)
}

func TestFreelancerWritesNeedApproval(t *testing.T) {
	r := newRig(t)
	post := []string{"post", "--title", "Shape Riverside Bikes price import", "--description", "One story with its check",
		"--min", "400", "--max", "800", "--reference", "https://example.test/teamspace/o/work-apps"}

	// Dry run: no approval, no call.
	doc, _, code := r.run(append(post, "--dry-run")...)
	if code != 0 || doc["status"] != "dry-run" || r.approveCalls() != "" {
		t.Fatalf("dry run: %d %v approvals=%q", code, doc, r.approveCalls())
	}
	if w, _ := r.site.counts(); w != 0 {
		t.Fatalf("dry run reached the site: %d writes", w)
	}

	// First run: the approval is raised, nothing is sent.
	doc, stderr, code := r.run(post...)
	key, _ := doc["approval_key"].(string)
	if code != 6 || doc["status"] != "pending" || key == "" || !strings.Contains(stderr, "bashy approve show key:"+key) {
		t.Fatalf("pending: %d %v %s", code, doc, stderr)
	}
	view, _ := os.ReadFile(filepath.Join(r.appr, key+".json"))
	if !strings.Contains(string(view), "budget 400.00 to 800.00") || !strings.Contains(string(view), `"risk":["money"]`) {
		t.Fatalf("approval must show the amount and carry the money tag: %s", view)
	}
	if w, _ := r.site.counts(); w != 0 {
		t.Fatalf("pending approval reached the site: %d writes", w)
	}

	// Allowed: sent exactly once; a rerun prints the receipt.
	r.decide(key, "allow", "yes")
	doc, stderr, code = r.run(post...)
	if code != 0 || doc["status"] != "sent" {
		t.Fatalf("allowed post: %d %v %s", code, doc, stderr)
	}
	doc, _, code = r.run(post...)
	if code != 0 || doc["status"] != "already-sent" {
		t.Fatalf("rerun: %d %v", code, doc)
	}
	if w, _ := r.site.counts(); w != 1 || !strings.Contains(r.site.writes[0], `POST /api/projects/0.1/projects/`) ||
		!strings.Contains(r.site.writes[0], `"budget":{"maximum":800,"minimum":400}`) || !strings.Contains(r.site.writes[0], "Apply through bashy") {
		t.Fatalf("want exactly one project post with the range and the team link: %v", r.site.writes)
	}

	// A changed item is a new approval: the old one never covers it.
	changed := append([]string{}, post...)
	changed[8] = "900"
	doc, _, code = r.run(changed...)
	if code != 6 || doc["approval_key"] == key {
		t.Fatalf("changed item must ask again: %d %v", code, doc)
	}

	// Declined: nothing sent.
	award := []string{"award", "7", "--bidder", "Pat", "--amount", "600"}
	doc, _, _ = r.run(award...)
	akey, _ := doc["approval_key"].(string)
	r.decide(akey, "allow", "no")
	if _, stderr, code := r.run(award...); code != 1 || !strings.Contains(stderr, "declined") {
		t.Fatalf("declined award: %d %s", code, stderr)
	}

	// Milestone release: one PUT to the release path after approval.
	release := []string{"milestone", "release", "31", "--amount", "300", "--payee", "Pat"}
	doc, _, _ = r.run(release...)
	rkey, _ := doc["approval_key"].(string)
	view, _ = os.ReadFile(filepath.Join(r.appr, rkey+".json"))
	if !strings.Contains(string(view), "pay 300.00 to Pat") {
		t.Fatalf("release approval must show amount and payee: %s", view)
	}
	r.decide(rkey, "allow", "yes")
	r.run(release...)
	r.run(release...)
	if w, _ := r.site.counts(); w != 2 || !strings.Contains(r.site.writes[1], "PUT /api/projects/0.1/milestones/31/?action=release") {
		t.Fatalf("want one release after the one post: %v", r.site.writes)
	}
}

func TestFreelancerReadsNeedNoApproval(t *testing.T) {
	r := newRig(t)
	doc, stderr, code := r.run("bids", "101")
	res, _ := doc["result"].(map[string]any)
	bids, _ := res["bids"].([]any)
	if code != 0 || len(bids) != 2 || r.approveCalls() != "" {
		t.Fatalf("bids: %d %v %s approvals=%q", code, doc, stderr, r.approveCalls())
	}
	if _, reads := r.site.counts(); reads != 1 || !strings.Contains(r.site.reads[0], "GET /api/projects/0.1/projects/101/bids/") {
		t.Fatalf("one bids read: %v", r.site.reads)
	}
	r.noTok = true
	if _, stderr, code := r.run("project", "101"); code != 2 || !strings.Contains(stderr, "bashy secret exec freelancer=FREELANCER_TOKEN") {
		t.Fatalf("missing token must name the fix: %d %s", code, stderr)
	}
}
