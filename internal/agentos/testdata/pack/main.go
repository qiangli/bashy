// A standalone pack probe. The marker distinguishes refusal from a child exit.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

func main() {
	path, _ := os.Executable()
	fmt.Println(filepath.Base(filepath.Dir(path)), os.Args[1:])
	if mark := os.Getenv("PACK_MARK"); mark != "" {
		if err := os.WriteFile(mark, []byte("started"), 0600); err != nil {
			panic(err)
		}
	}
	if len(os.Args) > 2 {
		switch os.Args[2] {
		case "shell":
			cmd := exec.Command(os.Getenv("BASHY_EXE"), "-c", "echo shell-response")
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			if err := cmd.Run(); err != nil {
				panic(err)
			}
		case "fail":
			os.Exit(17)
		}
	}
}
