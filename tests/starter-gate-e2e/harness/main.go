// The stand-in applies only the patch selected by the starter fixture.
package main

import (
	"encoding/json"
	"fmt"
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
