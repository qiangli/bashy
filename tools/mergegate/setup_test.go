package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPrepareRunner(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	b := []byte("fixture")
	if err := os.WriteFile(source, b, 0600); err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(b))
	for _, install := range []bool{true, true, false} {
		if err := prepareRunner(root, source, digest, install); err != nil {
			t.Fatal(err)
		}
	}
	if err := prepareRunner(root, source, strings.Repeat("0", 64), true); err == nil {
		t.Fatal("accepted wrong digest")
	}
	if err := prepareRunner(root, source, digest, false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "runner", "other"), b, 0755); err != nil {
		t.Fatal(err)
	}
	if err := prepareRunner(root, source, digest, true); err == nil {
		t.Fatal("accepted mixed PATH")
	}
}

func TestLedgerHealth(t *testing.T) {
	now := time.Now().UTC()
	p := Poller{Root: t.TempDir(), Now: func() time.Time { return now }}
	var buf bytes.Buffer
	if err := checkHealth(&p, &buf); err == nil {
		t.Fatal("empty ledger")
	}
	for _, tt := range []struct {
		verdict string
		age     time.Duration
		ok      bool
	}{{Pass, 25 * time.Hour, false}, {Pass, -time.Hour, false}, {Fail, time.Hour, false}, {Error, time.Hour, false}, {Pass, time.Hour, true}} {
		end := now.Add(-tt.age)
		if err := p.writeEntry(Entry{SHA: "abc", Started: end.Add(-time.Minute), Finished: &end, Verdict: tt.verdict, FailingStep: "airgap"}); err != nil {
			t.Fatal(err)
		}
		buf.Reset()
		if err := checkHealth(&p, &buf); (err == nil) != tt.ok || !strings.Contains(buf.String(), "abc "+tt.verdict) {
			t.Fatalf("%+v: %v %s", tt, err, buf.String())
		}
	}
}

func TestSchedule(t *testing.T) {
	m := map[string]string{"GATE_WSL_DISTRO": "Linux", "GATE_WORK_ROOT": "/work", "GATE_POLLER": "/input/poller", "GATE_RUNNER_SOURCE": "/input/bashy", "GATE_RUNNER_SHA256": strings.Repeat("f", 64)}
	get := func(k string) string { return m[k] }
	for _, mode := range []string{"", "install"} {
		m["GATE_SETUP_MODE"] = mode
		cmd, err := scheduleCommand(get)
		if err != nil {
			t.Fatal(err)
		}
		payload := strings.Split(cmd, "'")[1]
		data, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			t.Fatal(err)
		}
		if mode == "" {
			mode = "check"
		}
		for _, want := range []string{"$mode='" + mode + "'", "-Minutes 5", "IgnoreNew", "-status-token-file=", "PATH=$root/runner", "health -root"} {
			if !strings.Contains(string(data), want) {
				t.Fatalf("missing %q", want)
			}
		}
	}
	for k := range m {
		orig := m[k]
		m[k] = orig + "';exit"
		if _, err := scheduleCommand(get); err == nil {
			t.Fatalf("unsafe %s", k)
		}
		m[k] = orig
	}
}
