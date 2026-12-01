// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

// Tests for the share-docs Bash# command (Sprint 767 V17). Every composed
// verb goes to a fake bashy (SHARE_DOCS_BASHY_BIN): fake sources (google,
// gh, a registered source command), a fake member list, a fake form store,
// fake routes and a fake notify that writes into each recipient's room. A
// real host, account or network is never touched. The person submits the
// form through `bashy form answer`, as the form's own tests do.
package sharedocs

import (
	"context"
	"encoding/base64"
	"encoding/json"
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
	buildDir  string
)

func TestMain(m *testing.M) {
	var err error
	buildDir, err = os.MkdirTemp("", "share-docs-*")
	if err != nil {
		panic(err)
	}
	code := m.Run()
	os.RemoveAll(buildDir)
	os.Exit(code)
}

// moduleRoot is the bashy repository root (the directory holding cmd/bashy);
// this example is its own Go module, so the nearest go.mod is not it.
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

// bashyBin is the bashy under test: SHARE_DOCS_TEST_BASHY when set (an
// already built candidate), else a build of ./cmd/bashy.
func bashyBin(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake bashy is a POSIX shell fixture")
	}
	if bin := os.Getenv("SHARE_DOCS_TEST_BASHY"); bin != "" {
		return bin
	}
	buildOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		bin := filepath.Join(buildDir, "bashy")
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

// fakeBashy stands in for every verb share-docs composes. State lives under
// $FAKE_DIR; every call is logged to $FAKE_DIR/calls.log.
const fakeBashy = `#!/bin/sh
D=$FAKE_DIR
echo "$*" >> "$D/calls.log"
arg_after() {
  want=$1; shift
  while [ $# -gt 1 ]; do
    if [ "$1" = "$want" ]; then printf '%s\n' "$2"; return 0; fi
    shift
  done
  return 0
}
case "$1" in
google)
  case "$2" in
    gmail-list) cat "$D/gmail-list.json" ;;
    gmail-get) cat "$D/gmail-get-$3.json" ;;
    drive-search) cat "$D/drive-search.json" ;;
    drive-get) cp "$D/drive-$3.bin" "${4#output=}" ;;
    raw)
      case "$3 $4 $5" in
        "gmail users messages")
          id=$(arg_after --params "$@" | sed 's/.*"id":"\([^"]*\)".*/\1/')
          cat "$D/att-$id.json" ;;
        "drive permissions create")
          [ ! -f "$D/store-refuse" ] || exit 1
          arg_after --params "$@" >> "$D/permissions.log"
          arg_after --json "$@" >> "$D/permissions.log"
          echo '{"id":"perm_1"}' ;;
        "drive permissions delete")
          arg_after --params "$@" >> "$D/revoked.log" ;;
        *) exit 2 ;;
      esac ;;
    *) exit 2 ;;
  esac ;;
gh)
  cp "$D"/gh/* "$(arg_after -D "$@")"/ ;;
fakemail)
  cp "$D/fakemail/report.pdf" "$SHARE_DOCS_FILES/report.pdf"
  printf '{"path":"%s","source":"fakemail:%s","sender":"ada@example.com"}\n' "$SHARE_DOCS_FILES/report.pdf" "$2" ;;
member)
  cat "$D/members.json" ;;
form)
  case "$2" in
    add)
      cp "$(arg_after --def "$@")" "$D/form-def.json"
      arg_after --body "$@" > "$D/form-body.txt"
      : > "$D/form-answers"
      echo '{"schema_version":"bashy-form-v1","id":"f1","url":"http://127.0.0.1:18107/?id=f1","status":"pending","ownerKey":"k"}' ;;
    set|answer)
      verb=$2
      while [ $# -gt 0 ]; do
        case "$1" in
          --answer) echo "$2" >> "$D/form-answers"; [ "$verb" != set ] || echo "$2" >> "$D/form-prefill"; shift ;;
          --complete) : > "$D/form-answered" ;;
        esac
        shift
      done ;;
    open) echo "f1 http://127.0.0.1:18107/?id=f1 pending" ;;
    wait)
      if [ ! -f "$D/form-answered" ]; then
        echo "error: timed out waiting for form f1 to be answered (status pending)"
        exit 1
      fi
      printf '{"id":"f1","status":"answered","answers":{'
      sep=
      while IFS='=' read -r k v; do
        printf '%s"%s":"%s"' "$sep" "$k" "$v"
        sep=,
      done < "$D/form-answers"
      printf '}}\n' ;;
    *) exit 2 ;;
  esac ;;
commands)
  [ -f "$D/routes/${3#share-route-}" ] || exit 1
  echo '{}' ;;
share-route-*)
  r=${1#share-route-}
  case "$2" in
    offer)
      to=$(arg_after --to "$@"); file=$(arg_after --file "$@"); exp=$(arg_after --expires "$@")
      case "$(cat "$D/routes/$r")" in
        "deny:$to"|deny:all) exit 3 ;;
        noref) echo '{}'; exit 0 ;;
      esac
      tok="$r-$(arg_after --name "$@")-$to"
      cp "$file" "$D/refs/$tok"
      printf '%s\n%s\n%s\n' "$to" "$exp" "$(arg_after --sha256 "$@")" > "$D/refs/$tok.meta"
      printf '{"ref":"fake-%s://%s","expires":"%s"}\n' "$r" "$tok" "$exp" ;;
    revoke)
      ref=$(arg_after --ref "$@")
      tok=${ref#*://}
      [ -n "$tok" ] || exit 1
      rm -f "$D/refs/$tok" "$D/refs/$tok.meta" ;;
    *) exit 2 ;;
  esac ;;
notify|room-post)
  [ ! -f "$D/notify-fail" ] || exit 1
  to=$(arg_after --to "$@")
  for last; do :; done
  echo "$last" >> "$D/rooms/$to" ;;
*) exit 2 ;;
esac
`

const members = `{"members":[
 {"id":"m1","email":"bob@example.com","name":"Bob Stone","status":"active","circle":"family","mutual":true},
 {"id":"m2","email":"carol@example.com","name":"Carol Reed","status":"active","circle":"friend","mutual":true},
 {"id":"m3","email":"dan@example.com","name":"Dan Stone","status":"active","circle":"family","mutual":false},
 {"id":"m4","email":"eve@example.com","name":"Eve Hill","status":"pending","circle":"family","mutual":false}
],"stale":false}`

var (
	pdfA = []byte("%PDF-1.7 report A\n")
	pdfB = []byte("%PDF-1.7 report B, another one\n")
)

type fixture struct {
	t           *testing.T
	bin, script string
	root, fake  string
	env         []string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	f := &fixture{t: t, bin: bashyBin(t), root: root, fake: filepath.Join(root, "fake"),
		script: filepath.Join(moduleRoot(t), "examples", "share-docs", "share-docs.bsh")}
	for _, d := range []string{"routes", "refs", "rooms", "gh", "fakemail"} {
		if err := os.MkdirAll(filepath.Join(f.fake, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	fakeBin := filepath.Join(root, "bashy")
	if err := os.WriteFile(fakeBin, []byte(fakeBashy), 0o755); err != nil {
		t.Fatal(err)
	}
	f.write("members.json", members)
	f.env = []string{"HOME=" + root, "BASHY_HOME=" + filepath.Join(root, "bashy-home"), "BASHY_HINTS=off",
		"FAKE_DIR=" + f.fake, "SHARE_DOCS_BASHY_BIN=" + fakeBin,
		"SHARE_DOCS_HOME=" + filepath.Join(root, "share")}
	return f
}

func (f *fixture) write(rel, body string) {
	f.t.Helper()
	p := filepath.Join(f.fake, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) read(rel string) string {
	b, _ := os.ReadFile(filepath.Join(f.fake, filepath.FromSlash(rel)))
	return string(b)
}

// route registers a fake share-route-NAME command: ok, deny:EMAIL,
// deny:all or noref.
func (f *fixture) route(name, mode string) { f.write("routes/"+name, mode+"\n") }

func (f *fixture) run(extra []string, args ...string) (string, int) {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, f.bin, append([]string{"--bashsharp", f.script}, args...)...)
	cmd.Env = append(append(os.Environ(), f.env...), extra...)
	cmd.Dir = f.root
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		f.t.Fatalf("run %v: %v", args, err)
	}
	return string(out), code
}

func (f *fixture) ok(args ...string) string {
	f.t.Helper()
	out, code := f.run(nil, args...)
	if code != 0 {
		f.t.Fatalf("%v: exit %d\n%s", args, code, out)
	}
	return out
}

// submit is the person pressing Share on the form: the answers they tick,
// sent through `bashy form answer`.
func (f *fixture) submit(answers ...string) {
	f.t.Helper()
	args := []string{"form", "answer", "f1"}
	for _, a := range answers {
		args = append(args, "--answer", a)
	}
	cmd := exec.Command(filepath.Join(f.root, "bashy"), append(args, "--complete")...)
	cmd.Env = append(os.Environ(), f.env...)
	if out, err := cmd.CombinedOutput(); err != nil {
		f.t.Fatalf("form answer: %v\n%s", err, out)
	}
}

type staged struct {
	Title, Path, Sha256, Source, Sender, Link, Store string
	Size                                             int
	StoreID                                          string `json:"store_id"`
}

type delivery struct {
	File, Sha256, To, Route, Ref, Expires, Reason string
	Delivered, Revoked                            bool
	Notified                                      *bool
	Skipped                                       []struct{ Route, Reason string }
	PermissionID                                  string `json:"permission_id"`
}

type status struct {
	Batch, Form string
	Staged      []staged
	Record      []delivery
}

func (f *fixture) status() status {
	f.t.Helper()
	var s status
	out := f.ok("status", "--json")
	if err := json.Unmarshal([]byte(out), &s); err != nil {
		f.t.Fatalf("status --json: %v\n%s", err, out)
	}
	return s
}

// stagedPath is where staged file i of the batch lives. (bashy prints paths
// under HOME as $HOME/..., so the path is not taken from the output.)
func (f *fixture) stagedPath(st status, i int) string {
	return filepath.Join(f.root, "share", st.Batch, "files", st.Staged[i].Title)
}

// gmail seeds the fake mail source: message m1 from Ada with a.pdf and
// notes.txt, message m2 with b.pdf.
func (f *fixture) gmail() {
	f.write("gmail-list.json", `{"messages":[{"id":"m1"},{"id":"m2"}]}`)
	f.write("gmail-get-m1.json", `{"id":"m1","payload":{"headers":[{"name":"Subject","value":"Reports"},{"name":"From","value":"Ada <ada@example.com>"}],
	 "parts":[{"filename":"","body":{"size":10}},
	          {"filename":"a.pdf","body":{"attachmentId":"att_a","size":18}},
	          {"filename":"notes.txt","body":{"attachmentId":"att_n","size":5}}]}}`)
	f.write("gmail-get-m2.json", `{"id":"m2","payload":{"headers":[{"name":"from","value":"Ada <ada@example.com>"}],
	 "parts":[{"mimeType":"multipart/mixed","parts":[{"filename":"b.pdf","body":{"attachmentId":"att_b","size":31}}]}]}}`)
	// Gmail returns unpadded base64url.
	f.write("att-att_a.json", `{"size":18,"data":"`+base64.RawURLEncoding.EncodeToString(pdfA)+`"}`)
	f.write("att-att_b.json", `{"size":31,"data":"`+base64.RawURLEncoding.EncodeToString(pdfB)+`"}`)
	f.write("att-att_n.json", `{"size":5,"data":"`+base64.RawURLEncoding.EncodeToString([]byte("notes"))+`"}`)
}

// client is one member's vendor assistant: it sees only that member's room
// and reads a reference through the route that issued it, as that member.
type client struct {
	f             *fixture
	vendor, email string
}

func (c client) room() string { return c.f.read("rooms/" + c.email) }

// reference is the reference in the member's latest room post.
func (c client) reference() string {
	lines := strings.Split(strings.TrimSpace(c.room()), "\n")
	last := lines[len(lines)-1]
	i := strings.LastIndex(last, ": ")
	if i < 0 {
		return ""
	}
	return last[i+2:]
}

// readRef resolves a route reference as this member at time now: the
// route serves the bytes only to the member it was issued for, before it
// expires.
func (c client) readRef(ref string, now time.Time) ([]byte, string) {
	_, tok, ok := strings.Cut(ref, "://")
	if !ok {
		return nil, "not a route reference"
	}
	meta := strings.Split(strings.TrimSpace(c.f.read("refs/"+tok+".meta")), "\n")
	if len(meta) < 2 {
		return nil, "no such reference"
	}
	if meta[0] != c.email {
		return nil, "issued for someone else"
	}
	exp, err := time.Parse(time.RFC3339, meta[1])
	if err != nil || !now.Before(exp) {
		return nil, "expired"
	}
	return []byte(c.f.read("refs/" + tok)), ""
}

func wantAll(t *testing.T, what, out string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(out, w) {
			t.Errorf("%s missing %q:\n%s", what, w, out)
		}
	}
}

// The acceptance scenario: Ada, on one vendor client, asks for the PDFs
// from her mail and shares one with her family circle; Bob, on another
// vendor client, gets a time-boxed reference in his room and reads it.
func TestE2EMailToCircleAcrossVendorClients(t *testing.T) {
	f := newFixture(t)
	f.gmail()
	f.route("lan", "ok")
	bob := client{f, "Muse", "bob@example.com"}
	carol := client{f, "Duet", "carol@example.com"}
	dan := client{f, "Spark", "dan@example.com"}

	// Ada's assistant (dots) runs the one sentence as two steps and waits.
	out := f.ok("collect", "--from", "gmail:from:ada@example.com has:attachment", "--match", "*.pdf")
	wantAll(t, "collect", out, "staged a.pdf", "staged b.pdf", "2 file(s) staged")
	if strings.Contains(out, "notes.txt") {
		t.Errorf("--match '*.pdf' staged notes.txt:\n%s", out)
	}
	out = f.ok("form", "--to", "family", "--open")
	wantAll(t, "form", out, "form f1 is waiting for the person")

	// The form: a checkbox per document with its verify line and view
	// link, a checkbox per circle and per eligible member; never the bytes.
	def := f.read("form-def.json")
	st := f.status()
	if len(st.Staged) != 2 || st.Form != "f1" {
		t.Fatalf("status = %+v", st)
	}
	a := st.Staged[0]
	if a.Title != "a.pdf" || a.Size != len(pdfA) || a.Sender != "Ada <ada@example.com>" || a.Source != "gmail:m1" {
		t.Errorf("staging entry = %+v", a)
	}
	if got, _ := os.ReadFile(f.stagedPath(st, 0)); string(got) != string(pdfA) {
		t.Errorf("staged a.pdf bytes = %q", got)
	}
	var form struct {
		Fields []struct{ ID, Label, Kind, Help string }
	}
	if err := json.Unmarshal([]byte(def), &form); err != nil {
		t.Fatalf("form definition: %v\n%s", err, def)
	}
	labels := map[string]string{}
	for _, fd := range form.Fields {
		if fd.Kind != "yes-no" {
			t.Errorf("field %s kind = %q, want yes-no", fd.ID, fd.Kind)
		}
		labels[fd.ID] = fd.Label + " | " + fd.Help
	}
	wantAll(t, "doc_1 row", labels["doc_1"], "a.pdf", "18 bytes", "sha256 "+a.Sha256, "from gmail:m1",
		"sender Ada <ada@example.com>", "[view](https://mail.google.com/")
	wantAll(t, "circle rows", labels["circle_1"]+labels["circle_2"], "Circle: family", "bob@example.com", "Circle: friend")
	wantAll(t, "member rows", labels["member_1"]+labels["member_2"], "Bob Stone <bob@example.com>", "Carol Reed <carol@example.com>")
	if len(form.Fields) != 6 {
		t.Errorf("form has %d fields, want 2 docs + 2 circles + 2 members:\n%s", len(form.Fields), def)
	}
	for _, leak := range []string{"dan@example.com", "eve@example.com", "%PDF"} {
		if strings.Contains(def, leak) {
			t.Errorf("form definition contains %q:\n%s", leak, def)
		}
	}
	// Only the circle named in the request is ticked; no document is.
	if got := f.read("form-prefill"); got != "circle_1=yes\n" {
		t.Errorf("prefill = %q, want circle_1=yes", got)
	}
	wantAll(t, "calls", f.read("calls.log"), "form open f1 --open")
	if f.read("rooms/bob@example.com") != "" {
		t.Fatal("shared before the form was submitted")
	}

	// Nothing is shared while the form is open.
	if out, code := f.run(nil, "deliver", "--timeout", "1s"); code != 1 || !strings.Contains(out, "was not submitted (nothing shared)") {
		t.Fatalf("deliver before submit: exit %d\n%s", code, out)
	}
	if f.read("rooms/bob@example.com") != "" {
		t.Fatal("shared before the form was submitted")
	}

	// Ada ticks a.pdf only and presses Share.
	f.submit("doc_1=yes")
	before := time.Now().UTC()
	out = f.ok("deliver", "--ttl", "1h")
	wantAll(t, "deliver", out, "a.pdf -> bob@example.com: shared by lan until")

	// Route choice recorded: store was not possible, lan was used.
	st = f.status()
	if len(st.Record) != 1 {
		t.Fatalf("record = %+v, want one delivery", st.Record)
	}
	d := st.Record[0]
	if !d.Delivered || d.File != "a.pdf" || d.To != "bob@example.com" || d.Route != "lan" || d.Sha256 != a.Sha256 ||
		d.Notified == nil || !*d.Notified {
		t.Errorf("delivery = %+v", d)
	}
	if len(d.Skipped) != 1 || d.Skipped[0].Route != "store" || d.Skipped[0].Reason != "not in a store" {
		t.Errorf("skipped = %+v, want store: not in a store", d.Skipped)
	}
	exp, err := time.Parse(time.RFC3339, d.Expires)
	if err != nil || exp.Before(before.Add(59*time.Minute)) || exp.After(before.Add(61*time.Minute)) {
		t.Errorf("expires = %q, want about one hour from %s", d.Expires, before.Format(time.RFC3339))
	}

	// Bob's client got the reference in his room and reads the file.
	ref := bob.reference()
	if ref != d.Ref || !strings.HasPrefix(ref, "fake-lan://") {
		t.Fatalf("bob's room reference = %q, record ref = %q", ref, d.Ref)
	}
	wantAll(t, "bob's room", f.read("rooms/bob@example.com"), "a.pdf was shared with you until "+d.Expires)
	got, why := bob.readRef(ref, time.Now())
	if why != "" || string(got) != string(pdfA) {
		t.Errorf("bob reads %q (%s), want a.pdf bytes", got, why)
	}
	// The reference is time-boxed and Bob's alone.
	if _, why := bob.readRef(ref, exp.Add(time.Second)); why != "expired" {
		t.Errorf("read after the time box: %q, want expired", why)
	}
	if _, why := carol.readRef(ref, time.Now()); why != "issued for someone else" {
		t.Errorf("carol reads bob's reference: %q", why)
	}
	// Carol (another circle), Dan (not mutual) and b.pdf (not ticked) got nothing.
	if carol.room()+dan.room() != "" {
		t.Errorf("carol or dan was notified: %q %q", carol.room(), dan.room())
	}
	if calls := f.read("calls.log"); strings.Contains(calls, "b.pdf") {
		t.Errorf("b.pdf was offered though not ticked:\n%s", calls)
	}

	// An approval is used once.
	if out, code := f.run(nil, "deliver"); code != 1 || !strings.Contains(out, "already delivered") {
		t.Errorf("second deliver: exit %d\n%s", code, out)
	}
}

// run is collect + form + deliver in one command.
func TestRunOneCommand(t *testing.T) {
	f := newFixture(t)
	f.write("fakemail/report.pdf", string(pdfA))
	f.route("sphere", "ok")
	// The person answers while run waits: here, before it starts waiting.
	f.write("form-answered", "")
	out, code := f.run(nil, "run", "--from", "cmd:fakemail inbox", "--to", "carol@example.com", "--batch", "b1")
	// The fake form store is reset by `form add`, so nothing is ticked yet.
	if code != 1 || !strings.Contains(out, "ticked no document; nothing shared") {
		t.Fatalf("run with nothing ticked: exit %d\n%s", code, out)
	}
	st := f.status()
	if st.Batch != "b1" || len(st.Staged) != 1 || st.Staged[0].Source != "fakemail:inbox" || st.Staged[0].Sender != "ada@example.com" {
		t.Errorf("status = %+v", st)
	}
	if got := f.read("form-prefill"); got != "member_2=yes\n" {
		t.Errorf("prefill = %q, want member_2=yes", got)
	}
	f.submit("doc_1=yes")
	out = f.ok("deliver", "--batch", "b1")
	wantAll(t, "deliver", out, "report.pdf -> carol@example.com: shared by sphere")
}

func TestRouteLadder(t *testing.T) {
	seed := func(t *testing.T) *fixture {
		f := newFixture(t)
		f.write("drive-search.json", `{"files":[
		 {"id":"d1","name":"plan.pdf","mimeType":"application/pdf","webViewLink":"https://drive.google.com/file/d/d1/view"},
		 {"id":"d2","name":"Plans","mimeType":"application/vnd.google-apps.folder"}]}`)
		f.write("drive-d1.bin", string(pdfB))
		f.ok("collect", "--from", "drive:plan")
		f.ok("form", "--to", "Bob", "--to", "Carol Reed")
		f.submit("doc_1=yes")
		return f
	}

	t.Run("store link when the file lives in Drive", func(t *testing.T) {
		f := seed(t)
		f.route("lan", "ok")
		f.ok("deliver", "--ttl", "2d")
		st := f.status()
		if len(st.Record) != 2 {
			t.Fatalf("record = %+v", st.Record)
		}
		for _, d := range st.Record {
			if d.Route != "store" || d.Ref != "https://drive.google.com/file/d/d1/view" || d.PermissionID != "perm_1" || len(d.Skipped) != 0 {
				t.Errorf("delivery = %+v, want the Drive link by store", d)
			}
		}
		// One read-only, expiring permission per recipient; no bytes offered to a route.
		perms := f.read("permissions.log")
		wantAll(t, "permissions", perms, `"fileId":"d1"`, `"sendNotificationEmail":false`, `"role":"reader"`, `"type":"user"`,
			`"emailAddress":"bob@example.com"`, `"emailAddress":"carol@example.com"`, `"expirationTime":"`+st.Record[0].Expires+`"`)
		if strings.Contains(f.read("calls.log"), "share-route-lan offer") {
			t.Error("a route was offered the bytes though the store link worked")
		}
	})

	t.Run("falls down the ladder and records why", func(t *testing.T) {
		f := seed(t)
		f.write("store-refuse", "")
		f.route("lan", "deny:carol@example.com")
		f.route("satellite", "ok")
		f.ok("deliver")
		got := map[string]delivery{}
		for _, d := range f.status().Record {
			got[d.To] = d
		}
		if d := got["bob@example.com"]; d.Route != "lan" || len(d.Skipped) != 1 || d.Skipped[0].Reason != "the store refused the share" {
			t.Errorf("bob = %+v, want lan after the store refused", d)
		}
		d := got["carol@example.com"]
		if d.Route != "satellite" || len(d.Skipped) != 3 {
			t.Fatalf("carol = %+v, want satellite after store, lan, sphere", d)
		}
		for i, want := range []string{"store: the store refused the share", "lan: the route cannot reach this recipient", "sphere: no share-route-sphere command registered"} {
			if got := d.Skipped[i].Route + ": " + d.Skipped[i].Reason; got != want {
				t.Errorf("skipped[%d] = %q, want %q", i, got, want)
			}
		}
	})

	t.Run("relay is last and size-capped; no route is a failure", func(t *testing.T) {
		f := seed(t)
		f.write("store-refuse", "")
		f.route("relay", "ok")
		f.route("lan", "noref")
		out, code := f.run([]string{"SHARE_DOCS_RELAY_MAX_BYTES=8"}, "deliver")
		if code != 1 {
			t.Fatalf("deliver with no usable route: exit %d\n%s", code, out)
		}
		wantAll(t, "deliver", out, "plan.pdf -> bob@example.com: no route worked; not shared")
		for _, d := range f.status().Record {
			if d.Delivered || d.Reason != "no route" || len(d.Skipped) != 5 ||
				d.Skipped[1].Reason != "the route returned no reference" ||
				d.Skipped[4].Reason != "larger than the relay cap (8 bytes)" {
				t.Errorf("delivery = %+v", d)
			}
		}
		if f.read("rooms/bob@example.com") != "" {
			t.Error("bob was notified of a file that was not shared")
		}
	})

	t.Run("relay under the cap, in the configured order", func(t *testing.T) {
		f := seed(t)
		f.route("relay", "ok")
		f.route("lan", "ok")
		f.write("notify-fail", "")
		out, code := f.run([]string{"SHARE_DOCS_ROUTES=relay lan"}, "deliver")
		if code != 0 {
			t.Fatalf("deliver: exit %d\n%s", code, out)
		}
		wantAll(t, "deliver", out, "shared, but the notification failed")
		for _, d := range f.status().Record {
			if d.Route != "relay" || d.Notified == nil || *d.Notified {
				t.Errorf("delivery = %+v, want relay with notified=false", d)
			}
		}
	})
}

// The approval covers exactly what was ticked, as it is at delivery time.
func TestApprovalIsBoundToFilesAndCurrentMembers(t *testing.T) {
	seed := func(t *testing.T) *fixture {
		f := newFixture(t)
		f.gmail()
		f.route("lan", "ok")
		f.ok("collect", "--from", "gmail:has:attachment", "--match", "*.pdf")
		return f
	}

	t.Run("no recipient chosen", func(t *testing.T) {
		f := seed(t)
		f.ok("form")
		f.submit("doc_1=yes", "doc_2=yes")
		out, code := f.run(nil, "deliver")
		if code != 1 || !strings.Contains(out, "chose no recipient") || f.read("rooms/bob@example.com") != "" {
			t.Errorf("exit %d\n%s", code, out)
		}
	})

	t.Run("the person unticks the prefilled circle and picks a member", func(t *testing.T) {
		f := seed(t)
		f.ok("form", "--to", "family")
		f.submit("doc_2=yes", "circle_1=no", "member_2=yes")
		f.ok("deliver")
		rec := f.status().Record
		if len(rec) != 1 || rec[0].File != "b.pdf" || rec[0].To != "carol@example.com" {
			t.Errorf("record = %+v, want b.pdf to carol only", rec)
		}
	})

	t.Run("a file changed after staging is refused", func(t *testing.T) {
		f := seed(t)
		f.ok("form", "--to", "family")
		st := f.status()
		if err := os.WriteFile(f.stagedPath(st, 0), []byte("swapped"), 0o644); err != nil {
			t.Fatal(err)
		}
		f.submit("doc_1=yes", "doc_2=yes")
		out, code := f.run(nil, "deliver")
		if code != 1 {
			t.Fatalf("exit %d\n%s", code, out)
		}
		wantAll(t, "deliver", out, "a.pdf: changed after it was staged; not shared", "b.pdf -> bob@example.com: shared by lan")
		if calls := f.read("calls.log"); strings.Contains(calls, "--name a.pdf") {
			t.Errorf("the changed file was offered:\n%s", calls)
		}
	})

	t.Run("a member removed after the form was made gets nothing", func(t *testing.T) {
		f := seed(t)
		f.ok("form", "--to", "family", "--to", "carol@example.com")
		f.write("members.json", strings.Replace(members,
			`"email":"bob@example.com","name":"Bob Stone","status":"active"`,
			`"email":"bob@example.com","name":"Bob Stone","status":"removed"`, 1))
		f.submit("doc_1=yes")
		f.ok("deliver")
		rec := f.status().Record
		if len(rec) != 1 || rec[0].To != "carol@example.com" {
			t.Errorf("record = %+v, want carol only", rec)
		}
	})

	t.Run("a member who joined the circle since is included", func(t *testing.T) {
		f := seed(t)
		f.ok("form", "--to", "family")
		f.write("members.json", strings.Replace(members, `"circle":"family","mutual":false}`, `"circle":"family","mutual":true}`, 1))
		f.submit("doc_1=yes")
		f.ok("deliver")
		if rec := f.status().Record; len(rec) != 2 || rec[0].To != "bob@example.com" || rec[1].To != "dan@example.com" {
			t.Errorf("record = %+v, want bob and dan (the family circle now)", rec)
		}
	})

	t.Run("a stale member list authorizes nothing", func(t *testing.T) {
		f := seed(t)
		f.ok("form", "--to", "family")
		f.write("members.json", strings.Replace(members, `"stale":false`, `"stale":true`, 1))
		f.submit("doc_1=yes")
		out, code := f.run(nil, "deliver")
		if code != 1 || !strings.Contains(out, "member list is stale") || f.read("rooms/bob@example.com") != "" {
			t.Errorf("exit %d\n%s", code, out)
		}
	})
}

func TestToNamesOneCircleOrMemberOrIsRefused(t *testing.T) {
	f := newFixture(t)
	f.write("fakemail/report.pdf", string(pdfA))
	f.ok("collect", "--from", "cmd:fakemail inbox")
	for _, tc := range []struct{ to, want string }{
		{"nobody", "no circle or member by that name (circles: family, friend; members: Bob Stone <bob@example.com>, Carol Reed <carol@example.com>)"},
		{"dan@example.com", "no circle or member by that name"}, // not mutual: not offered
	} {
		out, code := f.run(nil, "form", "--to", tc.to)
		if code != 2 || !strings.Contains(out, tc.want) {
			t.Errorf("--to %s: exit %d\n%s", tc.to, code, out)
		}
	}
	f.write("members.json", strings.Replace(members, `"name":"Carol Reed"`, `"name":"Bob Reed"`, 1))
	if out, code := f.run(nil, "form", "--to", "bob"); code != 2 || !strings.Contains(out, "matches more than one member; use the email") {
		t.Errorf("--to bob (two Bobs): exit %d\n%s", code, out)
	}
	if strings.Contains(f.read("calls.log"), "form add") {
		t.Error("a form was created for a refused --to")
	}
	f.ok("form", "--to", "FRIEND", "--to", "BOB@example.com")
	if got := f.read("form-prefill"); got != "circle_2=yes\nmember_1=yes\n" {
		t.Errorf("prefill = %q", got)
	}
	if strings.Contains(f.read("calls.log"), "--open") {
		t.Error("the form was opened without --open")
	}
}

func TestSources(t *testing.T) {
	f := newFixture(t)
	dir := filepath.Join(f.root, "in")
	os.MkdirAll(filepath.Join(dir, "sub"), 0o755)
	os.WriteFile(filepath.Join(dir, "a.pdf"), pdfA, 0o644)
	os.WriteFile(filepath.Join(dir, "skip.txt"), []byte("x"), 0o644)
	f.write("gh/tool.pdf", string(pdfB))

	f.ok("collect", "--batch", "mix", "--from", "folder:"+dir, "--match", "*.pdf")
	f.ok("collect", "--batch", "mix", "--from", "gh:acme/tool@v1.2.0", "--match", "*.pdf")
	st := f.status()
	if len(st.Staged) != 2 {
		t.Fatalf("staged = %+v", st.Staged)
	}
	if s := st.Staged[0]; s.Title != "a.pdf" || !strings.HasPrefix(s.Source, "folder:") || !strings.HasPrefix(s.Link, "file://") || s.Size != len(pdfA) {
		t.Errorf("folder entry = %+v", s)
	}
	if s := st.Staged[1]; s.Title != "tool.pdf" || s.Source != "gh:acme/tool@v1.2.0" || s.Sender != "acme/tool" ||
		s.Link != "https://github.com/acme/tool/releases/tag/v1.2.0" {
		t.Errorf("gh entry = %+v", s)
	}
	wantAll(t, "calls", f.read("calls.log"), "gh release download v1.2.0 -R acme/tool -D ", "-p *.pdf")

	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"collect", "--from", "folder:" + dir, "--match", "*.docx"}, 1, "nothing collected"},
		{[]string{"collect", "--from", "ftp://x"}, 2, "unknown source"},
		{[]string{"collect"}, 2, "collect needs --from SOURCE"},
		{[]string{"collect", "--from", "folder:" + dir, "--batch", "../x"}, 2, "invalid batch id"},
		{[]string{"deliver", "--batch", "mix"}, 1, "has no form yet"},
		{[]string{"nope"}, 2, "Usage: share-docs run"},
	} {
		if out, code := f.run(nil, tc.args...); code != tc.code || !strings.Contains(out, tc.want) {
			t.Errorf("%v: exit %d, want %d with %q\n%s", tc.args, code, tc.code, tc.want, out)
		}
	}
	if out := f.ok("--skill"); !strings.Contains(out, "name: share-docs") || !strings.Contains(out, "## Routes (cheapest first)") {
		t.Errorf("--skill:\n%s", out)
	}
}

// expire removes access whose time box ended, once, and records it.
func TestExpireRemovesAccess(t *testing.T) {
	f := newFixture(t)
	f.write("drive-search.json", `{"files":[{"id":"d1","name":"plan.pdf","mimeType":"application/pdf","webViewLink":"https://drive.google.com/file/d/d1/view"}]}`)
	f.write("drive-d1.bin", string(pdfB))
	f.write("fakemail/report.pdf", string(pdfA))
	f.route("lan", "ok")
	f.ok("collect", "--batch", "x", "--from", "drive:plan")
	f.ok("collect", "--batch", "x", "--from", "cmd:fakemail inbox")
	f.ok("form", "--to", "bob@example.com")
	f.submit("doc_1=yes", "doc_2=yes")
	f.ok("deliver", "--ttl", "0s")
	bob := client{f, "Muse", "bob@example.com"}
	if _, err := os.Stat(filepath.Join(f.fake, "refs", "lan-report.pdf-bob@example.com")); err != nil {
		t.Fatalf("lan reference missing before expire: %v", err)
	}

	out := f.ok("expire")
	wantAll(t, "expire", out, "plan.pdf -> bob@example.com: access removed", "report.pdf -> bob@example.com: access removed")
	wantAll(t, "revoked", f.read("revoked.log"), `"fileId":"d1"`, `"permissionId":"perm_1"`)
	wantAll(t, "calls", f.read("calls.log"), "google raw drive permissions delete --params", "confirm=yes",
		"share-route-lan revoke --ref fake-lan://lan-report.pdf-bob@example.com")
	if _, why := bob.readRef("fake-lan://lan-report.pdf-bob@example.com", time.Now().Add(-time.Hour)); why != "no such reference" {
		t.Errorf("read after expire: %q, want no such reference", why)
	}
	revoked := 0
	for _, d := range f.status().Record {
		if d.Revoked {
			revoked++
		}
	}
	if revoked != 2 {
		t.Errorf("revoked records = %d, want 2", revoked)
	}
	wantAll(t, "status", f.ok("status"), "access removed: plan.pdf -> bob@example.com (store)", "shared: report.pdf -> bob@example.com by lan")
	// A second expire has nothing left to remove.
	if out := f.ok("expire"); strings.Contains(out, "access removed") {
		t.Errorf("second expire removed again:\n%s", out)
	}
}
