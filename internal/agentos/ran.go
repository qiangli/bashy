package agentos

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/bashsharp/bashsharp/front"
	"github.com/qiangli/bash/interp"
	"github.com/qiangli/bash/pathconv"
	"github.com/qiangli/coreutils/pkg/lockfile"
	"github.com/qiangli/yoke/pkg/principal"
	srchome "github.com/qiangli/yoke/pkg/src/home"
)

const (
	ranCount = 256
	ranAge   = 30 * 24 * time.Hour
)

type ranRecord struct {
	SHA256       string     `json:"sha256"`
	Folder       string     `json:"folder,omitempty"`
	Agent        string     `json:"agent"`
	Started      *time.Time `json:"started,omitempty"`
	Ended        *time.Time `json:"ended,omitempty"`
	Status       *int       `json:"status,omitempty"`
	Passed       []uint     `json:"checks_passed,omitempty"`
	Missed       []uint     `json:"checks_not_made,omitempty"`
	CheckFailed  bool       `json:"check_failed"`
	LimitRefused bool       `json:"limit_refused"`
	Skipped      bool       `json:"skipped,omitempty"`
	Handoff      bool       `json:"handoff,omitempty"`
	Background   bool       `json:"background_running"`
}

// Files are hashed verbatim. Skills pass the concatenated Bash# fence
// contents from unit.BashSharpBody, including each original newline.
func ranHash(body []byte) string { return fmt.Sprintf("%x", sha256.Sum256(body)) }

func ranDir() string {
	home := srchome.Home()
	if !filepath.IsAbs(home) || !filepath.IsAbs(os.Getenv("HOME")) {
		return ""
	}
	return filepath.Join(home, "ran")
}

func ranFiles(dir string) []os.DirEntry {
	files, _ := os.ReadDir(dir)
	return slices.DeleteFunc(files, func(f os.DirEntry) bool {
		return !f.Type().IsRegular() || !strings.HasSuffix(f.Name(), ".json")
	})
}

// A short retry interval lets a burst of scripts share the store within
// the wait budget. The general lockfile poll interval is 20 ms.
func lockRan(dir string) (*lockfile.Lock, error) {
	path := filepath.Join(dir, ".lock")
	deadline := time.Now().Add(65 * time.Millisecond)
	for {
		l, err := lockfile.TryAcquire(path, lockfile.Holder{})
		if !errors.Is(err, lockfile.ErrHeld) || !time.Now().Before(deadline) {
			return l, err
		}
		time.Sleep(time.Millisecond)
	}
}

func startRan(body []byte, folder string) (string, ranRecord) {
	var rec ranRecord
	if os.Getenv("BASHY_RECEIPT") == "off" {
		return "", rec
	}
	dir := ranDir()
	if dir == "" {
		return "", rec
	}
	// Create only the store itself. Never bootstrap a home for a receipt.
	if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
		return "", rec
	}
	lock, err := lockRan(dir)
	if err != nil {
		return "", rec
	}
	defer lock.Release()
	now := time.Now().UTC()
	kept := ranFiles(dir)
	cutoff := fmt.Sprintf("%019d", now.Add(-ranAge).UnixNano())
	kept = slices.DeleteFunc(kept, func(f os.DirEntry) bool {
		if f.Name() < cutoff {
			err := os.Remove(filepath.Join(dir, f.Name()))
			return err == nil || os.IsNotExist(err)
		}
		return false
	})
	for _, f := range kept[:max(0, len(kept)-ranCount+1)] {
		if err := os.Remove(filepath.Join(dir, f.Name())); err != nil && !os.IsNotExist(err) {
			return "", rec
		}
	}
	caller := principal.ResolveCaller()
	agent := caller.Agent
	if agent == "" {
		agent = caller.Instance
	}
	rec = ranRecord{SHA256: ranHash(body), Folder: folder, Agent: agent, Started: &now}
	// Under the store lock, any temporary publication file is left by a
	// process that died before rename.
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".update-") && entry.Type().IsRegular() {
			_ = os.Remove(filepath.Join(dir, entry.Name()))
		}
	}
	f, err := os.CreateTemp(dir, ".update-*")
	if err != nil {
		return "", rec
	}
	defer os.Remove(f.Name())
	suffix := strings.TrimPrefix(filepath.Base(f.Name()), ".update-")
	path := filepath.Join(dir, fmt.Sprintf("%019d-%s.json", now.UnixNano(), suffix))
	if !publishRan(f, path, rec) {
		return "", rec
	}
	return path, rec
}

func readRan(path string) (rec ranRecord) {
	if b, err := os.ReadFile(path); err == nil && json.Unmarshal(b, &rec) == nil {
		return rec
	}
	return ranRecord{}
}

func saveRan(path string, rec ranRecord) {
	if path == "" {
		return
	}
	dir := filepath.Dir(path)
	lock, err := lockRan(dir)
	if err != nil {
		return
	}
	defer lock.Release()
	if _, err := os.Stat(path); err != nil {
		return // retention already evicted it
	}
	f, err := os.CreateTemp(dir, ".update-*")
	if err != nil {
		return
	}
	defer os.Remove(f.Name())
	publishRan(f, path, rec)
}

func publishRan(f *os.File, path string, rec ranRecord) bool {
	err := json.NewEncoder(f).Encode(rec)
	closeErr := f.Close()
	return err == nil && closeErr == nil && os.Rename(f.Name(), path) == nil
}

func (r *ranRecord) finish(code int) {
	now := time.Now().UTC()
	r.Ended, r.Status = &now, &code
}

func lookupRan(body []byte) ranRecord {
	hash, dir := ranHash(body), ranDir()
	files := ranFiles(dir)
	for i := len(files) - 1; i >= 0; i-- {
		rec := readRan(filepath.Join(dir, files[i].Name()))
		if rec.SHA256 == hash && rec.Started != nil && time.Since(*rec.Started) <= ranAge {
			if rec.Status == nil {
				rec.Ended = nil
			}
			return rec
		}
	}
	return ranRecord{SHA256: hash}
}

func (r ranRecord) clean() bool {
	return !r.Handoff && !r.Skipped && r.Status != nil && *r.Status == 0 && len(r.Missed) == 0 && !r.CheckFailed && !r.LimitRefused
}

func ranLines(lines []uint) string {
	parts := make([]string, 0, len(lines))
	for _, line := range lines {
		parts = append(parts, fmt.Sprintf("line %d", line))
	}
	return firstOf(parts, 6)
}

func (r ranRecord) String() string {
	if r.Started == nil {
		return "never ran here"
	}
	if r.Handoff {
		return fmt.Sprintf("handed over to another program, status not known (started at %s in %q)", r.Started.Format(time.RFC3339), r.Folder)
	}
	if r.Status == nil {
		return fmt.Sprintf("started, did not end (started at %s in %q)", r.Started.Format(time.RFC3339), r.Folder)
	}
	status := "ran to its end"
	if !r.clean() {
		status = fmt.Sprintf("ended with status %d", *r.Status)
	}
	if r.Skipped {
		status = fmt.Sprintf("execution skipped, status %d", *r.Status)
	}
	parts := []string{fmt.Sprintf("%s at %s in %q", status, r.Ended.Format(time.RFC3339), r.Folder)}
	if len(r.Passed) > 0 {
		parts = append(parts, "checks passed ("+ranLines(r.Passed)+")")
	}
	if len(r.Missed) > 0 {
		parts = append(parts, "checks not made ("+ranLines(r.Missed)+")")
	}
	if r.CheckFailed {
		parts = append(parts, "a check failed")
	}
	if r.LimitRefused {
		parts = append(parts, "a limit refused a step")
	}
	if r.Background {
		parts = append(parts, "a background job still ran")
	}
	return strings.Join(parts, "; ")
}

func skillRan(w io.Writer, body string) bool {
	rec := lookupRan([]byte(body))
	fmt.Fprintln(w, "bashy:", rec)
	return rec.clean()
}

func dispatchInspectRan(args []string) int {
	usage := func(w io.Writer) { fmt.Fprintln(w, "usage: bashy inspect ran FILE [--json]") }
	var file string
	var asJSON, operandOnly bool
	for _, arg := range args {
		switch {
		case !operandOnly && arg == "--":
			operandOnly = true
		case !operandOnly && (arg == "--json" || arg == "--json=true"):
			asJSON = true
		case !operandOnly && (arg == "--plain" || arg == "--json=false"):
			asJSON = false
		case !operandOnly && (arg == "-h" || arg == "--help"):
			usage(os.Stdout)
			return 0
		case file == "" && (operandOnly || !strings.HasPrefix(arg, "-")):
			file = arg
		default:
			usage(os.Stderr)
			return 2
		}
	}
	if file == "" {
		usage(os.Stderr)
		return 2
	}
	dir, _ := os.Getwd()
	body, ok := readScript(pathconv.ToOS(dir, pathconv.JoinAbs(dir, file)))
	if !ok {
		fmt.Fprintf(os.Stderr, "bashy inspect ran: cannot read script file %q\n", file)
		return 2
	}
	rec := lookupRan(body)
	if asJSON {
		if json.NewEncoder(os.Stdout).Encode(rec) != nil {
			return 2
		}
	} else {
		fmt.Println(rec)
	}
	if rec.clean() {
		return 0
	}
	return 1
}

var currentRanPath string
var currentRanRecord ranRecord

// RecordScriptRead starts the record from the bytes handed to the parser.
func RecordScriptRead(dir string, body []byte, mode front.BashPPResolution) {
	if mode.Enabled && mode.Source != front.BashPPSourceBinaryDefault &&
		!flagOn("dry-run") && !flagOn("check") && !flagOn("go-list") {
		currentRanPath, currentRanRecord = startRan(body, dir)
	}
}

// Preflight failures never reach the parser's input hook.
func recordRefusedScript(body []byte, mode front.BashPPResolution) {
	if body != nil {
		if dir, err := os.Getwd(); err == nil {
			RecordScriptRead(dir, body, mode)
		}
	}
}

var skipped, retainedExec atomic.Bool

func ScriptSkipped() { skipped.Store(true) }

// A successful process replacement never returns to FinishScript. Publish
// before crossing that boundary, including when a handler emulates exec.
func observeExec(next interp.ExecHandlerFunc) interp.ExecHandlerFunc {
	return func(ctx context.Context, args []string) error {
		hc := interp.HandlerCtx(ctx)
		if hc.Async() || currentRanPath == "" || (!hc.ExecReplace && !retainedExec.Load()) {
			return next(ctx, args)
		}
		// The interpreter has checked executable lookup and permissions.
		// A returned nonzero program status is still a successful handoff.
		scriptChecks.ranSnapshot(&currentRanRecord)
		currentRanRecord.Handoff = true
		saveRan(currentRanPath, currentRanRecord)
		return next(ctx, args)
	}
}

// FinishScript saves the shell's final status and closing receipt facts.
func FinishScript(code int) {
	if currentRanPath == "" {
		return
	}
	scriptChecks.ranSnapshot(&currentRanRecord)
	currentRanRecord.LimitRefused = scriptLimitStops.n.Load() > 0
	currentRanRecord.Skipped = skipped.Load()
	if currentRanRecord.Handoff && !currentRanRecord.LimitRefused {
		return
	}
	currentRanRecord.Handoff = false
	currentRanRecord.finish(code)
	saveRan(currentRanPath, currentRanRecord)
}
