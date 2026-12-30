package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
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

// The standalone Today runner and the offline reader must agree on the
// personal view. Use Today's owner reader and its local view identity.
func personalBrief() bool {
	for _, key := range []string{"BASHY_GATEWAY_CAP", "BASHY_APP_BOUNDARY", "BASHY_GATEWAY_CALLER", "BASHY_HOSTED"} {
		if _, set := os.LookupEnv(key); set {
			return false
		}
	}
	agent := os.Getenv("BASHY_AGENT")
	principal := strings.TrimSpace(os.Getenv("BASHY_PRINCIPAL"))
	if agent != "" && agent != "owner" {
		return strings.HasPrefix(principal, "dhnt:agent/")
	}
	return principal == "" || principal == localViewUser()
}

func localViewUser() string {
	for _, key := range []string{"USER", "LOGNAME", "USERNAME"} {
		if local := strings.TrimSpace(os.Getenv(key)); local != "" {
			return local
		}
	}
	return ""
}

// Missing paths can be created privately. Never follow cache symlinks.
func privateBriefPath(path string, dir bool) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return os.IsNotExist(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return false
	}
	if dir {
		return info.IsDir()
	}
	return info.Mode().IsRegular()
}

// Never run the live composer here. A damaged or missing cache is a first visit.
func savedBrief() []string {
	if !personalBrief() {
		return []string{"Run bashy brief for the page."}
	}
	missing := []string{"No saved brief yet. Run bashy brief for a first look."}
	home := os.Getenv("BASHY_HOME")
	if home == "" {
		dir, err := os.UserHomeDir()
		if err != nil {
			return missing
		}
		home = filepath.Join(dir, ".bashy")
	}
	path := filepath.Join(home, "apps", "today", "cache", "brief.json")
	if !privateBriefPath(filepath.Dir(path), true) || !privateBriefPath(path, false) {
		return []string{"In apps/today, use a private folder and file: chmod 700 cache && chmod 600 cache/brief.json"}
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 16384 {
		return missing
	}
	f, err := os.Open(path)
	if err != nil {
		return missing
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) || runtime.GOOS != "windows" && opened.Mode().Perm()&0077 != 0 {
		return missing
	}
	var lines []string
	if json.NewDecoder(io.LimitReader(f, 16384)).Decode(&lines) != nil {
		return missing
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
	if len(result) == 0 {
		return missing
	}
	header := "Bashy • from " + opened.ModTime().Format("15:04") + " · Run bashy brief for a fresh look."
	return append([]string{header}, result...)
}

func printBrief(w io.Writer) {
	for _, line := range savedBrief() {
		fmt.Fprintln(w, line)
	}
	fmt.Fprintln(w, "For a shell, set your terminal command to bashy -i.")
	fmt.Fprintln(w, "Agents can learn more with bashy skill show bashy.")
}
