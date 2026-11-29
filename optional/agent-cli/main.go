package main

import (
	"os"

	"github.com/qiangli/bashy/custom/toolshortcut"
)

func main() {
	os.Exit(toolshortcut.RunToolShortcut("", os.Args[1:]))
}
