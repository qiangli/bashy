package agentos

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/qiangli/yoke/pkg/ask"
)

// A seat's progress is what it PRODUCED: a changed file in its workspace, a
// commit, a submission or a note. A lease or room heartbeat only proves the
// seat is alive; on its own it reads "alive, not producing".
//
// Output is credited only to the agent that made it. A checkout several
// agents sit in is credited to none of them (W7, f1ec9802a1bc: one commit
// there made every seat read as producing); what an agent put on a sprint
// card under its own name is its own. A terminal log is not evidence: it
// moves while an agent sits idle. The workspace walk is bounded, so a very
// large tree may hide an edit past the bound.

const (
	outputProducing    = "producing"
	outputNotProducing = "alive, not producing"
	// outputUnattributed: the agent shares its checkout and left nothing
	// under its own name, so the view cannot say either way.
	outputUnattributed = "alive, output not attributable (shared checkout)"
	outputWalkCap      = 20000
)

type seatOutput struct {
	At   time.Time
	Kind string
}

func (o seatOutput) newer(at time.Time, kind string) seatOutput {
	if at.After(o.At) {
		return seatOutput{At: at, Kind: kind}
	}
	return o
}

// workspaceOutputs memoizes per directory within one roster build: many
// rows share a checkout.
type workspaceOutputs map[string]seatOutput

func (w workspaceOutputs) of(dir string) seatOutput {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return seatOutput{}
	}
	if o, ok := w[dir]; ok {
		return o
	}
	o := seatOutput{}
	if st, err := os.Stat(dir); err == nil && st.IsDir() {
		o = o.newer(gitReflogTime(dir), "commit")
		seen := 0
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if seen++; seen > outputWalkCap {
				return filepath.SkipAll
			}
			if d.IsDir() {
				if name := d.Name(); path != dir && (name == ".git" || name == "node_modules") {
					return filepath.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() {
				return nil
			}
			if info, err := d.Info(); err == nil {
				o = o.newer(info.ModTime(), "file")
			}
			return nil
		})
	}
	w[dir] = o
	return o
}

// authoredOutput is what an agent itself put on any sprint card: a
// submission, a decision or a note under one of its names.
func authoredOutput(sprints []agentsSprint, names ...string) seatOutput {
	o := seatOutput{}
	for _, name := range names {
		if name = strings.TrimSpace(name); name == "" {
			continue
		}
		for _, s := range sprints {
			c := conductorOutput(s, name)
			o = o.newer(c.At, c.Kind)
		}
	}
	return o
}

// gitReflogTime is the last time HEAD moved (a commit) in the repository
// holding dir, read from the reflog's mtime; zero when there is none.
func gitReflogTime(dir string) time.Time {
	for d := dir; ; {
		dotgit := filepath.Join(d, ".git")
		if st, err := os.Stat(dotgit); err == nil {
			gitdir := dotgit
			if !st.IsDir() {
				// A worktree or submodule: ".git" names its git dir.
				b, err := os.ReadFile(dotgit)
				if err != nil {
					return time.Time{}
				}
				gitdir = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(b)), "gitdir:"))
				if !filepath.IsAbs(gitdir) {
					gitdir = filepath.Join(d, gitdir)
				}
			}
			if st, err := os.Stat(filepath.Join(gitdir, "logs", "HEAD")); err == nil {
				return st.ModTime()
			}
			return time.Time{}
		}
		parent := filepath.Dir(d)
		if parent == d {
			return time.Time{}
		}
		d = parent
	}
}

// conductorOutput reads the sprint card for what its holder produced: a
// submission, an acceptance or a note. Lease renewals are not on the thread.
func conductorOutput(s agentsSprint, holder string) seatOutput {
	o := seatOutput{}
	holder = strings.TrimSpace(holder)
	for _, e := range s.Thread {
		fields := strings.Fields(e.Body)
		byHolder := e.Author == holder || len(fields) > 0 && fields[0] == holder
		if !byHolder || e.At.IsZero() {
			continue
		}
		verb := ""
		if len(fields) > 1 {
			verb = fields[1]
		}
		switch {
		case e.Kind == "submit" || verb == "submitted":
			o = o.newer(e.At, "submission")
		case verb == "accepted" || verb == "closed" || verb == "ended":
			o = o.newer(e.At, verb)
		case e.Kind != "system":
			o = o.newer(e.At, "note")
		}
	}
	return o
}

// workerNoteOutput is the latest note a worker left on its queue item.
func workerNoteOutput(item agentsQueueItem) seatOutput {
	o := seatOutput{}
	for _, c := range item.Comments {
		if !c.At.IsZero() && c.Kind != "system" {
			kind := "note"
			if c.Kind == "submit" {
				kind = "submission"
			}
			o = o.newer(c.At, kind)
		}
	}
	return o
}

// applyOutput records the seat's last output, ignoring anything older than
// the seat itself, and grades it against the stall setting.
func applyOutput(a *agentAssignment, o seatOutput, since, now time.Time, window time.Duration) {
	if !since.IsZero() && !o.At.After(since) {
		o = seatOutput{}
	}
	a.LastProgress, a.ProgressKind = o.At, o.Kind
	if !o.At.IsZero() && now.Sub(o.At) <= window {
		a.Output = outputProducing
		return
	}
	a.Output = outputNotProducing
}

// producingWindow is the stall setting: no output for this long is a stall.
func producingWindow() time.Duration {
	_, claimed := ask.StallThresholds(0, 0)
	return claimed
}
