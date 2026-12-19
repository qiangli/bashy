package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T) config {
	t.Helper()
	root := t.TempDir()
	c := config{Source: filepath.Join(root, "checkout"), Modules: filepath.Join(root, "modules"), SDK: filepath.Join(root, "sdk"), Bashy: filepath.Join(root, "bashy"), Output: filepath.Join(root, "artifact"), Commit: strings.Repeat("a", 40)}
	for _, dir := range []string{filepath.Join(c.Source, "tools/bashy-build"), c.Modules, c.SDK} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write(c.Bashy, "test")
	pin, err := fileDigest(c.Bashy)
	if err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(c.Source, "tools/bashy-build/image.lock"), "bashy_sha256="+pin+"\n")
	write(filepath.Join(c.SDK, "go"), "test")
	c.SDKDigest, err = treeDigest(c.SDK)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestValidate(t *testing.T) {
	c := fixture(t)
	if err := c.validate(); err != nil {
		t.Fatal(err)
	}
	for name, modify := range map[string]func(*config){
		"source output":      func(c *config) { c.Output = filepath.Join(c.Source, "output") },
		"abbreviated commit": func(c *config) { c.Commit = "bad" },
		"wrong sdk":          func(c *config) { c.SDKDigest = strings.Repeat("1", 64) },
		"existing output":    func(c *config) { c.Output = c.Bashy },
		"host root":          func(c *config) { c.Modules = "/" },
		"changed bashy": func(c *config) {
			if err := os.WriteFile(c.Bashy, []byte("changed"), 0600); err != nil {
				t.Fatal(err)
			}
		},
		"sdk link": func(c *config) {
			if err := os.Symlink(c.Bashy, filepath.Join(c.SDK, "extra")); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			copy := fixture(t)
			modify(&copy)
			if err := copy.validate(); err == nil {
				t.Fatal("invalid input accepted")
			}
		})
	}
}

func TestEnvironment(t *testing.T) {
	t.Setenv("GOPROXY", "untrusted")
	t.Setenv("BASHY_OCI", "untrusted")
	env := strings.Join(environment("candidate"), "\n")
	if strings.Contains(env, "untrusted") {
		t.Fatal(env)
	}
	for _, want := range []string{"GOPROXY=off", "GOVCS=*:off", "GOTOOLCHAIN=local", "BASHY_OFFLINE=1", "GOMODCACHE=/modules", "BASHY_TOOL_CACHE=/tmp/tools"} {
		if !strings.Contains(env, want) {
			t.Fatal("missing", want)
		}
	}
}
