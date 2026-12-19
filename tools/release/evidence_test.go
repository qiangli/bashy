package main

// Port of scripts/test-local-release-evidence.py; same fixtures, same
// assertions (a Python KeyError is an error IsKeyError recognises).

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestMain lets the test binary stand in for `go` in the collect fixture.
func TestMain(m *testing.M) {
	if os.Getenv("RELEASE_FAKE_GO") == "1" {
		os.Exit(fakeGo())
	}
	os.Exit(m.Run())
}

func fakeGo() int {
	if !reflect.DeepEqual(os.Args[1:], []string{"list", "-mod=readonly", "-m", "-json", "all"}) {
		fmt.Fprintln(os.Stderr, "unexpected go arguments:", os.Args[1:])
		return 3
	}
	if os.Getenv("CHECK_GOWORK") == "1" && os.Getenv("GOWORK") != "off" {
		fmt.Fprintln(os.Stderr, "collect must isolate module graph from parent go.work")
		return 3
	}
	cwd, _ := os.Getwd()
	data, err := os.ReadFile(filepath.Join(cwd, "go.mod"))
	if err != nil {
		return 3
	}
	module := strings.Fields(strings.SplitN(string(data), "\n", 2)[0])[1]
	entries := []map[string]any{
		{"Path": module, "Main": true, "Dir": cwd, "GoMod": filepath.Join(cwd, "go.mod")},
		{"Path": "example.org/downloaded", "Version": "v1.2.0", "GoMod": os.Getenv("FAKE_CACHED_MOD"), "Sum": "h1:dl=", "GoModSum": "h1:dlmod="},
		{"Path": "example.org/pruned", "Version": "v0.4.0", "Indirect": true, "GoModSum": "h1:prunedmod="},
		{"Path": "example.org/replaced", "Version": "v0.1.0", "Indirect": true, "GoModSum": "h1:replacedmod=",
			"Replace": map[string]any{"Path": "example.org/fork", "Version": "v0.1.1"}},
	}
	for _, e := range entries {
		b, _ := json.Marshal(e)
		fmt.Println(string(b))
	}
	return 0
}

type receiptFixture struct {
	root   string
	now    time.Time
	commit string
	record Object
}

func newReceiptFixture(t *testing.T) *receiptFixture {
	t.Helper()
	f := &receiptFixture{root: t.TempDir(), now: time.Now().UTC().Truncate(time.Microsecond), commit: strings.Repeat("a", 40)}
	for _, name := range lockedFiles {
		write(t, filepath.Join(f.root, name), name)
	}
	graphs := []any{}
	for _, name := range []string{"bashy", "outpost", "yoke"} {
		graphs = append(graphs, Object{{"module", "github.com/qiangli/" + name},
			{"locks", Object{{"go.mod", strings.Repeat("b", 64)}, {"go.sum", strings.Repeat("c", 64)}}},
			{"modules", []any{Object{{"path", "example.org/dependency"}, {"version", "v1.0.0"}, {"go_mod_sha256", strings.Repeat("d", 64)}}}}})
	}
	locks := Object{}
	for _, n := range lockedFiles {
		sum, err := Digest(filepath.Join(f.root, n))
		if err != nil {
			t.Fatal(err)
		}
		locks = append(locks, KV{n, sum})
	}
	sum, _ := canonicalDigest(graphs)
	f.record = Object{{"schema", EvidenceSchema}, {"commit", f.commit}, {"generated_at", ISOFormat(f.now)},
		{"locks", locks},
		{"license", Object{{"verdict", "pass"}, {"reports", Object{{"license.json", strings.Repeat("e", 64)}}}}},
		{"govulncheck", Object{{"verdict", "pass"}, {"reports", Object{{"scan.json", strings.Repeat("f", 64)}}}, {"database_modified", ISOFormat(f.now.Add(-24 * time.Hour))}}},
		{"module_graphs", graphs}, {"module_graphs_sha256", sum}}
	return f
}

// deepCopy clones a decoded JSON value so fixtures can be mutated freely.
func deepCopy(v any) any {
	switch t := v.(type) {
	case Object:
		out := make(Object, len(t))
		for i, kv := range t {
			out[i] = KV{kv.Key, deepCopy(kv.Val)}
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = deepCopy(x)
		}
		return out
	}
	return v
}

func (f *receiptFixture) check() error { return VerifyReceipt(f.record, f.root, f.commit, f.now) }

func (f *receiptFixture) set(path []string, val any) {
	f.record = setPath(f.record, path, val).(Object)
}

// setPath sets (or with val == deleteKey removes) a nested key; an int-looking
// segment indexes a list.
type deleteMarker struct{}

var deleteKey = deleteMarker{}

func setPath(v any, path []string, val any) any {
	if len(path) == 0 {
		return val
	}
	switch t := v.(type) {
	case Object:
		cur, _ := t.Get(path[0])
		if len(path) == 1 && val == deleteKey {
			var out Object
			for _, kv := range t {
				if kv.Key != path[0] {
					out = append(out, kv)
				}
			}
			return out
		}
		return t.With(path[0], setPath(cur, path[1:], val))
	case []any:
		var i int
		fmt.Sscan(path[0], &i)
		if i < 0 {
			i += len(t)
		}
		out := append([]any{}, t...)
		out[i] = setPath(out[i], path[1:], val)
		return out
	}
	panic("bad path")
}

func (f *receiptFixture) graphs() []any {
	g, _ := f.record.Get("module_graphs")
	return g.([]any)
}

func (f *receiptFixture) reseal() {
	sum, _ := canonicalDigest(f.graphs())
	f.set([]string{"module_graphs_sha256"}, sum)
}

func (f *receiptFixture) appendModule(row Object) {
	g := f.graphs()
	modules, _ := g[0].(Object).Get("modules")
	f.set([]string{"module_graphs", "0", "modules"}, append(append([]any{}, modules.([]any)...), row))
}

func (f *receiptFixture) lastModule(row Object) {
	f.set([]string{"module_graphs", "0", "modules", "-1"}, row)
}

func mustFail(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("verify passed, want a failure")
	}
	if IsKeyError(err) {
		t.Fatalf("got KeyError %v, want ValueError", err)
	}
}

func mustPass(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func with(o Object, kv ...any) Object {
	out := append(Object{}, o...)
	for i := 0; i+1 < len(kv); i += 2 {
		out = out.With(kv[i].(string), kv[i+1])
	}
	return out
}

func TestCurrentExactReceiptPasses(t *testing.T) {
	mustPass(t, newReceiptFixture(t).check())
}

func TestSourceLockTamperingFails(t *testing.T) {
	f := newReceiptFixture(t)
	for _, name := range lockedFiles {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(f.root, name)
			original, _ := os.ReadFile(path)
			write(t, path, "changed")
			mustFail(t, f.check())
			write(t, path, string(original))
		})
	}
}

func TestWrongCommitOrFailedGateFails(t *testing.T) {
	f := newReceiptFixture(t)
	original := deepCopy(f.record).(Object)
	for _, key := range []string{"commit", "license", "govulncheck"} {
		t.Run(key, func(t *testing.T) {
			f.record = deepCopy(original).(Object)
			if key == "commit" {
				f.set([]string{key}, strings.Repeat("b", 40))
			} else {
				f.set([]string{key, "verdict"}, "fail")
			}
			mustFail(t, f.check())
		})
	}
}

func TestVulnerabilityOverrideVerdictIsRejected(t *testing.T) {
	f := newReceiptFixture(t)
	override := Object{{"reason", "disclosed advisories"}, {"by", "operator"}, {"sha256", strings.Repeat("1", 64)},
		{"overridden", Object{{"yoke", []any{"GO-2026-6859"}}}}}
	f.set([]string{"govulncheck", "verdict"}, "override")
	f.set([]string{"govulncheck", "override"}, override)
	mustFail(t, f.check())
	f.set([]string{"govulncheck"}, Object{{"verdict", "pass"}, {"reports", Object{{"scan.json", strings.Repeat("f", 64)}}},
		{"database_modified", ISOFormat(f.now.Add(-24 * time.Hour))}})
	f.set([]string{"license", "verdict"}, "override")
	mustFail(t, f.check())
}

func TestOldFutureMissingDatabaseDateFails(t *testing.T) {
	f := newReceiptFixture(t)
	for _, date := range []time.Time{f.now.Add(-8 * 24 * time.Hour), f.now.Add(time.Second)} {
		f.set([]string{"govulncheck", "database_modified"}, ISOFormat(date))
		mustFail(t, f.check())
	}
	f.set([]string{"govulncheck", "database_modified"}, deleteKey)
	if err := f.check(); !IsKeyError(err) {
		t.Fatalf("err = %v, want KeyError", err)
	}
}

func TestOldDatabasePassesOnlyWhenItMatchesUpstream(t *testing.T) {
	f := newReceiptFixture(t)
	old := ISOFormat(f.now.Add(-12 * 24 * time.Hour))
	f.set([]string{"govulncheck", "database_modified"}, old)
	f.set([]string{"govulncheck", "database_upstream_modified"}, ISOFormat(f.now.Add(-11*24*time.Hour)))
	mustFail(t, f.check())
	f.set([]string{"govulncheck", "database_upstream_modified"}, old)
	mustPass(t, f.check())
	future := ISOFormat(f.now.Add(time.Second))
	f.set([]string{"govulncheck", "database_modified"}, future)
	f.set([]string{"govulncheck", "database_upstream_modified"}, future)
	mustFail(t, f.check())
}

func TestPrunedModuleWithoutAnyLockIsRecordedNotRequired(t *testing.T) {
	f := newReceiptFixture(t)
	row := Object{{"path", "example.org/outside-build"}, {"version", "v0.9.0"}, {"main", false},
		{"go_mod_downloaded", false}, {"go_mod_sum", ""}, {"sum", ""}, {"go_mod_pruned", true}}
	f.appendModule(row)
	f.reseal()
	mustPass(t, f.check())
	f.lastModule(with(row, "sum", "h1:zip-hash-only="))
	f.reseal()
	mustPass(t, f.check())
	for i, bad := range []Object{with(row, "go_mod_sum", "h1:x="), with(row, "go_sum_sha256", strings.Repeat("e", 64)),
		with(row, "go_mod_pruned", "yes"), with(row, "go_mod_downloaded", true, "go_mod_sha256", strings.Repeat("d", 64))} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			f.lastModule(bad)
			f.reseal()
			mustFail(t, f.check())
		})
	}
}

func TestTransitiveGraphTamperingFails(t *testing.T) {
	f := newReceiptFixture(t)
	f.set([]string{"module_graphs", "1", "modules", "0", "version"}, "v2.0.0")
	mustFail(t, f.check())
}

func TestMissingTransitiveLockFails(t *testing.T) {
	f := newReceiptFixture(t)
	f.set([]string{"module_graphs", "1", "modules", "0", "go_mod_sha256"}, deleteKey)
	f.reseal()
	mustFail(t, f.check())
}

func TestUndownloadedModuleVerifyGuards(t *testing.T) {
	f := newReceiptFixture(t)
	unfetched := Object{{"path", "example.org/pruned"}, {"version", "v0.4.0"}, {"main", false}, {"go_mod_downloaded", false},
		{"go_mod_sum", "h1:pruned="}}
	f.appendModule(unfetched)
	f.reseal()
	mustPass(t, f.check())
	for i, bad := range []Object{
		with(unfetched, "main", true),
		with(unfetched, "go_mod_sha256", strings.Repeat("d", 64)),
		with(unfetched, "go_mod_downloaded", "no"),
		{{"path", "example.org/pruned"}, {"version", "v0.4.0"}, {"go_mod_sum", "h1:pruned="}, {"go_mod_downloaded", nil}},
		{{"path", "example.org/pruned"}, {"version", "v0.4.0"}, {"go_mod_sum", "h1:pruned="}, {"go_mod_sha256", "not-downloaded"}},
		{{"path", "example.org/pruned"}, {"version", "v0.4.0"}, {"go_mod_sum", "h1:pruned="}, {"go_mod_sha256", nil}},
	} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			f.lastModule(bad)
			f.reseal()
			mustFail(t, f.check())
		})
	}
}

func TestUndownloadedModuleRequiresH1GoModSum(t *testing.T) {
	f := newReceiptFixture(t)
	row := Object{{"path", "example.org/pruned"}, {"version", "v0.4.0"}, {"main", false}, {"go_mod_downloaded", false}}
	f.appendModule(with(row, "go_mod_sum", "h1:pruned="))
	f.reseal()
	mustPass(t, f.check())
	for _, bad := range []any{nil, "", "h1:", "sha256:abc", "abc=", Int("7")} {
		t.Run(fmt.Sprint(bad), func(t *testing.T) {
			f.lastModule(with(row, "go_mod_sum", bad))
			f.reseal()
			mustFail(t, f.check())
		})
	}
	f.lastModule(row)
	f.reseal()
	mustFail(t, f.check())
}

func gitEnv() []string {
	return append(os.Environ(), "GIT_AUTHOR_NAME=Fixture", "GIT_AUTHOR_EMAIL=fixture@example.invalid",
		"GIT_COMMITTER_NAME=Fixture", "GIT_COMMITTER_EMAIL=fixture@example.invalid",
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = gitEnv()
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

func requireGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
}

func TestCollectRecordsUndownloadedModulesHonestly(t *testing.T) {
	requireGit(t)
	f := newReceiptFixture(t)
	work := t.TempDir()
	cachedMod := filepath.Join(work, "modcache", "downloaded.mod")
	write(t, cachedMod, "module example.org/downloaded\n\ngo 1.27\n")
	var scopes []string
	for _, name := range []string{"bashy", "outpost", "yoke"} {
		scope := f.root
		if name != "bashy" {
			scope = filepath.Join(work, "siblings", name)
		}
		write(t, filepath.Join(scope, "go.mod"), fmt.Sprintf("module github.com/qiangli/%s\n\ngo 1.27\n", name))
		write(t, filepath.Join(scope, "go.sum"), "example.org/downloaded v1.2.0/go.mod h1:test=\n")
		scopes = append(scopes, scope)
	}
	git(t, f.root, "init", "-q", "-b", "main")
	git(t, f.root, "add", ".")
	git(t, f.root, "commit", "-qm", "frozen candidate")
	commit := git(t, f.root, "rev-parse", "HEAD")
	reports := filepath.Join(work, "reports")
	write(t, filepath.Join(reports, "govulncheck", "bashy.govulncheck.json"),
		MustDumps(Object{{"config", Object{{"db_last_modified", ISOFormat(f.now.Add(-2 * time.Hour))}}}}, DumpOptions{})+"\n")
	write(t, filepath.Join(reports, "license", "license.json"), `{"status":"pass"}`+"\n")
	bin := filepath.Join(work, "bin")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	goName := "go"
	if runtime.GOOS == "windows" {
		goName = "go.exe"
	}
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, goName), data, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RELEASE_FAKE_GO", "1")
	t.Setenv("FAKE_CACHED_MOD", cachedMod)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GOVULNDB_INDEX", "http://127.0.0.1:0/unreachable")
	receipt := filepath.Join(work, "evidence.json")
	cmd := []string{"evidence", "collect", receipt, "--root", f.root, "--reports", reports}
	for _, scope := range scopes {
		cmd = append(cmd, "--scope", scope)
	}
	if code := run(cmd); code != 0 {
		t.Fatalf("collect exit %d", code)
	}
	t.Setenv("CHECK_GOWORK", "1")
	t.Setenv("GOWORK", "auto")
	if code := run(cmd); code != 0 {
		t.Fatalf("collect (GOWORK=auto) exit %d", code)
	}
	if code := run([]string{"evidence", "verify", receipt, "--root", f.root, "--commit", commit}); code != 0 {
		t.Fatalf("verify exit %d", code)
	}
	collected, err := loadJSONObject(receipt)
	if err != nil {
		t.Fatal(err)
	}
	wantMod, _ := Digest(cachedMod)
	graphs, _ := collected.Get("module_graphs")
	for _, g := range graphs.([]any) {
		modules, _ := g.(Object).Get("modules")
		byPath := map[string]Object{}
		for _, m := range modules.([]any) {
			p, _ := m.(Object).Get("path")
			byPath[p.(string)] = m.(Object)
		}
		downloaded := byPath["example.org/downloaded"]
		if v, _ := downloaded.Get("go_mod_sha256"); v != wantMod {
			t.Fatalf("downloaded go_mod_sha256 = %v, want %s", v, wantMod)
		}
		if downloaded.Has("go_mod_downloaded") {
			t.Fatal("downloaded module carries go_mod_downloaded")
		}
		for _, name := range []string{"example.org/pruned", "example.org/replaced"} {
			if v, ok := byPath[name].Get("go_mod_downloaded"); !ok || v != false {
				t.Fatalf("%s go_mod_downloaded = %v", name, v)
			}
			if byPath[name].Has("go_mod_sha256") || byPath[name].Has("go_sum_sha256") {
				t.Fatalf("%s carries a lock digest", name)
			}
		}
		if v, _ := byPath["example.org/replaced"].Get("replacement"); !pyEqual(v, Object{{"Path", "example.org/fork"}, {"Version", "v0.1.1"}}) {
			t.Fatalf("replacement = %v", v)
		}
	}
}

func TestCollectRecordsUpstreamIndexTime(t *testing.T) {
	modified := "2026-11-11T00:00:00Z"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"modified":"`+modified+`"}`)
	}))
	defer server.Close()
	t.Setenv("GOVULNDB_INDEX", server.URL)
	got := upstreamDatabaseModified()
	if got == nil || ISOFormat(*got) != "2026-11-11T00:00:00+00:00" {
		t.Fatalf("upstream = %v", got)
	}
	t.Setenv("GOVULNDB_INDEX", "http://127.0.0.1:0/unreachable")
	if upstreamDatabaseModified() != nil {
		t.Fatal("unreachable index must record nothing")
	}
}

func TestDistributionBindsExactSourceAndEachAsset(t *testing.T) {
	f := newReceiptFixture(t)
	asset := filepath.Join(f.root, "asset.bin")
	write(t, asset, "reviewed artifact")
	directory := filepath.Join(f.root, "dist")
	target := filepath.Join(directory, "asset.bin")
	write(t, target, "reviewed artifact")
	sum, _ := Digest(asset)
	f.set([]string{"distribution"}, Object{{"schema", "bashy-dist-v1"}, {"source_sha", f.commit},
		{"assets", []any{Object{{"name", "asset.bin"}, {"sha256", sum}, {"size", int64(len("reviewed artifact"))}}}}})
	mustPass(t, VerifyDistribution(f.record, directory))
	write(t, target, "changed artifact")
	mustFail(t, VerifyDistribution(f.record, directory))
	write(t, target, "reviewed artifact")
	f.set([]string{"distribution", "source_sha"}, strings.Repeat("b", 40))
	mustFail(t, VerifyDistribution(f.record, directory))
}

func TestBindInventory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "independence.json")
	rec := Object{{"commit", "abc"}}
	if _, err := bindInventory(rec, path); err == nil {
		t.Fatal("missing distribution inventory accepted")
	}
	if err := os.WriteFile(path, []byte(`{"schema":"bashy.independence.v1","candidate":"abc","scope":"release","counts":{"L1":0,"L2":3,"L3":0}}`), 0600); err != nil {
		t.Fatal(err)
	}
	bound, err := bindInventory(rec, path)
	if err != nil {
		t.Fatal(err)
	}
	v, ok := bound.Get("independence")
	if !ok {
		t.Fatal("inventory omitted")
	}
	got, _ := v.(Object).Get("sha256")
	want, err := Digest(path)
	if err != nil || got != want {
		t.Fatalf("%v want %s (%v)", got, want, err)
	}
	if _, err := bindInventory(Object{{"commit", "def"}}, path); err == nil {
		t.Fatal("wrong candidate accepted")
	}
}
