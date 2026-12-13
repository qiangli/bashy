package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Runner runs the gate in the candidate checkout dir with the extra
// environment env, writing everything it prints to log. A nil error is a pass.
type Runner func(ctx context.Context, dir string, env []string, log io.Writer) error

// Verdicts a ledger entry can hold. Running is written before the gate
// starts, so an entry left at running names a gate that was interrupted.
const (
	Running = "running"
	Pass    = "pass"
	Fail    = "fail"  // the gate ran and said no
	Error   = "error" // the gate could not be run (fetch, checkout, disk)
)

// Entry is the ledger record of one gated commit: ledger/<sha>.json.
type Entry struct {
	SHA         string     `json:"sha"`
	Subject     string     `json:"subject,omitempty"`
	Started     time.Time  `json:"started"`
	Finished    *time.Time `json:"finished,omitempty"`
	Verdict     string     `json:"verdict"`
	FailingStep string     `json:"failing_step,omitempty"`
	Detail      string     `json:"detail,omitempty"`
	Log         string     `json:"log"`
	Status      string     `json:"status,omitempty"`
}

// siblings are the source roles the dist preflight checks beside bashy.
var siblings = []struct{ name, module string }{
	{"bash", "github.com/qiangli/bash"},
	{"outpost", "github.com/qiangli/outpost"},
	{"yoke", "github.com/qiangli/yoke"},
}

// ErrBusy reports that a gate is already running, here or in another process.
var ErrBusy = errors.New("a gate is already running")

type Poller struct {
	Root        string            // work root: repos/, runs/, logs/, ledger/
	Remote      string            // bashy repository URL
	Branch      string            // gated branch
	SiblingURLs map[string]string // overrides for bash, outpost, yoke
	Keep        int               // logs kept
	Backlog     int               // most commits gated per poll
	Timeout     time.Duration     // per gate
	Git         Git
	Run         Runner
	Status      *StatusPoster // nil: statuses are off
	Out         io.Writer     // the poller's own log
	Now         func() time.Time
	Remove      func(dir string) error // os.RemoveAll with the rootless fallback

	mu sync.Mutex
}

func (p *Poller) logf(format string, args ...any) {
	fmt.Fprintf(p.Out, "merge-gate: "+format+"\n", args...)
}

func (p *Poller) ledgerPath(sha string) string {
	return filepath.Join(p.Root, "ledger", sha+".json")
}

func (p *Poller) readEntry(sha string) (Entry, bool) {
	var entry Entry
	data, err := os.ReadFile(p.ledgerPath(sha))
	if err != nil || json.Unmarshal(data, &entry) != nil || entry.SHA != sha {
		return Entry{}, false
	}
	return entry, true
}

// writeEntry replaces the entry atomically: a reader never sees half a file.
func (p *Poller) writeEntry(entry Entry) error {
	path := p.ledgerPath(entry.SHA)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(entry, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Ledger returns every entry, oldest start first.
func (p *Poller) Ledger() ([]Entry, error) {
	files, err := filepath.Glob(filepath.Join(p.Root, "ledger", "*.json"))
	if err != nil {
		return nil, err
	}
	var entries []Entry
	for _, file := range files {
		if entry, ok := p.readEntry(strings.TrimSuffix(filepath.Base(file), ".json")); ok {
			entries = append(entries, entry)
		}
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].Started.Before(entries[j].Started) })
	return entries, nil
}

// gated reports whether sha has a final verdict.
func (p *Poller) gated(sha string) bool {
	entry, ok := p.readEntry(sha)
	return ok && entry.Verdict != Running
}

// single runs fn unless a gate is running in this process or, by the lock
// file, in another one on the same work root.
func (p *Poller) single(fn func() error) error {
	if !p.mu.TryLock() {
		return ErrBusy
	}
	defer p.mu.Unlock()
	if err := os.MkdirAll(p.Root, 0o755); err != nil {
		return fmt.Errorf("work root: %w\n  fix: create %s or name a writable directory with -root", err, p.Root)
	}
	unlock, err := lockFile(filepath.Join(p.Root, "gate.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	return fn()
}

// Poll fetches the branch and gates every new first-parent commit, oldest
// first. It returns the entries it wrote.
func (p *Poller) Poll(ctx context.Context) ([]Entry, error) {
	var done []Entry
	err := p.single(func() error {
		mirror, err := p.mirror(ctx, "bashy", p.Remote)
		if err != nil {
			return err
		}
		pending, err := p.pending(ctx, mirror)
		if err != nil {
			return err
		}
		for _, sha := range pending {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			done = append(done, p.gate(ctx, mirror, sha))
		}
		return nil
	})
	return done, err
}

// Gate gates one named commit again, whatever the ledger says about it.
func (p *Poller) Gate(ctx context.Context, sha string) (Entry, error) {
	var entry Entry
	err := p.single(func() error {
		mirror, err := p.mirror(ctx, "bashy", p.Remote)
		if err != nil {
			return err
		}
		full, err := p.Git(ctx, mirror, "rev-parse", sha)
		if err != nil || !fullSHA.MatchString(full) {
			return fmt.Errorf("commit %s is not in %s: %v\n  fix: name a commit of %s by its hash", sha, mirror, err, p.Remote)
		}
		entry = p.gate(ctx, mirror, full)
		return nil
	})
	return entry, err
}

// pending lists the first-parent commits of the branch that have no final
// verdict, oldest first. A work root with no verdict at all starts at the
// tip: the history before the gate existed is not gated.
func (p *Poller) pending(ctx context.Context, mirror string) ([]string, error) {
	ref := "refs/remotes/origin/" + p.Branch
	out, err := p.Git(ctx, mirror, "log", "--first-parent", "--format=%H", "-n", fmt.Sprint(p.Backlog+1), ref)
	if err != nil {
		return nil, fmt.Errorf("%w\n  fix: check that %s has a branch %s (set -branch otherwise)", err, p.Remote, p.Branch)
	}
	var commits []string
	for _, line := range strings.Fields(out) {
		if !fullSHA.MatchString(line) {
			return nil, fmt.Errorf("git log printed %q where a commit hash was expected", line)
		}
		commits = append(commits, line)
	}
	if len(commits) == 0 {
		return nil, fmt.Errorf("branch %s of %s has no commits", p.Branch, p.Remote)
	}
	entries, err := p.Ledger()
	if err != nil {
		return nil, err
	}
	first := true
	for _, entry := range entries {
		first = first && entry.Verdict == Running
	}
	if first {
		commits = commits[:1]
	}
	var pending []string
	for index, sha := range commits {
		if p.gated(sha) {
			break
		}
		if index == p.Backlog {
			p.logf("more than %d ungated commits on %s: commits older than %s are skipped (raise -backlog, or gate one with: run -sha SHA)", p.Backlog, p.Branch, pending[0])
			break
		}
		pending = append([]string{sha}, pending...)
	}
	return pending, nil
}

var stepLine = regexp.MustCompile(`^(?:contained-gate|merge-gate): step (\S+)`)

// lastStep returns the last step a gate log announces.
func lastStep(path string) string {
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	step := ""
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		if m := stepLine.FindStringSubmatch(scanner.Text()); m != nil {
			step = m[1]
		}
	}
	return step
}

// gate runs the gate for one commit and records it. Every outcome, including
// a gate that could not start, is an entry: gate does not return an error.
func (p *Poller) gate(ctx context.Context, mirror, sha string) Entry {
	logPath := filepath.Join(p.Root, "logs", sha+".log")
	entry := Entry{SHA: sha, Started: p.Now().UTC(), Verdict: Running, Log: logPath}
	entry.Subject, _ = p.Git(ctx, mirror, "log", "-1", "--format=%s", sha)
	finish := func(verdict, step, detail string) Entry {
		now := p.Now().UTC()
		entry.Finished, entry.Verdict, entry.FailingStep, entry.Detail = &now, verdict, step, detail
		entry.Status = p.post(ctx, entry)
		if err := p.writeEntry(entry); err != nil {
			p.logf("cannot write the ledger entry of %s: %v (fix: make %s writable)", sha, err, filepath.Join(p.Root, "ledger"))
		}
		p.logf("%s %s%s (log: %s)", short(sha), verdict, stepNote(step), logPath)
		p.prune()
		return entry
	}
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return finish(Error, "log", err.Error())
	}
	log, err := os.Create(logPath)
	if err != nil {
		return finish(Error, "log", err.Error())
	}
	defer log.Close()
	if err := p.writeEntry(entry); err != nil {
		return finish(Error, "ledger", err.Error())
	}
	p.logf("%s gating: %s", short(sha), entry.Subject)
	fmt.Fprintf(log, "merge-gate: commit %s %s\nmerge-gate: started %s\nmerge-gate: step checkout\n", sha, entry.Subject, entry.Started.Format(time.RFC3339))

	gateCtx, cancel := context.WithTimeout(ctx, p.Timeout)
	defer cancel()
	// One run tree at a time: the previous one is kept until now for diagnosis.
	runs := filepath.Join(p.Root, "runs")
	if err := p.Remove(runs); err != nil {
		fmt.Fprintf(log, "merge-gate: %v\n", err)
		return finish(Error, "checkout", err.Error())
	}
	source := filepath.Join(runs, sha, "src")
	if err := p.prepare(gateCtx, mirror, sha, source, log); err != nil {
		fmt.Fprintf(log, "merge-gate: %v\n", err)
		return finish(Error, "checkout", firstLine(err))
	}
	fmt.Fprintln(log, "merge-gate: step gate")
	err = p.Run(gateCtx, filepath.Join(source, "bashy"), []string{"DIST_SOURCE_ROOT=" + source, "GATE_SOURCE_ROOT=" + source}, log)
	log.Sync()
	if err == nil {
		if err := p.Remove(runs); err != nil {
			p.logf("%v", err)
		}
		return finish(Pass, "", "")
	}
	detail := firstLine(err)
	if gateCtx.Err() == context.DeadlineExceeded {
		detail = fmt.Sprintf("timed out after %s", p.Timeout)
	}
	fmt.Fprintf(log, "merge-gate: gate failed: %s\n", detail)
	log.Sync()
	return finish(Fail, lastStep(logPath), detail)
}

// prepare lays out the source root the dist preflight reads: the candidate
// and the three siblings its go.mod pins, each a clean checkout at a full
// commit, and dist-inputs.json naming them.
func (p *Poller) prepare(ctx context.Context, mirror, sha, source string, log io.Writer) error {
	candidate := filepath.Join(source, "bashy")
	if err := p.checkout(ctx, mirror, sha, candidate); err != nil {
		return err
	}
	gomod, err := os.ReadFile(filepath.Join(candidate, "go.mod"))
	if err != nil {
		return fmt.Errorf("the candidate has no go.mod: %w", err)
	}
	type pin struct {
		Path   string `json:"path"`
		Commit string `json:"commit"`
	}
	sources := map[string]pin{"bashy": {"bashy", sha}}
	for _, sibling := range siblings {
		revision, err := modulePin(string(gomod), sibling.module)
		if err != nil {
			return err
		}
		url := p.SiblingURLs[sibling.name]
		if url == "" {
			url = siblingURL(p.Remote, sibling.name)
		}
		siblingMirror, err := p.mirror(ctx, sibling.name, url)
		if err != nil {
			return err
		}
		commit, err := p.Git(ctx, siblingMirror, "rev-parse", revision)
		if err != nil || !fullSHA.MatchString(commit) {
			return fmt.Errorf("go.mod pins %s at %s, which %s does not have: %v\n  fix: push the pinned %s commit (a pin must name a pushed commit), or point -sibling %s=URL at the repository that has it",
				sibling.module, revision, url, err, sibling.name, sibling.name)
		}
		if err := p.checkout(ctx, siblingMirror, commit, filepath.Join(source, sibling.name)); err != nil {
			return err
		}
		fmt.Fprintf(log, "merge-gate: %s at %s (go.mod pin %s)\n", sibling.name, commit, revision)
		sources[sibling.name] = pin{sibling.name, commit}
	}
	// The preflight wants an exact -dev candidate tag; nothing is published.
	inputs, err := json.MarshalIndent(map[string]any{"tag": "v0.0.0-dev", "sources": sources}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(source, "dist-inputs.json"), append(inputs, '\n'), 0o644)
}

// post publishes the verdict as a commit status and says what happened.
func (p *Poller) post(ctx context.Context, entry Entry) string {
	if p.Status == nil {
		return "off"
	}
	state, description := "success", "contained gate passed"
	switch entry.Verdict {
	case Fail:
		state, description = "failure", "contained gate failed"+stepNote(entry.FailingStep)
	case Error:
		state, description = "error", "contained gate could not run"+stepNote(entry.FailingStep)
	}
	if err := p.Status.Post(ctx, entry.SHA, state, description); err != nil {
		p.logf("%v", err)
		return "not posted: " + firstLine(err)
	}
	return state
}

// prune keeps the logs of the last Keep gated commits. Ledger entries stay.
func (p *Poller) prune() {
	entries, err := p.Ledger()
	if err != nil || len(entries) <= p.Keep {
		return
	}
	for _, entry := range entries[:len(entries)-p.Keep] {
		if entry.Log != "" {
			os.Remove(entry.Log)
		}
	}
}

func short(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

func stepNote(step string) string {
	if step == "" {
		return ""
	}
	return " at step " + step
}

func firstLine(err error) string {
	line, _, _ := strings.Cut(err.Error(), "\n")
	return line
}
