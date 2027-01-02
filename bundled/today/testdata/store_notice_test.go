package main

import (
	"bytes"
	"encoding/json"
	"html"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const noticeStore = "https://git.example.invalid/o/r.git"

// noticeBashy stands in for bashy: a saved inbox message and an empty chat,
// both with exit status 0 and the given stderr.
func noticeBashy(t *testing.T, stderr string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in command is a shell script")
	}
	dir := t.TempDir()
	tool, errFile := filepath.Join(dir, "fake-bashy"), filepath.Join(dir, "stderr")
	if err := os.WriteFile(errFile, []byte(stderr), 0o600); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
case "$1" in
inbox) printf '%s\n' '{"at":"2027-01-01T10:00:00Z","source":"mb","from":"saved-sender","body":"saved message"}' ;;
chat) printf '%s\n' '[]' ;;
esac
cat '` + errFile + `' >&2
`
	if err := os.WriteFile(tool, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BASHY_SELF", tool)
}

// noticeLook renders the real page.html; only the inbox and chat reads go
// through the real runner.
func noticeLook(t *testing.T, args ...string) string {
	t.Helper()
	calls := func(a ...string) ([]byte, error) {
		if a[0] == "inbox" || a[0] == "chat" && len(a) > 1 && a[1] == "read" {
			return runner(a...)
		}
		return fake(a...)
	}
	var out bytes.Buffer
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	if err := run(args, &out, calls, now); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func noticeHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BASHY_HOME", "")
	t.Setenv("BASHY_AGENT", "owner")
	t.Setenv("BASHY_TODAY_READ_BUDGET", "30s")
}

func TestStaleStoreNotice(t *testing.T) {
	const noise = "fatal: Authentication failed token=s3cret\nraw helper words\n"
	retry := "bashy profile storage verify --address '" + noticeStore + "'"
	for name, tc := range map[string]struct{ line, when string }{
		"last good":           {`bashy-store-notice-v1 {"store":"` + noticeStore + `","last_good":"2027-01-01T00:00:00Z"}`, "last successful fetch 2027-01-01T00:00:00Z"},
		"never synced":        {`bashy-store-notice-v1 {"store":"` + noticeStore + `"}`, "never synced"},
		"user in the address": {`bashy-store-notice-v1 {"store":"https://u:s3cret@git.example.invalid/o/r.git"}`, "never synced"},
	} {
		t.Run(name, func(t *testing.T) {
			noticeHome(t)
			noticeBashy(t, noise+tc.line+"\n")
			page := noticeLook(t, "--html")
			text := html.UnescapeString(page)
			for _, want := range []string{"Not in sync: " + noticeStore, tc.when, retry, "saved-sender", "1 new inbox message"} {
				if !strings.Contains(text, want) {
					t.Fatalf("page is missing %q:\n%s", want, page)
				}
			}
			if n := strings.Count(text, "Not in sync"); n != 1 {
				t.Fatalf("%d notices:\n%s", n, page)
			}
			for _, absent := range []string{"s3cret", "raw helper", "fatal:", "bashy-store-notice", "Run bashy inbox --json", "Run bashy chat read"} {
				if strings.Contains(text, absent) {
					t.Fatalf("page shows %q:\n%s", absent, page)
				}
			}
			var doc document
			if err := json.Unmarshal([]byte(noticeLook(t, "--json")), &doc); err != nil {
				t.Fatal(err)
			}
			if !doc.Limited || doc.CaughtUp != "" || strings.Count(doc.LimitedReason, "Not in sync") != 1 {
				t.Fatalf("document = %t %q %q", doc.Limited, doc.CaughtUp, doc.LimitedReason)
			}
		})
	}
}

func TestStaleStoreNoticeCountsStores(t *testing.T) {
	noticeHome(t)
	noticeBashy(t, `bashy-store-notice-v1 {"store":"https://b.example.invalid/r","more":1}`+"\n"+
		`bashy-store-notice-v1 {"store":"https://a.example.invalid/r"}`+"\n")
	text := html.UnescapeString(noticeLook(t, "--html"))
	if strings.Count(text, "Not in sync") != 1 || !strings.Contains(text, "Not in sync: https://a.example.invalid/r ") || !strings.Contains(text, "(and 1 more)") {
		t.Fatal(text)
	}
}

// Only a whole, well-formed line is a notice.
func TestStaleStoreNoticeRefusesBadLines(t *testing.T) {
	noticeHome(t)
	noticeBashy(t, strings.Join([]string{
		`bashy-store-notice-v1 raw helper words`,
		`bashy-store-notice-v1 {"store":""}`,
		`bashy-store-notice-v1 {"store":"x\u001b[31m"}`,
		`bashy-store-notice-v1 {"store":"` + noticeStore + `","last_good":"s3cret"}`,
		`prefix bashy-store-notice-v1 {"store":"` + noticeStore + `"}`,
		`store is not in sync token=s3cret`,
	}, "\n")+"\n")
	page := noticeLook(t, "--html")
	for _, absent := range []string{"Not in sync", "s3cret", "raw helper", "not in sync"} {
		if strings.Contains(page, absent) {
			t.Fatalf("page shows %q:\n%s", absent, page)
		}
	}
}

// The saved answer a later look shows keeps the notice it came with.
func TestStaleStoreNoticeStaysWithTheSavedRead(t *testing.T) {
	noticeHome(t)
	line := `bashy-store-notice-v1 {"store":"` + noticeStore + `","last_good":"2027-01-01T00:00:00Z"}` + "\n"
	noticeBashy(t, line)
	noticeLook(t, "--html")
	// The command now fails: the saved answer and its notice are shown.
	t.Setenv("BASHY_SELF", filepath.Join(t.TempDir(), "gone"))
	text := html.UnescapeString(noticeLook(t, "--html"))
	for _, want := range []string{"Not in sync: " + noticeStore, "2027-01-01T00:00:00Z", "saved-sender"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q:\n%s", want, text)
		}
	}
	// A read that is in sync again clears it.
	noticeBashy(t, "")
	if text := noticeLook(t, "--html"); strings.Contains(text, "Not in sync") {
		t.Fatal(text)
	}
}

// A file a producer's test wrote (BASHY_TEST_PRODUCER_OUT) is read as the
// stderr of a real read.
func TestStaleStoreNoticeFromAProducer(t *testing.T) {
	path := os.Getenv("BRIEF_PRODUCER_STDERR")
	if path == "" {
		t.Skip("set BRIEF_PRODUCER_STDERR")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	noticeHome(t)
	noticeBashy(t, string(data))
	page := noticeLook(t, "--html")
	text := html.UnescapeString(page)
	if strings.Count(text, "Not in sync") != 1 || strings.Contains(text, "s3cret") || strings.Contains(text, "meet-storage-intake") {
		t.Fatal(page)
	}
	t.Log(text[strings.Index(text, "Not in sync"):][:300])
}
