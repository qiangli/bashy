package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImagePins(t *testing.T) {
	t.Chdir("../../..")
	r := report{Candidate: strings.Repeat("a", 40)}
	if err := r.image("amd64"); err != nil {
		t.Fatal(err)
	}
	if err := r.finalize(); err != nil {
		t.Fatal(err)
	}
	if r.Counts["L2"]+r.Counts["L3"] != 3 {
		t.Fatal(r)
	}
	if err := r.image("unsupported"); err == nil {
		t.Fatal("missing engine accepted")
	}
}

func TestInventory(t *testing.T) {
	sum := "sha256:" + strings.Repeat("1", 64)
	v := input{"tool", "v1", sum, "L2"}
	r := report{Scope: "release", Image: sum, Candidate: strings.Repeat("a", 40), Inputs: []input{v, v}}
	if err := r.finalize(); err != nil || len(r.Inputs) != 1 {
		t.Fatal(r, err)
	}
	path := filepath.Join(t.TempDir(), "baseline")
	b, _ := json.Marshal(r)
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	check := func(rows []input, want bool) {
		t.Helper()
		r.Inputs = rows
		if err := r.finalize(); err != nil {
			t.Fatal(err)
		}
		if err := r.compare(path); (err == nil) != want {
			t.Fatalf("comparison %v: %v", rows, err)
		}
	}
	check([]input{v}, true)
	check([]input{v, {"another", "v1", sum, "L3"}}, false)
	check([]input{{"tool", "v1", sum, "L1"}}, false)
	check([]input{{"tool", "v1", sum, "L3"}}, true)
	for _, bad := range []input{{"tool", "v1", "sha256:deadbeef", "L2"}, {"tool", "v1", sum, "L0"}, {"tool", "v1", sum, "L3"}} {
		r.Inputs = []input{v, bad}
		if err := r.finalize(); err == nil {
			t.Fatal("invalid/conflicting pin accepted", bad)
		}
	}
}

func TestDistPins(t *testing.T) {
	d := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(d, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("manifest.json", fmt.Sprintf(`{"inputs":[{"name":"runner","version":"1","sha256":"%x","path":"file"}]}`, sha256.Sum256([]byte("runner"))))
	var r report
	if err := r.dist(d); err == nil {
		t.Fatal("missing file accepted")
	}
	write("file", "runner")
	if err := r.dist(d); err != nil || len(r.Inputs) != 1 {
		t.Fatal(err)
	}
	write("file", "changed")
	if err := r.dist(d); err == nil {
		t.Fatal("corrupt file accepted")
	}
}

func TestModulesOffline(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "go.mod")
	if err := os.WriteFile(p, []byte("module test\n\ngo 1.23\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var r report
	if err := r.modules(d); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("module test\n\ngo 1.23\nrequire example.invalid/missing v1.0.0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := r.modules(d); err == nil {
		t.Fatal("missing module accepted")
	}
	if _, err := os.Stat(filepath.Join(d, "go.sum")); !os.IsNotExist(err) {
		t.Fatal("modified frozen tree")
	}
}
