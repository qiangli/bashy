// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/qiangli/yoke/pkg/agentmem"
)

// `bashy memory` — thin verb over pkg/agentmem (yoke). show prints Brief(key),
// note appends a dated entry, edit opens $EDITOR on the key's notes.md.

var (
	memorySources    agentmem.Sources = sprintMemorySources{}
	memoryRunEditor                   = runMemoryEditor
	memoryEditorName                  = func() string {
		if v := strings.TrimSpace(os.Getenv("VISUAL")); v != "" {
			return v
		}
		if v := strings.TrimSpace(os.Getenv("EDITOR")); v != "" {
			return v
		}
		return "vi"
	}
)

func dispatchMemory(args []string) int {
	return dispatchMemoryIO(os.Stdout, args)
}

func dispatchMemoryIO(w io.Writer, args []string) int {
	if len(args) == 0 {
		memoryUsage(os.Stderr)
		return 2
	}
	switch args[0] {
	case "show":
		return memoryShow(w, args[1:])
	case "note":
		return memoryNote(args[1:])
	case "edit":
		return memoryEdit(args[1:])
	case "-h", "--help", "help":
		memoryUsage(w)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "bashy memory: unknown subcommand %q (try: show note edit)\n", args[0])
		return 2
	}
}

func memoryUsage(w io.Writer) {
	fmt.Fprintln(w, "usage: bashy memory {show|note|edit} ...")
	fmt.Fprintln(w, "  show KEY [--notes] [--json]  print the assembled brief (or notes only)")
	fmt.Fprintln(w, "  note KEY TEXT...             append a dated note (16 KiB cap)")
	fmt.Fprintln(w, "  edit KEY [--file]            open $EDITOR on notes.md; --file prints the path")
}

func memoryOpenStore(keyStr string) (*agentmem.Store, agentmem.Key, error) {
	key, err := agentmem.ParseKey(keyStr)
	if err != nil {
		return nil, agentmem.Key{}, err
	}
	store, err := agentmem.Open("", key)
	if err != nil {
		return nil, agentmem.Key{}, err
	}
	return store, key, nil
}

func memoryNotesPath(key agentmem.Key) string {
	return filepath.Join(agentmem.DefaultDir(), key.Slug(), "notes.md")
}

func memoryShow(w io.Writer, args []string) int {
	notesOnly, asJSON, rest, err := parseMemoryShowFlags(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "bashy memory show: %v\n", err)
		return 2
	}
	if len(rest) != 1 {
		fmt.Fprintln(os.Stderr, "bashy memory show: name exactly one KEY")
		return 2
	}
	store, key, err := memoryOpenStore(rest[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "bashy memory show: %v\n", err)
		return 2
	}
	if notesOnly {
		notes := store.Notes()
		if asJSON {
			return emitJSON(w, map[string]string{"key": key.String(), "notes": notes})
		}
		fmt.Fprint(w, notes)
		return 0
	}
	brief, err := agentmem.Brief(store, memorySources)
	if err != nil {
		fmt.Fprintf(os.Stderr, "bashy memory show: %v\n", err)
		return 1
	}
	if asJSON {
		return emitJSON(w, map[string]string{"key": key.String(), "brief": brief})
	}
	fmt.Fprint(w, brief)
	return 0
}

func parseMemoryShowFlags(args []string) (notes, asJSON bool, rest []string, err error) {
	for _, a := range args {
		switch a {
		case "--notes":
			notes = true
		case "--json":
			asJSON = true
		default:
			if strings.HasPrefix(a, "--") {
				return false, false, nil, fmt.Errorf("unknown flag %s", a)
			}
			rest = append(rest, a)
		}
	}
	return notes, asJSON, rest, nil
}

func memoryNote(args []string) int {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "bashy memory note: usage: bashy memory note KEY TEXT...")
		return 2
	}
	keyStr, text := args[0], strings.Join(args[1:], " ")
	if strings.TrimSpace(text) == "" {
		fmt.Fprintln(os.Stderr, "bashy memory note: note text must not be empty")
		return 2
	}
	store, key, err := memoryOpenStore(keyStr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "bashy memory note: %v\n", err)
		return 2
	}
	author := strings.TrimSpace(os.Getenv("BASHY_AGENT"))
	if author == "" {
		author = "operator"
	}
	if err := store.AppendNote(text, author); err != nil {
		if errors.Is(err, agentmem.ErrNotesFull) {
			fmt.Fprintf(os.Stderr, "bashy memory note: notes for %s are full (16 KiB); rewrite them with `bashy memory edit %s`\n", key.String(), key.String())
			return 1
		}
		fmt.Fprintf(os.Stderr, "bashy memory note: %v\n", err)
		return 1
	}
	fmt.Printf("noted: %s\n", key.String())
	return 0
}

func memoryEdit(args []string) int {
	printFile, rest, err := parseMemoryEditFlags(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "bashy memory edit: %v\n", err)
		return 2
	}
	if len(rest) != 1 {
		fmt.Fprintln(os.Stderr, "bashy memory edit: name exactly one KEY")
		return 2
	}
	_, key, err := memoryOpenStore(rest[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "bashy memory edit: %v\n", err)
		return 2
	}
	path := memoryNotesPath(key)
	if printFile {
		fmt.Println(path)
		return 0
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			fmt.Fprintf(os.Stderr, "bashy memory edit: %v\n", err)
			return 1
		}
	}
	if err := memoryRunEditor(path); err != nil {
		fmt.Fprintf(os.Stderr, "bashy memory edit: %v\n", err)
		return 1
	}
	return 0
}

func parseMemoryEditFlags(args []string) (printFile bool, rest []string, err error) {
	for _, a := range args {
		switch a {
		case "--file":
			printFile = true
		default:
			if strings.HasPrefix(a, "--") {
				return false, nil, fmt.Errorf("unknown flag %s", a)
			}
			rest = append(rest, a)
		}
	}
	return printFile, rest, nil
}

func runMemoryEditor(path string) error {
	editor := memoryEditorName()
	if editor == "" {
		return errors.New("no editor configured (set $EDITOR)")
	}
	parts := strings.Fields(editor)
	if len(parts) == 0 {
		return errors.New("no editor configured (set $EDITOR)")
	}
	cmdArgs := append(append([]string{}, parts[1:]...), path)
	cmd := exec.Command(parts[0], cmdArgs...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}
