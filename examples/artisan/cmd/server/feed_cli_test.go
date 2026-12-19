package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestArtisanFeedCLI exercises the shipped CLI over a local sink. No paired
// account, cloud index, remote source or LLM is needed.
func TestArtisanFeedCLI(t *testing.T) {
	bin, err := exec.LookPath("bashy")
	if err != nil {
		t.Skip("requires a candidate bashy on PATH")
	}
	studio, err := openStudio(assets, t.TempDir(), "test-passcode")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(studio.handler())
	defer srv.Close()
	creator, sink := t.TempDir(), t.TempDir()
	// Preserve only build caches and executable lookup. Neither follower
	// should inherit an owner's pairing, CLI credentials or live services.
	caches, err := exec.Command("go", "env", "-json", "GOCACHE", "GOMODCACHE").Output()
	if err != nil {
		t.Fatal(err)
	}
	var build map[string]string
	if err := json.Unmarshal(caches, &build); err != nil {
		t.Fatal(err)
	}
	env := []string{"GOWORK=off", "GOPROXY=off", "BASHY_ADAPTER_INPROC=1", "BASHY_HINTS=off", "BASHY_TODAY_READ_BUDGET=30s", "ARTISAN_URL=" + srv.URL}
	for k, v := range build {
		env = append(env, k+"="+v)
	}
	for _, k := range []string{"PATH", "SystemRoot", "TMP", "TEMP", "TMPDIR", "BASHY_BIN_CACHE"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}

	run := func(home string, args ...string) string {
		t.Helper()
		if args[0] == "--bashsharp" {
			args[1], err = filepath.Abs(args[1])
			if err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command(bin, args...)
		cmd.Dir = home
		cmd.Env = append(env, "BASHY_HOME="+home, "HOME="+home, "USERPROFILE="+home, "XDG_CONFIG_HOME="+home, "BASHY_PRINCIPAL="+filepath.Base(home))
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%v: %v %s %s", args, err, out, stderr.String())
		}
		return string(out)
	}
	run(creator, "feed", "sink", "add", "rclone", "local", sink)
	const artisan = "../../artisan.bsh"
	before := run(creator, "--bashsharp", artisan, "profile")
	run(creator, "--bashsharp", artisan, "publish", "linen-thread", "--go")
	run(creator, "--bashsharp", artisan, "publish", "studio-tour", "--go", "--topic", "tour")
	index := func() string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(sink, "index.txt"))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	published := index()
	for i := range 2 {
		home := t.TempDir()
		run(home, "feed", "follow", sink)
		if got := run(home, "feed", "fetch"); strings.Count(got, "\tverified\t") != 2 {
			t.Fatalf("want two verified posts: %s", got)
		}
		posts := run(home, "feed", "read", "--json")
		if !strings.Contains(posts, `"labels":["tour"]`) || !strings.Contains(posts, `"labels":["essay"]`) {
			t.Fatalf("labels missing: %s", posts)
		}
		args := []string{"--bashsharp", "../../../today/today.bsh", "--json"}
		if i == 0 {
			args = append(args, "--topic", "tour")
		}
		raw := run(home, args...)
		var doc struct {
			Sections []struct {
				ID    string
				Items []struct{ Title, Summary string }
			}
		}
		if err := json.Unmarshal([]byte(raw), &doc); err != nil {
			t.Fatalf("Today: %v %s", err, raw)
		}
		var following string
		for _, section := range doc.Sections {
			if section.ID == "following" {
				for _, row := range section.Items {
					following += row.Title + " " + row.Summary
				}
			}
		}
		if !strings.Contains(following, "one-table studio") || strings.Contains(following, "linen thread") != (i == 1) {
			t.Fatalf("follower %d saw %q: %s", i, following, raw)
		}
		if got := run(home, "feed", "read", "--json"); got != posts {
			t.Fatalf("Today changed the feed: %s", got)
		}
	}
	if index() != published || run(creator, "--bashsharp", artisan, "profile") != before {
		t.Fatal("a follower changed creator data")
	}
}
