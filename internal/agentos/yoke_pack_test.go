package agentos

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/gomod"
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
