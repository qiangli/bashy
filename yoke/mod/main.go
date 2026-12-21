package main

import (
	"os"

	"github.com/qiangli/yoke/pkg/gomod"

	// Linking the toolchain sets gomod.GoCommand at init, so the go commands
	// `bashy mod` runs (go get, go mod tidy) use the same provisioned
	// toolchain as `bashy go`, never a go on PATH (todo 4fb11a04).
	_ "github.com/qiangli/yoke/external/gotoolchain"
)

func main() {
	os.Exit(gomod.Run(os.Args[1:], os.Stdout, os.Stderr))
}
