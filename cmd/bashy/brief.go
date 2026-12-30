package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"unicode"

	"golang.org/x/term"
)

func wantsBrief(args []string, in *os.File) bool {
	if len(args) != 1 || invocationName(args[0]) != "bashy" || strings.HasPrefix(filepath.Base(args[0]), "-") {
		return false
	}
	_, correct := os.LookupEnv("POSIXLY_CORRECT")
	_, pedantic := os.LookupEnv("POSIX_PEDANTIC")
	if correct || pedantic || slices.Contains(strings.Split(os.Getenv("SHELLOPTS"), ":"), "posix") {
		return false
	}
	if in == nil {
		return true
	}
	if term.IsTerminal(int(in.Fd())) {
		return true
	}
	info, err := in.Stat()
	if err != nil {
		return errors.Is(err, os.ErrClosed) || errors.Is(err, syscall.EBADF)
	}
	switch {
	case info.Mode().IsRegular():
		pos, err := in.Seek(0, io.SeekCurrent)
		return err == nil && pos >= info.Size()
	case info.Mode()&os.ModeNamedPipe != 0:
		return emptyPipe(in)
	case info.Mode()&os.ModeCharDevice != 0:
		null, err := os.Stat(os.DevNull)
		return err == nil && os.SameFile(info, null)
	}
	return false
}

// Never run the live composer here. A damaged or missing cache is a first visit.
func savedBrief() []string {
	// A local personal feed is outside a delegated command's scope.
	for _, key := range []string{"BASHY_GATEWAY_CAP", "BASHY_APP_BOUNDARY"} {
		if _, set := os.LookupEnv(key); set {
			return nil
		}
	}
	home := os.Getenv("BASHY_HOME")
	if home == "" {
		dir, err := os.UserHomeDir()
		if err != nil {
			return nil
		}
		home = filepath.Join(dir, ".bashy")
	}
	path := filepath.Join(home, "apps", "today", "cache", "brief.json")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 16384 {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var lines []string
	if json.NewDecoder(io.LimitReader(f, 16384)).Decode(&lines) != nil {
		return nil
	}
	var result []string
	for _, line := range lines {
		clean := strings.Map(func(r rune) rune {
			if !unicode.IsPrint(r) {
				return ' '
			}
			return r
		}, line)
		words := []rune(strings.Join(strings.Fields(clean), " "))
		if len(words) > 160 {
			words = append(words[:159], '…')
		}
		if len(words) > 0 {
			result = append(result, string(words))
		}
		if len(result) == 7 {
			break
		}
	}
	return result
}

func printBrief(w io.Writer) {
	lines := savedBrief()
	if len(lines) == 0 {
		fmt.Fprintln(w, "No saved brief yet. Run bashy brief for a first look.")
	} else {
		fmt.Fprintln(w, "Bashy • last saved look")
		for _, line := range lines {
			fmt.Fprintln(w, line)
		}
	}
	fmt.Fprintln(w, "For a shell, set your terminal command to bashy -i.")
	fmt.Fprintln(w, "Agents can learn more with bashy skill show bashy.")
}
