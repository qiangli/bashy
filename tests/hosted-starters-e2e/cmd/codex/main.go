// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

// Command codex is the member's vendor agent in the hosted-starters gate: a
// stand-in for the Codex CLI with one fixed edit. `codex login status` says it
// is signed in; `codex exec ... PROMPT` renames the club when the brief's
// request asks for it, in the candidate clone it runs in, and prints the
// brief's closing block.
package main

import (
	"fmt"
	"os"
	"strings"
)

func main() {
	args := " " + strings.Join(os.Args[1:], " ") + " "
	if strings.Contains(args, " login status ") {
		fmt.Fprintln(os.Stderr, "Logged in using ChatGPT")
		return
	}
	if !strings.Contains(args, " exec ") {
		fmt.Fprintln(os.Stderr, "unexpected stub invocation:", args)
		os.Exit(2)
	}
	_, request, _ := strings.Cut(args, "<<<REQUEST\n")
	request, _, _ = strings.Cut(request, "\nREQUEST>>>")
	if !strings.Contains(request, "Rename the club to Riverside Runners") {
		fmt.Fprintln(os.Stderr, "stub has no edit for this request")
		os.Exit(2)
	}
	// The data and the module's own tests that pin the name; spec/ stays the
	// owner's (a candidate changing it is held).
	edited := 0
	for _, path := range []string{"cmd/server/club.json", "cmd/server/main_test.go", "cmd/server/cli_test.go"} {
		raw, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		out := strings.ReplaceAll(string(raw), "Riverside Morning Runners", "Riverside Runners")
		if out != string(raw) {
			if os.WriteFile(path, []byte(out), 0o644) != nil {
				fmt.Fprintln(os.Stderr, "could not write", path)
				os.Exit(1)
			}
			edited++
		}
	}
	if edited == 0 {
		fmt.Fprintln(os.Stderr, "could not rename the club")
		os.Exit(1)
	}
	fmt.Println("Renamed the club.")
	fmt.Print("COVERED:\n- renamed the club\nNOT COVERED:\n- (none)\nWHY:\n- the member asked for the new name\nEXPECT:\n- /club.json names Riverside Runners\nNEXT:\n- (none)\n")
}
