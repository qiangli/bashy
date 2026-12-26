package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestLauncherExecArgv(t *testing.T) {
	dir := t.TempDir()
	bashy := filepath.Join(dir, "bashy"+exeExt())
	override := filepath.Join(dir, "custom-bashy"+exeExt())
	for _, path := range []string{bashy, override} {
		if err := os.WriteFile(path, nil, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	launcher := filepath.Join(dir, "app with spaces", "bin", "toolbox")
	for _, tc := range []struct {
		name, goos, override string
		prefix               []string
	}{
		{"direct", "linux", "missing", []string{launcher}},
		{"Windows PATH", "windows", "", []string{bashy, launcher}},
		{"Windows BASHY", "windows", filepath.Base(override), []string{override, launcher}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("BASHY", tc.override)
			for _, args := range [][]string{{"call", "probe"}, {"serve", "probe", "--listen", "{bind}:{port}"}} {
				want := slices.Concat(tc.prefix, args)
				argv := append([]string{launcher}, args...)
				got, err := launcherExec(tc.goos, argv...)
				if err != nil || !slices.Equal(got, want) {
					t.Fatalf("launcherExec(%q, %q) = %q, %v; want %q", tc.goos, argv, got, err, want)
				}
			}
		})
	}
}

func TestDecodeAttachmentExec(t *testing.T) {
	const name = "probe"
	const env = `BASHY_TOOLBOX_RECORD={"name":"probe","kind":"mcp","granted":true,"argv":["bashy","mcp","serve","--tools","echo"]}`
	for _, tc := range []struct {
		name string
		argv []string
		want bool
	}{
		{"direct", []string{"/app/bin/toolbox", "call", name}, true},
		{"Windows", []string{`C:\tools\bashy.exe`, `C:\app\bin\toolbox`, "call", name}, true},
		{"wrong verb", []string{`C:\tools\bashy.exe`, `C:\app\bin\toolbox`, "serve", name}, false},
		{"wrong name", []string{"/app/bin/toolbox", "call", "other"}, false},
		{"missing launcher", []string{"call", name}, false},
		{"extra prefix", []string{"extra", "bashy", "toolbox", "call", name}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			record, err := json.Marshal(map[string]any{
				"name": name, "synopsis": attachmentSynopsis, "exec": tc.argv, "env": []string{env},
			})
			if err != nil {
				t.Fatal(err)
			}
			got, err := decodeAttachment(name, record)
			if err != nil || (got != nil) != tc.want {
				t.Fatalf("decodeAttachment returned %+v, %v; want attachment: %t", got, err, tc.want)
			}
			if got != nil && (got.Name != name || got.Kind != "mcp" || !got.Granted) {
				t.Fatalf("incorrect attachment: %+v", got)
			}
		})
	}
}
