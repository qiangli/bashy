package agentos

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/gomod"
	"github.com/qiangli/yoke/pkg/policy/coord"
	"github.com/qiangli/yoke/pkg/shape/slot"
)

const firstPack = "v0.1.0"
const secondPack = "v0.2.0"

type packFixture struct {
	t                 *testing.T
	root, hashes, exe string
}

func packCheck(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func newPackFixture(t *testing.T) *packFixture {
	dir, err := os.MkdirTemp(os.Getenv("HOME"), ".pack-test-")
	packCheck(t, err)
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("BASHY_HOME", dir)
	t.Setenv("HOME", dir)
	f := &packFixture{t, filepath.Join(dir, "yoke"), filepath.Join(dir, "modules"), "yoke"}
	if runtime.GOOS == "windows" {
		f.exe += ".exe"
	}
	old := yokeStore
	t.Cleanup(func() { yokeStore = old })
	yokeStore.Run = func(_ context.Context, _ string, env []string, args ...string) ([]byte, error) {
		spec := args[len(args)-1]
		prefix := fleet.PackHashes + "@"
		if !strings.HasPrefix(spec, prefix) || !slices.Contains(env, "GOPROXY=off") {
			t.Fatalf("unexpected module request %v", args)
		}
		v := strings.TrimPrefix(spec, prefix)
		return json.Marshal(gomod.Info{Path: fleet.PackHashes, Version: v, Dir: filepath.Join(f.hashes, v), Sum: "h1:fixture"})
	}
	return f
}

func (f *packFixture) file(path string, data []byte) {
	packCheck(f.t, os.MkdirAll(filepath.Dir(path), 0700))
	packCheck(f.t, os.WriteFile(path, data, 0600))
}

func (f *packFixture) stage(v, commands string, program []byte) {
	files := map[string][]byte{"manifest.json": []byte(fmt.Sprintf(`{"version":%q,"interface":1,"commands":%s,"future":true}`, v, commands))}
	if program != nil {
		files[f.exe] = program
	}
	for name, data := range files {
		f.file(filepath.Join(f.root, "incoming", v, name), data)
		f.file(filepath.Join(f.hashes, v, runtime.GOOS+"-"+runtime.GOARCH, name+".sha256"), []byte(fmt.Sprintf("%x", sha256.Sum256(data))))
	}
}

func (f *packFixture) install(v, commands string, program []byte) {
	f.t.Helper()
	f.stage(v, commands, program)
	packCheck(f.t, yokeStore.Update(f.t.Context(), v))
}

func (f *packFixture) refuse(v, reason string) {
	f.t.Helper()
	err := yokeStore.Update(f.t.Context(), v)
	if err == nil || !strings.Contains(err.Error(), reason) {
		f.t.Fatalf("want refusal containing %q, got %v", reason, err)
	}
	if p := yokeStore.Packs("")[0]; p.Version != firstPack || p.Problem != "" {
		f.t.Fatalf("old selection lost: %+v", p)
	}
}

func TestYokePackInterface(t *testing.T) {
	f := newPackFixture(t)
	f.install(firstPack, "[]", nil)
	f.stage(secondPack, "[]", nil)
	b := []byte(`{"version":"v0.2.0","commands":[],"interface":2}`)
	f.file(filepath.Join(f.root, "incoming", secondPack, "manifest.json"), b)
	f.file(filepath.Join(f.hashes, secondPack, runtime.GOOS+"-"+runtime.GOARCH, "manifest.json.sha256"), []byte(fmt.Sprintf("%x", sha256.Sum256(b))))
	f.refuse(secondPack, "bashy self update")
}

func TestYokePackBase(t *testing.T) {
	f := newPackFixture(t)
	for _, name := range []string{"approve", "secret", "claim", "connect", "outpost", "remote", "self", "yoke", "fleet", "shape", "git", "cat", "cd"} {
		if !packReserved(name) {
			t.Errorf("%s unprotected", name)
		}
	}
	f.stage(firstPack, "[]", nil)
	if dispatchYoke(t.Context(), []string{"update", firstPack}) != 0 || yokeStore.Packs("")[0].Version != firstPack {
		t.Fatal("empty install")
	}
	if dispatchYoke(t.Context(), []string{"update", "--undo"}) != 0 || yokeStore.Packs("")[0].Version != "" {
		t.Fatal("empty undo")
	}
}

func TestYokePackFields(t *testing.T) {
	f := newPackFixture(t)
	f.install(firstPack, `[{"name":"pack-probe","future":{}}]`, []byte("fixture"))
	path := filepath.Join(f.root, "active.json")
	b, err := os.ReadFile(path)
	packCheck(t, err)
	f.file(path, append([]byte(`{"future":{"id":42},`), b[1:]...))
	f.install(secondPack, "[]", nil)
	packCheck(t, yokeStore.Undo())
	b, err = os.ReadFile(path)
	packCheck(t, err)
	var record struct{ Future struct{ ID int } }
	packCheck(t, json.Unmarshal(b, &record))
	if record.Future.ID != 42 {
		t.Fatal("lost shared fields")
	}
}

func TestYokePackTrust(t *testing.T) {
	f := newPackFixture(t)
	f.install(firstPack, "[]", nil)
	f.refuse("main", "exact")
	f.refuse("v0.0.9", "older")
	f.stage(secondPack, `[{"name":"pack-probe"}]`, []byte("fixture"))
	dir := filepath.Join(f.root, "incoming", secondPack)
	f.file(filepath.Join(dir, f.exe), []byte("damaged"))
	f.file(filepath.Join(dir, f.exe+".sha256"), []byte(fmt.Sprintf("%x", sha256.Sum256([]byte("damaged")))))
	f.refuse(secondPack, "SHA-256")
	packCheck(t, os.Remove(filepath.Join(dir, f.exe)))
	f.refuse(secondPack, f.exe)
	f.file(filepath.Join(dir, "manifest.json"), []byte("{"))
	f.refuse(secondPack, "SHA-256")
	run := yokeStore.Run
	yokeStore.Run = func(ctx context.Context, dir string, env []string, args ...string) ([]byte, error) {
		b, err := run(ctx, dir, env, args...)
		return []byte(strings.ReplaceAll(string(b), "h1:fixture", "")), err
	}
	f.refuse(secondPack, "unverified")
}

const packProbe = `[{"name":"pack-probe","effects":["read"]},{"name":"mb"}]`

func (f *packFixture) probe() []byte {
	f.t.Helper()
	if os.Getenv("PACK_TEST_BIN") == "" {
		f.t.Skip("run shapeware/yoke-pack/judge.sh for built front-door probes")
	}
	data, err := os.ReadFile(os.Getenv("PACK_TEST_PROBE"))
	packCheck(f.t, err)
	return data
}

func (f *packFixture) run(want int, args ...string) (string, string) {
	f.t.Helper()
	cmd := exec.Command(os.Getenv("PACK_TEST_BIN"), args...)
	cmd.Dir = os.Getenv("HOME")
	cmd.Env = append(os.Environ(), "GOFLAGS=", "BASHY_HINTS=off", "BASHY_HELP_FORMAT=classic", "BASHY_OFFLINE=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != want {
		f.t.Fatalf("%v: want %d, got %v: %s %s", args, want, err, stdout.String(), stderr.String())
	}
	return stdout.String(), stderr.String()
}

func TestYokePackNames(t *testing.T) {
	f := newPackFixture(t)
	f.install(firstPack, packProbe, f.probe())
	for _, name := range []string{"self", "approve", "ask", "claim", "contain", "secret", "git", "outpost", "upkeep", "remote", "shape", "yoke", "fleet", "cat", "cd"} {
		f.stage(secondPack, fmt.Sprintf(`[{"name":%q}]`, name), nil)
		f.refuse(secondPack, "reserved")
	}
	f.stage(secondPack, `[{"name":"../tool"}]`, nil)
	f.refuse(secondPack, "invalid")
	for _, args := range [][]string{{"commands"}, {"help", "pack-probe"}, {"pack-probe", "--help"}} {
		out, _ := f.run(0, args...)
		if !strings.Contains(out, "pack-probe") {
			t.Fatalf("missing name in %v: %s", args, out)
		}
	}
}

// One name that somebody else holds takes only that name from the pack.
func TestYokePackTaken(t *testing.T) {
	f := newPackFixture(t)
	probe := f.probe()
	const two = `[{"name":"pack-a"},{"name":"pack-b"}]`
	mine := func(name string) {
		t.Helper()
		f.run(0, "commands", "add", name, "--set", "script=echo mine", "--set", "effects.0=read")
		if out, _ := f.run(0, name); !strings.Contains(out, "mine") {
			t.Fatalf("%s: the person's command did not win: %s", name, out)
		}
	}
	other := func() {
		t.Helper()
		if out, msg := f.run(0, "pack-b", "x"); !strings.Contains(out, "pack-b") || msg != "" {
			t.Fatal(out, msg)
		}
		if out, _ := f.run(0, "yoke", "status"); strings.Contains(out, "unavailable") {
			t.Fatal(out)
		}
	}
	f.install(firstPack, two, probe)
	mine("pack-a") // registered after the install
	other()
	if names := packNames(); !slices.Equal(names, []string{"pack-b"}) {
		t.Fatalf("listed names %v", names)
	}
	f.install(secondPack, two, probe) // and before one
	other()
	f.run(0, "yoke", "update", "--undo")
	other()

	// bashy reserves a name after the install: it stays with bashy.
	yokeStore.Reserved = func(name string) bool { return name == "pack-a" || packReserved(name) }
	f.stage("v0.3.0", two, probe)
	f.refuse("v0.3.0", "reserved")
	yokeStore.Reserved = packReserved
	f.install("v0.3.0", two, probe)
	yokeStore.Reserved = func(name string) bool { return name == "pack-a" || packReserved(name) }
	packCheck(t, yokeStore.Undo())
	if p := yokeStore.Packs("pack-b")[0]; p.Problem != "" || p.Program == "" {
		t.Fatalf("other name lost: %+v", p)
	}
}

func TestYokePackOrder(t *testing.T) {
	f := newPackFixture(t)
	probe := f.probe()
	f.install(firstPack, packProbe, probe)
	f.install(secondPack, packProbe, probe)
	out, errout := f.run(0, "pack-probe", "shell")
	if !strings.Contains(out, secondPack) || !strings.Contains(out, "shell-response") || strings.Contains(errout, "falling back") {
		t.Fatal(out, errout)
	}
	_, msg := f.run(17, "pack-probe", "fail")
	if strings.Contains(msg, "falling back") {
		t.Fatal("retried failed command", msg)
	}
	s := slot.Store{Home: os.Getenv("BASHY_HOME"), App: "pack-probe", ReleaseRevision: "base"}
	v, err := s.Stage(os.Getenv("PACK_TEST_PROBE"), "test", "evidence")
	packCheck(t, err)
	_, err = s.Activate(v, os.Getenv("PACK_TEST_PROBE"))
	packCheck(t, err)
	out, _ = f.run(0, "pack-probe", "shape")
	if !strings.Contains(out, "[shape]") || strings.Contains(out, "[pack-probe") {
		t.Fatal(out)
	}
	path := filepath.Join(f.root, "active.json")
	b, err := os.ReadFile(path)
	packCheck(t, err)
	f.file(path, bytes.ReplaceAll(b, []byte(secondPack), []byte("v0.0.9")))
	out, _ = f.run(0, "yoke", "status")
	if !strings.Contains(out, "older than shipped") {
		t.Fatal(out)
	}
}

func TestYokePackFailure(t *testing.T) {
	f := newPackFixture(t)
	probe := f.probe()
	f.install(firstPack, packProbe, probe)
	f.install(secondPack, packProbe, probe)
	f.file(filepath.Join(f.root, "versions", secondPack, f.exe), []byte("broken"))
	out, msg := f.run(0, "pack-probe")
	if !strings.Contains(out, firstPack) || strings.Count(msg, "falling back") != 1 {
		t.Fatal(out, msg)
	}
	packCheck(t, os.RemoveAll(filepath.Join(f.root, "versions", firstPack)))
	f.run(0, "yoke", "status")
	f.run(0, "connect", "--help")
	_, msg = f.run(127, "pack-probe")
	if !strings.Contains(msg, "bashy yoke update "+secondPack) {
		t.Fatal(msg)
	}
	_, msg = f.run(0, "mb", "--help")
	if strings.Count(msg, "falling back to built-in") != 1 {
		t.Fatal(msg)
	}
}

func TestYokePackGuards(t *testing.T) {
	f := newPackFixture(t)
	f.install(firstPack, packProbe, f.probe())
	marker := filepath.Join(f.root, "started")
	t.Setenv("PACK_MARK", marker)
	if len(autopilotEffects([]string{"pack-probe"})) != 0 {
		t.Fatal("manifest supplied effects")
	}
	if !packReserved("secret") || !packReserved("secrets") || !packReserved("approve") {
		t.Fatal("secret or approval control exposed")
	}
	audit := filepath.Join(f.root, "audit.jsonl")
	t.Setenv("BASHY_AUDIT", audit)
	for _, tc := range []struct {
		key, value, name string
		code             int
	}{
		{EnvGatewayCap, "read", "pack-probe", capDeniedStatus},
		{autopilotLevelEnv, "approve", "pack-probe", 6},
		{delegateDepthEnv, "8", "pack-probe", 126},
		{"GEMINI_CLI", "1", "mb", 2},
	} {
		t.Run(tc.key, func(t *testing.T) {
			t.Setenv(tc.key, tc.value)
			child := *f
			child.t = t
			child.run(tc.code, tc.name, "post")
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatal("refused child started")
			}
		})
	}
	t.Run("claim", func(t *testing.T) {
		t.Setenv("BASHY_COORD_DIR", filepath.Join(f.root, "coord"))
		t.Setenv("CLAUDECODE", "1")
		t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/holder")
		t.Setenv("BASHY_EPISODE", "holder")
		_, err := coord.AcquireRef(t.Context(), coord.Request{Ref: coord.Ref{Kind: "command", Name: "pack-probe"}, Holder: coord.Self(), Intent: "test"})
		packCheck(t, err)
		t.Setenv("BASHY_PRINCIPAL", "dhnt:agent/caller")
		t.Setenv("BASHY_EPISODE", "caller")
		child := *f
		child.t = t
		child.run(coordExitRefused, "pack-probe")
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Fatal("claimed child started")
		}
	})
	b, err := os.ReadFile(audit)
	packCheck(t, err)
	if !bytes.Contains(b, []byte("pack-probe")) {
		t.Fatal("missing audit record")
	}
}

func TestYokePackStart(t *testing.T) {
	f := newPackFixture(t)
	f.install(firstPack, packProbe, []byte("fixture"))
	path := yokeStore.Packs("")[0].Program
	st, err := os.Stat(path)
	packCheck(t, err)
	f.file(path, []byte("changed"))
	packCheck(t, os.Chtimes(path, st.ModTime(), st.ModTime()))
	if p := yokeStore.Packs("pack-probe")[0]; p.Problem != "" || p.Program != path {
		t.Fatalf("launch unexpectedly detected equal size and time: %+v", p)
	}
	if p := yokeStore.Packs("")[0]; p.Problem != "damaged pack program" {
		t.Fatalf("status missed content change: %+v", p)
	}
	f.install(secondPack, "[]", nil)
	if err := yokeStore.Undo(); err == nil || !strings.Contains(err.Error(), "damaged pack program") {
		t.Fatalf("undo: %v", err)
	}
}

func TestYokePackShell(t *testing.T) {
	f := newPackFixture(t)
	f.install(firstPack, packProbe, f.probe())
	script := filepath.Join(f.root, "script")
	f.file(script, []byte("pack-probe 'two words' end\n"))
	for _, args := range [][]string{{"-c", "pack-probe 'two words' end"}, {"-c", "command pack-probe 'two words' end"}, {script}} {
		out, _ := f.run(0, args...)
		if !strings.Contains(out, "[pack-probe two words end]") {
			t.Fatal(out)
		}
	}
	session := exec.Command(os.Getenv("PACK_TEST_BIN"), "-i")
	session.Dir = os.Getenv("HOME")
	session.Stdin = strings.NewReader("pack-probe session\nexit\n")
	transcript, err := session.CombinedOutput()
	if err != nil || !bytes.Contains(transcript, []byte("[pack-probe session]")) {
		t.Fatalf("interactive: %v %s", err, transcript)
	}
	out, _ := f.run(0, "-c", "shopt -s expand_aliases\nalias pack-probe='echo alias'\npack-probe wins")
	if strings.TrimSpace(out) != "alias wins" {
		t.Fatal(out)
	}
	out, _ = f.run(0, "-c", "pack-probe() { echo function; }; pack-probe")
	if strings.TrimSpace(out) != "function" {
		t.Fatal(out)
	}
	if runtime.GOOS != "windows" {
		path := filepath.Join(f.root, "pack-probe")
		f.file(path, []byte("#!/bin/sh\necho path\n"))
		packCheck(t, os.Chmod(path, 0700))
		out, _ = f.run(0, "-c", "PATH="+shellQuote(f.root)+"; command pack-probe")
		if strings.TrimSpace(out) != "path" {
			t.Fatal(out)
		}
	}
	t.Run("cap", func(t *testing.T) {
		t.Setenv(EnvGatewayCap, "read")
		child := *f
		child.t = t
		child.run(capDeniedStatus, "-c", "command pack-probe")
	})
	f.install(secondPack, "[]", nil)
	checkMissing := func() {
		_, msg := f.run(127, "-c", "pack-probe")
		if !strings.Contains(msg, "bashy yoke update "+firstPack) {
			t.Fatal(msg)
		}
	}
	checkMissing()
	packCheck(t, yokeStore.Undo())
	packCheck(t, yokeStore.Undo())
	checkMissing()
}

func TestYokePackMCP(t *testing.T) {
	for _, mode := range []string{"local", "restricted", "gateway"} {
		t.Run(mode, func(t *testing.T) {
			f := newPackFixture(t)
			t.Setenv("BASHY_SELF", os.Getenv("PACK_TEST_BIN"))
			allow := ""
			if mode == "local" {
				allow = "destroy,spend,cred,priv"
			}
			opts := mcpVerbOptions(t, allow, "lean")
			ctx, cs, _ := mcpFrontClient(t, opts, func(_ context.Context, srv *mcpsdk.Server) {
				registerMCPCatalog(srv, opts, nil)
				if mode == "gateway" {
					registerGatewayCommandTools(srv, opts.Policy)
				}
			})
			f.install(firstPack, packProbe, f.probe())
			call := func(tool string, args map[string]any) string {
				res := mcpSessionCall(t, ctx, cs, tool, args)
				raw, err := json.Marshal(res)
				packCheck(t, err)
				return string(raw)
			}
			if !strings.Contains(call("list_tools", map[string]any{}), `"name":"pack-probe"`) {
				t.Fatal("missing from list_tools")
			}
			args := map[string]any{"name": "pack-probe", "args": []string{"hello"}}
			got := call("run_tool", args)
			switch mode {
			case "local":
				if !strings.Contains(got, "[pack-probe hello]") {
					t.Fatal(got)
				}
			case "gateway":
				if !strings.Contains(got, "never group") {
					t.Fatal(got)
				}
			default:
				if !strings.Contains(got, "gated") || strings.Contains(got, "[pack-probe hello]") {
					t.Fatal(got)
				}
			}
			packCheck(t, yokeStore.Undo())
			if got := call("run_tool", args); !strings.Contains(got, "bashy yoke update "+firstPack) {
				t.Fatal(got)
			}
		})
	}
}
