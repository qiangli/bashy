package refuri_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/qiangli/yoke/pkg/ref"
)

func TestLinks(t *testing.T) {
	for link, want := range map[string]string{
		"bashy://ana/todo/x": "todo:x@owner:ana", "bashy:todo/x": "todo:x",
		"bashy://team-x/sprint/917/3": "sprint:917/3@owner:team-x",
		"bashy:notes/x":               "app:notes/x", "bashy:app/todo/x": "app:todo/x",
		"bashy:app/notes/x": "app:notes/x",
	} {
		t.Run(link, func(t *testing.T) {
			l, e := ref.ParseLocator(link)
			if e != nil || l.String() != want {
				t.Fatalf("got %v %v, want %s", l, e, want)
			}
			type printer interface{ URI() (string, error) }
			p, ok := any(l).(printer)
			if !ok {
				t.Fatal("missing URI printer")
			}
			u, e := p.URI()
			back, err := ref.ParseLocator(u)
			if e != nil || err != nil || back.String() != want {
				t.Fatalf("round trip %q: %v %v", u, e, err)
			}
		})
	}
	if l, e := ref.ParseLocator("todo:x@ana"); e != nil || l.ScopeKind != "host" {
		t.Fatal(l, e)
	}
	if r, e := ref.Parse("todo:x"); e != nil || r.String() != "todo:x" {
		t.Fatal(r, e)
	}
	if _, e := ref.Parse("bashy://ana/todo/x"); e == nil {
		t.Fatal("link became a Ref")
	}
}
func TestReject(t *testing.T) {
	for _, s := range []string{"a@ana/todo/x", "ana/todo/x?y", "ana/todo/x#", "ana/todo/x%2fy", "ana/todo/..", "ana/todo/%2e", "ana/todo/%00", "ana/todo/\n", "ana/notes/x/y", "ana/app/notes/x/y", "ana/files-docs/x"} {
		t.Run(s, func(t *testing.T) {
			if _, e := ref.ParseLocator("bashy://" + s); e == nil || !strings.Contains(e.Error(), "bashy:") {
				t.Fatalf("expected refusal with fix, got %v", e)
			}
		})
	}
}
func TestDoor(t *testing.T) {
	d := t.TempDir()
	bin := filepath.Join(d, "bashy")
	if b, e := exec.Command("go", "build", "-o", bin, "../../cmd/bashy").CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	write := func(name, data string) {
		if e := os.WriteFile(filepath.Join(d, name), []byte(data), 0755); e != nil {
			t.Fatal(e)
		}
	}
	write("open", "#!/bin/sh\necho system >> opened\n")
	if err := exec.Command("git", "init", "-q", d).Run(); err != nil {
		t.Fatal(err)
	}
	if e := os.MkdirAll(filepath.Join(d, "docs/todo"), 0755); e != nil {
		t.Fatal(e)
	}
	write("docs/todo/abcdef123456-sample.md", "---\nid: abcdef123456\ntitle: sample\nstatus: todo\npriority: p1\n---\n")
	run := func(args ...string) (string, error) {
		c := exec.Command(bin, args...)
		c.Dir = d
		c.Env = []string{"HOME=" + d, "PATH=" + d + ":/usr/bin:/bin", "BASHY_HINTS=off"}
		b, e := c.CombinedOutput()
		return strings.TrimSpace(string(b)), e
	}
	link, e := run("refer", "todo:abcdef123456")
	if e != nil || !strings.HasPrefix(link, "bashy://") || !strings.HasSuffix(link, "/todo/abcdef123456") {
		t.Errorf("refer: %s %v", link, e)
	} else {
		for _, u := range []string{link, "bashy:todo/abcdef123456"} {
			out, e := run("open", u)
			var n ref.Node
			if e != nil || json.Unmarshal([]byte(out), &n) != nil || n.Ref != "todo:abcdef123456" || n.Title != "sample" {
				t.Errorf("open: %s %v", out, e)
			}
		}
	}
	if out, e := run("open", "bashy://other/todo/abcdef123456"); e == nil || !strings.Contains(out, "bashy open bashy:") {
		t.Errorf("foreign: %s %v", out, e)
	}
	out, e := run("open", "bashy://peer/files-docs/a/b")
	var f struct{ Host, Name, Path string }
	if e != nil || json.Unmarshal([]byte(out), &f) != nil || f.Host != "peer" || f.Name != "docs" || f.Path != "a/b" {
		t.Errorf("files: %s %v", out, e)
	}
	if out, e := run("-c", "open example"); e != nil {
		t.Error(out, e)
	}
	if b, e := os.ReadFile(filepath.Join(d, "opened")); e != nil || string(b) != "system\n" {
		t.Errorf("expected exactly one system open: %q %v", b, e)
	}
}
