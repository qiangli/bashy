//go:build !linux || !amd64

package main

import "fmt"

func run(config, []string) error { return fmt.Errorf("native-build requires a Linux amd64 gate host") }
