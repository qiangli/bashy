package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image/color"
	"image/png"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPollStatus(t *testing.T) {
	tests := []struct {
		name      string
		alive     bool
		detail    string
		detailErr bool
		level     string
	}{
		{"off", false, ``, false, "off"},
		{"paired", true, `{"state":"active (paired as alice)","status":{"configured":true}}`, false, "on"},
		{"identity only", true, `{"state":"paired once as host (identity only)","status":{"configured":true}}`, false, "partial"},
		{"unpaired", true, `{"state":"dormant (unpaired)","status":{"configured":false}}`, false, "partial"},
		{"status unavailable", true, ``, true, "partial"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			run := func(_ context.Context, _ string, args ...string) ([]byte, error) {
				calls++
				if tc.detailErr {
					return nil, errors.New("unavailable")
				}
				return []byte(tc.detail), nil
			}
			s := pollStatus(context.Background(), tc.alive, run)
			if got := s.level(); got != tc.level {
				t.Fatalf("level %s, want %s", got, tc.level)
			}
			want := 1
			if !tc.alive {
				want = 0
			}
			if calls != want {
				t.Fatalf("calls %d, want %d", calls, want)
			}
		})
	}
}

func TestAdminAlive(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if !adminAlive(addr) {
		t.Fatal("listener not detected")
	}
	ln.Close()
	if adminAlive(addr) {
		t.Fatal("closed listener reported alive")
	}
}

func TestConfig(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tray.yaml")
	items, err := loadConfig(p)
	if err != nil || len(items) != 0 {
		t.Fatalf("missing config: %v %v", items, err)
	}
	data := []byte("items:\n  - label: Help\n    url: https://example.org/help\n")
	if err := os.WriteFile(p, data, 0600); err != nil {
		t.Fatal(err)
	}
	items, err = loadConfig(p)
	if err != nil || len(items) != 1 || items[0].Label != "Help" {
		t.Fatalf("config: %v %v", items, err)
	}
	for _, bad := range []string{"items:\n  - label: X\n    url: file:///tmp/x\n", "items:\n  - label: ''\n    url: https://example.org\n", "unknown: value\n"} {
		if err := os.WriteFile(p, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadConfig(p); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}
func TestAdminURL(t *testing.T) {
	t.Setenv("OUTPOST_ADMIN_ADDR", "127.0.0.1:17778")
	u, e := adminURL()
	if e != nil || u != "http://127.0.0.1:17778" {
		t.Fatalf("url %q: %v", u, e)
	}
	t.Setenv("OUTPOST_ADMIN_ADDR", "https://example.org")
	if _, e := adminURL(); e == nil {
		t.Fatal("accepted scheme in address")
	}
}
func TestStewardURL(t *testing.T) {
	tests := []struct {
		name string
		addr string
		want string
	}{
		{"default", "", "http://127.0.0.1:8637/?app=steward"},
		{"override", " meet.local:9000 ", "http://meet.local:9000/?app=steward"},
		{"IPv6 override", "[::1]:9000", "http://[::1]:9000/?app=steward"},
		{"scheme", "https://meet.local:9000", ""},
		{"missing host", ":9000", ""},
		{"missing port", "meet.local", ""},
		{"invalid port", "meet.local:abc", ""},
		{"path", "meet.local:9000/chat", ""},
		{"query", "meet.local:9000?room=other", ""},
		{"credentials", "user@meet.local:9000", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("BASHY_MEET_ADDR", tc.addr)
			got, err := stewardURL()
			if tc.want == "" {
				if err == nil {
					t.Fatalf("accepted address %q", tc.addr)
				}
				return
			}
			if err != nil || got.String() != tc.want {
				t.Fatalf("URL = %v, error = %v; want %q", got, err, tc.want)
			}
		})
	}
}
func TestConfigPath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	got, err := configPath()
	if err != nil || got != filepath.Join(dir, "bashy", "tray.yaml") {
		t.Fatalf("config path %q: %v", got, err)
	}
}
func TestIcon(t *testing.T) {
	for _, level := range []string{"on", "partial", "off"} {
		b := icon(level)
		if len(b) < 22 {
			t.Fatal("short icon")
		}
		if strings.HasPrefix(string(b), "\x00\x00\x01\x00") {
			if got := binary.LittleEndian.Uint32(b[18:22]); got != 22 {
				t.Fatalf("ico offset %d", got)
			}
		}
	}
}

func TestIconColors(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("icon is ICO-wrapped on Windows")
	}
	for level, want := range map[string]color.RGBA{
		"off":     {235, 28, 36, 255},
		"on":      {39, 172, 94, 255},
		"partial": {232, 166, 36, 255},
	} {
		im, err := png.Decode(bytes.NewReader(icon(level)))
		if err != nil {
			t.Fatal(err)
		}
		if got := color.RGBAModel.Convert(im.At(16, 16)).(color.RGBA); got != want {
			t.Fatalf("%s: center %v, want %v", level, got, want)
		}
	}
}

func TestAutostartFilesIdempotent(t *testing.T) {
	for _, goos := range []string{"darwin", "linux"} {
		home := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", "")
		exe := "/opt/my apps/bashy-tray"
		changed, err := autostartInstall(goos, home, exe)
		if err != nil || !changed {
			t.Fatalf("%s first install: %v %v", goos, changed, err)
		}
		tg, _ := autostartFor(goos, home, exe)
		b, err := os.ReadFile(tg.Path)
		if err != nil || !strings.Contains(string(b), "/opt/my apps/bashy-tray") {
			t.Fatalf("%s entry: %v %q", goos, err, b)
		}
		if changed, err = autostartInstall(goos, home, exe); err != nil || changed {
			t.Fatalf("%s second install changed=%v err=%v", goos, changed, err)
		}
		if changed, err = autostartUninstall(goos, home); err != nil || !changed {
			t.Fatalf("%s uninstall: %v %v", goos, changed, err)
		}
		if changed, err = autostartUninstall(goos, home); err != nil || changed {
			t.Fatalf("%s second uninstall: %v %v", goos, changed, err)
		}
	}
}

func TestAutostartWindowsRegistry(t *testing.T) {
	var calls []string
	val := ""
	old := regRunner
	defer func() { regRunner = old }()
	regRunner = func(args ...string) ([]byte, error) {
		calls = append(calls, args[0])
		switch args[0] {
		case "add":
			val = args[7]
		case "delete":
			val = ""
		case "query":
			if val == "" {
				return nil, errors.New("not found")
			}
			return []byte("\r\n" + runKey + "\r\n    " + runValueName + "    REG_SZ    " + val + "\r\n"), nil
		}
		return nil, nil
	}
	exe := `C:\Program Files\bashy\bashy-tray.exe`
	if c, err := autostartInstall("windows", "", exe); err != nil || !c {
		t.Fatalf("install %v %v", c, err)
	}
	if c, err := autostartInstall("windows", "", exe); err != nil || c {
		t.Fatalf("reinstall changed=%v err=%v", c, err)
	}
	if val != `"`+exe+`"` {
		t.Fatalf("value %q", val)
	}
	if c, err := autostartUninstall("windows", ""); err != nil || !c {
		t.Fatalf("uninstall %v %v", c, err)
	}
	if c, err := autostartUninstall("windows", ""); err != nil || c {
		t.Fatalf("reuninstall changed=%v err=%v", c, err)
	}
}

// The tray item is "Steward" (sprint 780), and the tray never stops the
// steward: closing its window or quitting the tray leaves it running.
func TestStewardMenuItemAndTrayNeverStopsTheSteward(t *testing.T) {
	if stewardMenuTitle != "Steward" {
		t.Fatalf("menu title = %q, want Steward", stewardMenuTitle)
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), `"steward", "stop"`) || strings.Contains(string(b), "api/steward/stop") {
			t.Fatalf("%s stops the steward; the tray must leave it running", f)
		}
	}
}

// Today opens the daily page of the apps console, and comes first in the menu.
func TestTodayMenuItem(t *testing.T) {
	if todayMenuTitle != "Brief · this computer" || todayURL != "http://127.0.0.1:22749/today/" {
		t.Fatalf("today item = %q %q", todayMenuTitle, todayURL)
	}
	if err := validURL(todayURL); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	today := strings.Index(string(src), "AddMenuItem(todayMenuTitle")
	admin := strings.Index(string(src), `AddMenuItem("Admin"`)
	if today < 0 || admin < 0 || today > admin {
		t.Fatalf("Today must be added before Admin (today %d, admin %d)", today, admin)
	}
}

// The shipped tray guide names the item as the menu shows it.
func TestTrayGuideNamesBriefItem(t *testing.T) {
	page, err := os.ReadFile("../../kb/defaults/pages/run-the-bashy-tray-icon-prerequisites-trayyaml-and-login-autostart.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page), `"`+todayMenuTitle+`" (first item`) {
		t.Fatalf("tray guide does not name the menu item %q", todayMenuTitle)
	}
}

func TestTodayTrayLabels(t *testing.T) {
	p := filepath.Join(t.TempDir(), "tray.yaml")
	if err := os.WriteFile(p, []byte(`items:
- label: Today
  url: `+todayURL+`
- label: Today
  url: https://example.org/
- label: Today
  url: https://example.org/matrix/h/demo/app/apps/today/
- label: My work
  url: https://example.org/
`), 0600); err != nil {
		t.Fatal(err)
	}
	items, err := loadConfig(p)
	if err != nil || len(items) != 3 || items[0].Label != "Brief · cloud" || items[1].Label != "Brief · this computer" || items[2].Label != "My work" {
		t.Fatal(items, err)
	}
}
