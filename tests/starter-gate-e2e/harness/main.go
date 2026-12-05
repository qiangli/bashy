// The stand-in applies only the patch selected by the starter fixture.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func main() {
	for _, a := range os.Args[1:] {
		if a == "--version" {
			fmt.Println("fixture harness 1")
			return
		}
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
