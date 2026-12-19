package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInstallBashLegacyThenSingle(t *testing.T) {
	src := filepath.Join(t.TempDir(), "bash")
	dst := filepath.Join(t.TempDir(), "bash")
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(data), 0755); err != nil {
			t.Fatal(err)
		}
	}
	check := func(name, want string) {
		t.Helper()
		if data, err := os.ReadFile(name); err != nil || string(data) != want {
			t.Fatalf("%s: %q %v", name, data, err)
		}
	}
	write(src, "launcher")
	write(src+".real", "payload")
	if err := installBash(src, dst); err != nil {
		t.Fatal(err)
	}
	check(dst, "launcher")
	check(dst+".real", "payload")
	if err := os.Remove(src + ".real"); err != nil {
		t.Fatal(err)
	}
	if err := installBash(src+".missing", dst); err == nil {
		t.Fatal("accepted missing shell")
	}
	check(dst+".real", "payload")
	write(src, "single")
	if err := installBash(src, dst); err != nil {
		t.Fatal(err)
	}
	check(dst, "single")
	if _, err := os.Lstat(dst + ".real"); !os.IsNotExist(err) {
		t.Fatalf("obsolete companion: %v", err)
	}
}
