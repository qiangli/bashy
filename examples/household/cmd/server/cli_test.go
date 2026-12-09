package main

import (
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// cli runs ../../household.bsh, the bashy household command, against url
// with the passcode on standard input, as an MCP caller passes it.
func cli(t *testing.T, url, passcode string, args ...string) (string, string, error) {
	t.Helper()
	bashy, err := exec.LookPath("bashy")
	if err != nil {
		t.Skip("bashy is not on PATH; the CLI test needs it to run household.bsh")
	}
	if passcode != "" {
		args = append([]string{"--passcode-stdin"}, args...)
	}
	cmd := exec.Command(bashy, append([]string{"--bashsharp", "../../household.bsh"}, args...)...)
	cmd.Env = append(os.Environ(), "HOUSEHOLD_URL="+url, "HOUSEHOLD_PASSCODE=", "HOUSEHOLD_MEMBER=", "BASHY_HINTS=off")
	cmd.Stdin = strings.NewReader(passcode + "\n")
	var out, errOut strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err = cmd.Run()
	return out.String(), errOut.String(), err
}

func TestCLIEveryOperation(t *testing.T) {
	h, err := openHome(assets, t.TempDir(), "test-passcode", func() time.Time { return monday })
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h.handler())
	defer srv.Close()
	pc := "test-passcode"
	run := func(args ...string) string {
		t.Helper()
		out, stderr, err := cli(t, srv.URL, pc, args...)
		if err != nil {
			t.Fatalf("%v: %v %s %s", args, err, out, stderr)
		}
		return out
	}

	if _, stderr, err := cli(t, srv.URL, "", "show"); err == nil || !strings.Contains(stderr, "--passcode-stdin") {
		t.Fatalf("show without passcode: %v %s", err, stderr)
	}
	if _, stderr, err := cli(t, srv.URL, "wrong", "show"); err == nil || !strings.Contains(stderr, "passcode") {
		t.Fatalf("show with a wrong passcode: %v %s", err, stderr)
	}
	if out := run("show"); !strings.Contains(out, "The Lane Street home (Sam, Jordan, Kai), today 2030-01-07") || !strings.Contains(out, "Water the plants") {
		t.Fatalf("show: %s", out)
	}

	if _, stderr, err := cli(t, srv.URL, pc, "shop", "add", "Oat milk"); err == nil || !strings.Contains(stderr, "--as") {
		t.Fatalf("add without --as: %v %s", err, stderr)
	}
	run("shop", "add", "Oat milk & honey", "--qty", "2", "--as", "Sam")
	if out := run("shop", "add", "Oat milk & honey", "--qty", "2", "--as", "Sam"); !strings.Contains(out, "Already there") || len(h.records.Shop) != 1 {
		t.Fatalf("repeated add: %s %+v", out, h.records.Shop)
	}
	milk := h.records.Shop[0].ID
	if out := run("shop"); !strings.Contains(out, "Oat milk & honey\t2\tSam") {
		t.Fatalf("shop list: %q", out)
	}
	run("shop", "done", milk)
	run("shop", "clear")
	if len(h.records.Shop) != 0 {
		t.Fatalf("after clear: %+v", h.records.Shop)
	}

	recycling := h.records.Chores[0].ID
	if out := run("chores", "done", recycling, "--as", "Kai"); !strings.Contains(out, "Sam's turn") {
		t.Fatalf("chore done: %s", out)
	}
	run("chores", "add", "Clean the oven", "--who", "Jordan", "--due", "2030-01-12", "--as", "Sam")
	if out := run("chores"); !strings.Contains(out, "due 2030-01-12\tJordan\tonce\tClean the oven") {
		t.Fatalf("chores list: %q", out)
	}
	if _, stderr, err := cli(t, srv.URL, pc, "chores", "add", "Weekly", "--every", "monthly", "--as", "Sam"); err == nil || !strings.Contains(stderr, "once, daily or weekly") {
		t.Fatalf("bad every: %v %s", err, stderr)
	}
	oven := h.records.Chores[2].ID
	run("chores", "remove", oven)

	run("events", "add", "Dentist", "--date", "2030-01-10", "--time", "15:30", "--who", "Kai", "--note", "Bring the card", "--as", "Jordan")
	if out := run("events", "--json"); !strings.Contains(out, `"Bring the card"`) {
		t.Fatalf("events json: %s", out)
	}
	dentist := h.records.Events[0].ID
	run("events", "remove", dentist)
	if _, stderr, err := cli(t, srv.URL, pc, "events", "remove", dentist); err == nil || !strings.Contains(stderr, "bashy household show") {
		t.Fatalf("remove twice: %v %s", err, stderr)
	}

	run("notes", "add", "Wi-Fi password is on the fridge", "--as", "Jordan")
	if out := run("notes"); !strings.Contains(out, "Jordan\tWi-Fi password is on the fridge") {
		t.Fatalf("notes: %q", out)
	}
	run("notes", "remove", h.records.Notes[0].ID)
	if len(h.records.Notes) != 0 || len(h.records.Events) != 0 || len(h.records.Chores) != 2 {
		t.Fatalf("final records: %+v", h.records)
	}
}
