package main

import (
	"os"

	"github.com/qiangli/bashy/custom/toolshortcut"
)

func main() {
	os.Exit(toolshortcut.RunToolShortcut("zcode", os.Args[1:]))
}
