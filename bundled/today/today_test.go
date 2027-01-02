package today

import (
	"bytes"
	"go/parser"
	"go/token"
	"html/template"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func copyRecoveryTestModule(t *testing.T, dir string) {
	t.Helper()
	script, err := os.ReadFile(filepath.Join("runner", "recover.bsh"))
	if err != nil {
		t.Fatal(err)
	}
	_, code, ok := bytes.Cut(script, []byte("~~~go\n"))
	if !ok {
		t.Fatal("missing helper fence")
	}
	code, _, ok = bytes.Cut(code, []byte("\nfunc main()"))
	if !ok {
		t.Fatal("missing helper main")
	}
	if err := os.WriteFile(filepath.Join(dir, "recovery_helper.go"), code, 0600); err != nil {
		t.Fatal(err)
	}
	shim := `package main
import ("errors"; "path/filepath")
func recoverLegacyToday(old,current string)([]string,error){
 if _,err:=recoverLegacyTodayAt(old,filepath.Dir(current),filepath.Base(current));err!=nil{return nil,err}
 notices,valid,err:=readRecoveryMark(old,current);if err!=nil{return nil,err};if !valid{return nil,errors.New("invalid recovery record")};return notices,nil
}
`
	if err := os.WriteFile(filepath.Join(dir, "recovery_testshim.go"), []byte(shim), 0600); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"go.mod", "recovery/recovery.go", "recovery/verify_other.go", "recovery/verify_windows.go"} {
		data, err := os.ReadFile(filepath.Join("runner", filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		dest := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dest, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTodaySkill(t *testing.T) {
	script, err := os.ReadFile("runner/engine.bsh")
	if err != nil {
		t.Fatal(err)
	}
	_, code, ok := bytes.Cut(script, []byte("~~~go\n"))
	if !ok {
		t.Fatal("missing Go fence")
	}
	code, _, ok = bytes.Cut(code, []byte("\n~~~"))
	if !ok {
		t.Fatal("unterminated Go fence")
	}
	dir := t.TempDir()
	copyRecoveryTestModule(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "main.go"), code, 0600); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"testdata/contract_test.go", "testdata/today.json"} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(file)), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("go", "test", "main.go", "recovery_helper.go", "recovery_testshim.go", "contract_test.go")
	cmd.Dir = dir
	templates, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	cmd.Env = append(os.Environ(), "HOME="+t.TempDir(), "GOWORK=off", "BASHY_TODAY_TEMPLATE_DIR="+templates)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// The default page.html is the person's web view on dhnt.io (today --html);
// it must render the document shape and stay script-free for the sandbox.
func TestDefaultPageRenders(t *testing.T) {
	tmpl, err := template.ParseFiles("page.html")
	if err != nil {
		t.Fatal(err)
	}
	doc := map[string]any{
		"Stats": "cpu 12% · quota left 37.3% · 2 decisions", "Links": []map[string]string{{"Label": "All apps", "URL": "https://example.invalid/apps"}},
		"Limited": false, "CaughtUp": "You are caught up.", "Updating": []string{"inbox --json"},
		"Sections": []map[string]any{{"Title": "Work", "Items": []map[string]any{{
			"Title": "3 new todos", "Summary": "1 blocked.", "Next": "bashy todo list",
			"Answers": []map[string]any{}}}}},
	}
	var out bytes.Buffer
	if err := tmpl.Execute(&out, doc); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`<p class="stats">cpu 12% · quota left 37.3% · 2 decisions</p>`, `href="https://example.invalid/apps"`, ">All apps</a>", "<h2>Work</h2>", "3 new todos", "<code>bashy todo list</code>", "Still updating, shown from your last look: inbox --json"} {
		if !bytes.Contains(out.Bytes(), []byte(want)) {
			t.Fatalf("page missing %q:\n%s", want, out.String())
		}
	}
	if bytes.Contains(out.Bytes(), []byte("<script")) {
		t.Fatal("the default page must not need scripts")
	}
}

// A-10: bashy today --json (dhnt.today/v1) and the hosted copy contain no chat
// text, even when the sandbox home holds assistant chat transcripts.
func TestRecordCarriesNoChat(t *testing.T) {
	script, err := os.ReadFile("runner/engine.bsh")
	if err != nil {
		t.Fatal(err)
	}
	_, code, ok := bytes.Cut(script, []byte("~~~go\n"))
	if !ok {
		t.Fatal("missing Go fence")
	}
	code, _, ok = bytes.Cut(code, []byte("\n~~~"))
	if !ok {
		t.Fatal("unterminated Go fence")
	}
	dir := t.TempDir()
	copyRecoveryTestModule(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "main.go"), code, 0600); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"testdata/contract_test.go", "testdata/no_chat_test.go", "testdata/today.json"} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(file)), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("go", "test", "-v", "-run", "TestRecordCarriesNoChat", "main.go", "recovery_helper.go", "recovery_testshim.go", "contract_test.go", "no_chat_test.go")
	cmd.Dir = dir
	templates, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	cmd.Env = append(os.Environ(), "HOME="+t.TempDir(), "GOWORK=off", "BASHY_TODAY_TEMPLATE_DIR="+templates)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// A-215: bashy today --json never emits caught_up beside open needs_you
// questions, and restores caught_up when no needs_you items are open.
func TestTodayCaughtUpOmitsOpenQuestions(t *testing.T) {
	script, err := os.ReadFile("runner/engine.bsh")
	if err != nil {
		t.Fatal(err)
	}
	_, code, ok := bytes.Cut(script, []byte("~~~go\n"))
	if !ok {
		t.Fatal("missing Go fence")
	}
	code, _, ok = bytes.Cut(code, []byte("\n~~~"))
	if !ok {
		t.Fatal("unterminated Go fence")
	}
	dir := t.TempDir()
	copyRecoveryTestModule(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "main.go"), code, 0600); err != nil {
		t.Fatal(err)
	}
	testSrc := `package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestTodayCaughtUpOmitsOpenQuestions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BASHY_HOME", "")
	t.Setenv("BASHY_AGENT", "owner")
	now, _ := time.Parse(time.RFC3339, "2026-12-30T16:00:00Z")

	withOpen := func(args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		switch {
		case joined == "sprint agenda --json":
			return []byte(` + "`" + `{"result":{"needs":{"count":2,"severity":"red","line":"2 approvals wait","approvals":2,"newest_approval":{"id":"req-1","title":"Ship release"}}}}` + "`" + `), nil
		case joined == "approve list --json":
			return []byte(` + "`" + `{"approvals":[]}` + "`" + `), nil
		case joined == "profile show --json":
			return []byte(` + "`" + `{"profile":{"id":"p-owner"}}` + "`" + `), nil
		case strings.HasPrefix(joined, "feed read --json"), strings.HasPrefix(joined, "apps wish match --json"), joined == "apps orders --json", joined == "chat read --json":
			return []byte("[]"), nil
		}
		return []byte("{}"), nil
	}
	var out bytes.Buffer
	if err := run([]string{"--json"}, &out, withOpen, now); err != nil {
		t.Fatal(err)
	}
	var doc document
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.CaughtUp != "" {
		t.Fatalf("caught_up = %q while needs_you has open questions; want empty", doc.CaughtUp)
	}
	out.Reset()
	if err := run(nil, &out, withOpen, now); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(out.String()), "caught up") {
		t.Fatalf("terminal view shows caught up beside open questions:\n%s", out.String())
	}

	withoutOpen := func(args ...string) ([]byte, error) {
		if strings.Join(args, " ") == "sprint agenda --json" {
			return []byte(` + "`" + `{"result":{"needs":{"count":0,"severity":"none"}}}` + "`" + `), nil
		}
		return withOpen(args...)
	}
	out.Reset()
	if err := run([]string{"--json"}, &out, withoutOpen, now); err != nil {
		t.Fatal(err)
	}
	doc = document{}
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Limited {
		t.Fatalf("unexpected Limited=true when all reads succeeded: %s", doc.LimitedReason)
	}
	if doc.CaughtUp == "" {
		t.Fatal("caught_up is empty when no needs_you questions are open")
	}

	// Pending reads cannot establish that the owner has nothing to do.
	oldSpawn := spawnRefresh
	defer func() { spawnRefresh = oldSpawn }()
	spawnRefresh = func(string, string) (int, error) { return 0, errUpdating }
	out.Reset()
	if err := run([]string{"--json"}, &out, func(args ...string) ([]byte, error) {
		if strings.Join(args, " ") == "sprint agenda --json" {
			return nil, errUpdating
		}
		return withoutOpen(args...)
	}, now); err != nil {
		t.Fatal(err)
	}
	doc = document{}
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil || len(doc.Updating) == 0 || doc.CaughtUp != "" {
		t.Fatalf("pending agenda: updating=%v caught_up=%q err=%v", doc.Updating, doc.CaughtUp, err)
	}

	// Must 4: no "caught up" beside limited or refused reads (fresh home, no cache).
	refusedHome := t.TempDir()
	t.Setenv("HOME", refusedHome)
	t.Setenv("USERPROFILE", refusedHome)
	withRefused := func(args ...string) ([]byte, error) {
		switch strings.Join(args, " ") {
		case "sprint agenda --json":
			return nil, errors.New("exit status 126: refused by the gateway cap")
		case "inbox --json":
			return nil, errors.New("exit status 126: refused by the gateway cap")
		}
		return withoutOpen(args...)
	}
	out.Reset()
	if err := run([]string{"--json"}, &out, withRefused, now); err != nil {
		t.Fatal(err)
	}
	doc = document{}
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	if !doc.Limited {
		t.Fatal("expected Limited=true when reads are refused")
	}
	if doc.CaughtUp != "" {
		t.Fatalf("caught_up = %q while Limited=true (refused reads); want empty", doc.CaughtUp)
	}
	out.Reset()
	if err := run(nil, &out, withRefused, now); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(out.String()), "caught up") {
		t.Fatalf("terminal view shows caught up beside limited/refused reads:\n%s", out.String())
	}
	out.Reset()
	if err := run([]string{"--html"}, &out, withRefused, now); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(out.String()), "caught up") {
		t.Fatalf("html view shows caught up beside limited/refused reads:\n%s", out.String())
	}

	// When sprint agenda is still updating, pending approvals from approve list must still appear.
	pendingHome := t.TempDir()
	t.Setenv("HOME", pendingHome)
	t.Setenv("USERPROFILE", pendingHome)
	out.Reset()
	if err := run([]string{"--json"}, &out, func(args ...string) ([]byte, error) {
		switch strings.Join(args, " ") {
		case "sprint agenda --json":
			return nil, errUpdating
		case "approve list --json":
			return []byte(` + "`" + `{"approvals":[{"id":"req-blue","created":"2026-12-30T15:55:00Z","prompt":"Paint widget blue?","need":{"title":"Paint widget blue?","recommend":"blue"}}]}` + "`" + `), nil
		}
		return withoutOpen(args...)
	}, now); err != nil {
		t.Fatal(err)
	}
	doc = document{}
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	var gotApproval bool
	for _, s := range doc.Sections {
		if s.ID != "needs_you" {
			continue
		}
		for _, it := range s.Items {
			if it.ID == "approve:req-blue" && strings.Contains(it.Title, "Paint widget blue?") && it.Next == "bashy approve show req-blue" {
				gotApproval = true
			}
		}
	}
	if !gotApproval {
		t.Fatalf("pending approval missing while sprint agenda is updating: %s", out.String())
	}
}
`
	if err := os.WriteFile(filepath.Join(dir, "caught_up_test.go"), []byte(testSrc), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "test", "-v", "-run", "TestTodayCaughtUpOmitsOpenQuestions", "main.go", "recovery_helper.go", "recovery_testshim.go", "caught_up_test.go")
	cmd.Dir = dir
	templates, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	cmd.Env = append(os.Environ(), "HOME="+t.TempDir(), "GOWORK=off", "BASHY_TODAY_TEMPLATE_DIR="+templates)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// TestTodayEngineImportsStandardLibrary keeps the engine eligible for the Go program cache.
func TestTodayEngineImportsStandardLibrary(t *testing.T) {
	script, err := os.ReadFile("runner/engine.bsh")
	if err != nil {
		t.Fatal(err)
	}
	_, code, ok := bytes.Cut(script, []byte("~~~go\n"))
	if !ok {
		t.Fatal("missing Go fence")
	}
	code, _, ok = bytes.Cut(code, []byte("\n~~~"))
	if !ok {
		t.Fatal("unterminated Go fence")
	}
	parsed, err := parser.ParseFile(token.NewFileSet(), "engine.go", code, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("go", "list", "std").Output()
	if err != nil {
		t.Fatal(err)
	}
	std := map[string]bool{}
	for _, v := range strings.Fields(string(out)) {
		std[v] = true
	}
	for _, v := range parsed.Imports {
		p, err := strconv.Unquote(v.Path.Value)
		if err != nil {
			t.Fatal(err)
		}
		if !std[p] {
			t.Errorf("engine imports nonstandard package %s", p)
		}
	}
}

// A-262: a store read from its saved copy is one notice on the rendered page,
// with the saved messages still there.
func TestBriefShowsStaleStore(t *testing.T) {
	script, err := os.ReadFile("runner/engine.bsh")
	if err != nil {
		t.Fatal(err)
	}
	_, code, ok := bytes.Cut(script, []byte("~~~go\n"))
	if !ok {
		t.Fatal("missing Go fence")
	}
	code, _, ok = bytes.Cut(code, []byte("\n~~~"))
	if !ok {
		t.Fatal("unterminated Go fence")
	}
	dir := t.TempDir()
	copyRecoveryTestModule(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "main.go"), code, 0600); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"testdata/contract_test.go", "testdata/store_notice_test.go", "testdata/today.json"} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.Base(file)), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("go", "test", "-count=1", "-v", "-run", "TestStaleStoreNotice", "main.go", "recovery_helper.go", "recovery_testshim.go", "contract_test.go", "store_notice_test.go")
	cmd.Dir = dir
	templates, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	cmd.Env = append(os.Environ(), "HOME="+t.TempDir(), "GOWORK=off", "BASHY_TODAY_TEMPLATE_DIR="+templates)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Logf("%s", out)
}
