// The stand-in applies only the patch selected by the starter fixture.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

func main() {
	for _, a := range os.Args[1:] {
		if a == "--version" {
			fmt.Println("fixture harness 1")
			return
		}
	}
	// The shaping delegate (yoke pkg/chat delegateAuth) first runs the tool's
	// subscription check, for codex `[lane args] login status`, and accepts
	// only "Logged in using ChatGPT". The stand-in is a fake signed-in
	// subscription (a fixture credential); the director's dispatch path does
	// not run this check.
	if n := len(os.Args); n >= 3 && os.Args[n-2] == "login" && os.Args[n-1] == "status" {
		fmt.Println("Logged in using ChatGPT")
		return
	}
	if g, ok := genieTask(); ok {
		os.Exit(runGenie(g))
	}
	exe, err := os.Executable()
	if err != nil {
		panic(err)
	}
	b, err := os.ReadFile(exe + ".json")
	if err != nil {
		panic(err)
	}
	var c map[string]string
	if err = json.Unmarshal(b, &c); err != nil {
		panic(err)
	}
	if c["paid_seat"] != "" {
		paidWork(c)
		return
	}
	if c["question"] != "" {
		if strings.Contains(strings.Join(os.Args[1:], " "), "Director answer:") {
			if !strings.Contains(strings.Join(os.Args[1:], " "), "Use the verified candidate.") {
				panic("missing controlled answer")
			}
			if err := os.WriteFile(c["continued"], []byte("continued after director answer"), 0600); err != nil {
				panic(err)
			}
			return
		}
		// The OFF request stays pending at the owner. Give the ON case its
		// own key so request idempotency does not reuse that forwarded need.
		cmd := exec.Command(c["bashy"], "approve", "request", "--kind", "info", "--title", "Which candidate should I use?", "--key", c["question_key"], "--json")
		cmd.Env = append(os.Environ(), "BASHY_AGENT=fixture-contractor")
		out, err := cmd.Output()
		if err != nil {
			if exit, ok := err.(*exec.ExitError); ok {
				_ = os.WriteFile(c["question"]+".error", exit.Stderr, 0600)
			}
			panic(err)
		}
		if err := os.WriteFile(c["question"], out, 0600); err != nil {
			panic(err)
		}
		for i := 0; ; i++ {
			if _, err := os.Stat(c["release"]); err == nil {
				break
			}
			if i == 600 {
				panic("question handshake timed out")
			}
			time.Sleep(100 * time.Millisecond)
		}
		fmt.Println("Blocked: Which candidate should I use?")
		return
	}
	cmd := exec.Command(c["git"], "-C", c["candidate"], "apply", "--check", c["patch"])
	if out, err := cmd.CombinedOutput(); err != nil {
		fmt.Fprintln(os.Stderr, string(out), err)
		os.Exit(1)
	}
	cmd = exec.Command(c["git"], "-C", c["candidate"], "apply", c["patch"])
	if out, err := cmd.CombinedOutput(); err != nil {
		fmt.Fprintln(os.Stderr, string(out), err)
		os.Exit(1)
	}
	if err = os.WriteFile(c["receipt"], []byte("patch applied\n"+strings.Join(os.Args[1:], " ")), 0600); err != nil {
		panic(err)
	}
	fmt.Println("Candidate patched; verification and owner approval required.")
}

func paidWork(c map[string]string) {
	// A named chat dispatch supplies the persona and the instruction. Preserve
	// stdout separately from refusal text for the runbook's JSON interface.
	task := instruction()
	var args []string
	if err := json.Unmarshal([]byte(task), &args); err != nil || len(args) < 2 {
		panic("invalid paid-work instruction")
	}
	if c["paid_seat"] == "delegate" {
		if args[0] != "approve" || args[1] != "allow" {
			panic("expected delegate decision")
		}
	} else if args[0] != "paid-work" {
		panic("expected paid-work runbook")
	}
	for _, name := range []string{"PAYPAL_API", "FREELANCER_API"} {
		if c[name] == "" || os.Getenv(name) != c[name] {
			panic("paid-work dispatch lost its loopback provider: " + name)
		}
	}
	cmd := exec.Command(c["bashy"], args...)
	cmd.Dir = c["repo"]
	cmd.Env = append(os.Environ(), "BASHY_PRINCIPAL="+c["principal"])
	// The chat dispatch passes an allowlisted environment; the owner seat's
	// fixture credentials travel in the config like the loopback URLs, as a
	// real owner's agent receives them from bashy secret exec.
	for _, name := range []string{"BASHY_ADAPTERS_ROOT", "BASHY_ADAPTER_CACHE", "BASHY_BIN_CACHE", "FREELANCER_TOKEN", "PAYPAL_CLIENT_ID", "PAYPAL_CLIENT_SECRET"} {
		if v := c[name]; v != "" {
			cmd.Env = append(cmd.Env, name+"="+v)
		}
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	status := 0
	if err := cmd.Run(); err != nil {
		e, ok := err.(*exec.ExitError)
		if !ok {
			panic(err)
		}
		status = e.ExitCode()
	}
	if err := json.NewEncoder(os.Stdout).Encode(map[string]any{"status": status, "stdout": stdout.String(), "stderr": stderr.String()}); err != nil {
		panic(err)
	}
}

var stdinTask *string

// instruction is the dispatched task: the last argument, or stdin when the
// dispatch passes "-". Stdin is read once and kept for every reader.
func instruction() string {
	task := os.Args[len(os.Args)-1]
	if task != "-" {
		return task
	}
	if stdinTask == nil {
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			panic(err)
		}
		s := string(b)
		stdinTask = &s
	}
	return *stdinTask
}

// genieSeat is a task for the owner's genie seat: run bashy genie under this
// dispatched member, so the member's launch record attributes what genie
// does (yoke derives a speaker from a launch record or an attended terminal,
// never from BASHY_AGENT; Sprint 912). Env names a file of the seat's
// environment, kept out of the instruction so no fixture token is recorded.
type genieSeat struct {
	Genie, Dir, Env string
}

func genieTask() (genieSeat, bool) {
	if len(os.Args) < 2 {
		return genieSeat{}, false
	}
	var g genieSeat
	if json.Unmarshal([]byte(instruction()), &g) != nil || g.Genie == "" {
		return genieSeat{}, false
	}
	return g, true
}

func runGenie(g genieSeat) int {
	raw, err := os.ReadFile(g.Env)
	if err != nil {
		panic(err)
	}
	var env []string
	if err := json.Unmarshal(raw, &env); err != nil {
		panic(err)
	}
	bashy := ""
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "GATE_BASHY="); ok {
			bashy = v
		}
	}
	if bashy == "" {
		panic("genie seat: no GATE_BASHY in the seat environment")
	}
	cmd := exec.Command(bashy, "genie", "--", g.Genie)
	cmd.Dir, cmd.Env = g.Dir, env
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			return e.ExitCode()
		}
		panic(err)
	}
	return 0
}
