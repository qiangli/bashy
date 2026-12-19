// Copyright (c) 2026 qiangli
// See LICENSE for licensing information
package workflow

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The fixture is a third pack, two clients of an independent professional.
// All external verbs terminate at this local stub.
func TestSubmissionLifecycle(t *testing.T) {
	home := t.TempDir()
	put := func(name, s string) string {
		p := filepath.Join(home, name)
		if err := os.WriteFile(p, []byte(s), 0700); err != nil {
			t.Fatal(err)
		}
		return p
	}
	door := put("fixture", `#!/bin/sh
set -eu
cd "$BASHY_HOME"
case "$1 $2" in
 "approve request")
   shift 6
   id="go-$5"
   printf '{"id":"%s","state":"allow","decision":{"via":"human"},"expires":"2099-01-01T00:00:00Z","argv":[' "$id" >grant
   sep=''
   for a; do printf '%s"%s"' "$sep" "$a" >>grant; sep=,; done
   printf ']}' >>grant
   printf '{"id":"%s"}' "$id" ;;
 "approve show") if test -f allow; then cat grant; else echo '{"state":"pending"}'; fi ;;
 "browser --mode") test "$3 $4 $5" = "live tabs new"; echo "$6" >>calls ;;
 "browser --json") test "$3 $4" = "copysheet -"; cat >sheet; echo '{"success":true,"opened":true}' ;;
 "google youtube-upload") echo upload >>calls; echo '{"ok":true,"url":"https://youtu.be/sample"}' ;;
 *) exit 98 ;;
esac
`)
	call := func(ok bool, args ...string) string {
		t.Helper()
		out, code := runWithEnv(t, home, []string{"WORKFLOW_BASHY_BIN=" + door, "BASHY_OFFLINE=0", "GOPROXY=off", "GOWORK=off"}, append(append([]string{"submit"}, args...), "--json")...)
		if ok != (code == 0) || ok && !json.Valid([]byte(out)) {
			t.Fatalf("%v exit %d %s", args, code, out)
		}
		return out
	}
	read := func(path string) string {
		b, e := os.ReadFile(filepath.Join(home, path))
		if e != nil {
			t.Fatal(e)
		}
		return string(b)
	}
	src := put("pitch.json", `{"brief":"Design","private":"never share"}`)
	pack := put("clients.json", `[{"id":"alpha","route":"sheet","fields":["brief"],"limits":{"brief":2},"deadline":"2030-01-02","url":"https://a.example.org/","terms":"https://a.example.org/terms"},{"id":"beta","route":"sheet","fields":["brief"],"template":{"brief":"Offer: {brief}"},"url":"https://b.example.org/","terms":"https://b.example.org/terms"}]`)
	call(true, "source", "--source", src)
	call(true, "targets", "--pack", pack)
	type row struct {
		ID     string
		Fields map[string]string
	}
	draft := func() []row {
		var rows []row
		out := call(true, "draft", "--source", src, "--pack", pack)
		if err := json.Unmarshal([]byte(out), &rows); err != nil || len(rows) == 0 {
			t.Fatal(out)
		}
		return rows
	}
	rows := draft()
	if len(rows) != 2 || rows[1].Fields["brief"] != "Offer: Design" {
		t.Fatal(rows)
	}
	a, b := rows[0].ID, rows[1].ID
	call(false, "send", "--id", a)
	call(true, "request", "--id", a)
	call(false, "send", "--id", a)
	put("allow", "yes")
	grant := read("grant")
	for _, invalid := range []string{
		strings.Replace(grant, "2099", "2001", 1),
		strings.Replace(grant, `"allow"`, `"deny"`, 1),
		strings.Replace(grant, `"via":"human"`, `"via":"human","always":true`, 1),
		strings.Replace(grant, "target=alpha", "target=beta", 1),
	} {
		put("grant", invalid)
		call(false, "send", "--id", a)
	}
	put("grant", grant)
	saved := filepath.Join("workflows", "submissions", a+".json")
	original := read(saved)
	put(saved, strings.Replace(original, "Design", "Replacement", 1))
	call(false, "send", "--id", a)
	put(saved, original)
	call(false, "send", "--id", b)
	if _, err := os.Stat(filepath.Join(home, "calls")); !os.IsNotExist(err) {
		t.Fatal("premature delivery")
	}
	call(true, "send", "--id", a)
	delivered := read(saved)
	put(saved, original)
	call(false, "send", "--id", a)
	put(saved, delivered)
	call(false, "send", "--id", a)
	if read("calls") != "https://a.example.org/\n" || strings.Contains(read("sheet"), "never share") || !strings.Contains(read("sheet"), "Design") {
		t.Fatal("sheet boundary")
	}
	call(true, "record", "--id", a, "--url", "https://a.example.org/result")
	call(true, "record", "--id", a, "--outcome", "accepted")
	if !strings.Contains(read("apps/orders/"+a+".json"), `"status":"done"`) {
		t.Fatal("missing receipt")
	}
	call(true, "request", "--id", b)
	put("pitch.json", `{"brief":"Updated"}`)
	call(false, "send", "--id", b)
	if status := call(true, "status"); !strings.Contains(status, "stale") || strings.Contains(status, "Updated") {
		t.Fatal(status)
	}
	call(true, "discard", "--id", b)
	call(false, "send", "--id", b)
	if draft()[1].ID == b {
		t.Fatal("edited packet reused decision")
	}
	put("pitch.json", `{"brief":"too many words"}`)
	call(false, "draft", "--source", src, "--pack", pack)
	video := put("video.mp4", "original")
	data, _ := json.Marshal(map[string]string{"account": "channel", "video": video, "title": "demo", "body": "intro", "home": "https://studio.example.org/"})
	put("pitch.json", string(data))
	put("clients.json", `[{"id":"youtube","adapter":"youtube-upload","route":"api","fields":["title","body","home"],"url":"https://youtube.com/","terms":"https://youtube.com/t/terms"}]`)
	y := draft()[0].ID
	call(true, "request", "--id", y)
	put("video.mp4", "edited")
	call(false, "send", "--id", y)
	y = draft()[0].ID
	call(true, "request", "--id", y)
	call(true, "send", "--id", y)
	call(false, "send", "--id", y)
	if read("calls") != "https://a.example.org/\nupload\n" || !strings.Contains(read("apps/orders/"+y+".json"), "youtu.be/sample") {
		t.Fatal("API receipt or replay")
	}
}
