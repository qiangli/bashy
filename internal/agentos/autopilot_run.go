package agentos

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/decision"
	"github.com/qiangli/yoke/pkg/policy/audit"
	"github.com/qiangli/yoke/pkg/policy/coord"
	"github.com/qiangli/yoke/pkg/principal"
)

type autopilotRunKey struct{}
type autopilotTermination struct {
	mu     sync.Mutex
	forced bool
}

// No worker judges completion. The runner invokes the check separately after
// each step, through the very same D6 session and envelope.
func autopilotRun(parentCtx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, parents ...*autopilotSession) (int, error) {
	fs := flag.NewFlagSet("autopilot run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	level := fs.String("level", "", "observe, approve or auto")
	capSpec := fs.String("cap", "", "effect cap")
	tree := fs.String("tree", "", "working tree")
	until := fs.String("until", "", "done-check command")
	steps := fs.Int("max-steps", 100, "maximum steps")
	duration := fs.Duration("time", 30*time.Minute, "wall time budget")
	if err := fs.Parse(args); err != nil {
		return 2, err
	}
	if *level == "" || strings.TrimSpace(*until) == "" || len(fs.Args()) == 0 || *steps <= 0 || *duration <= 0 {
		return 2, fmt.Errorf("autopilot run: --level, --until, -- STEP CMD and positive budgets are required")
	}
	parent, err := autopilotEnvironment(nil)
	if len(parents) > 0 {
		parent, err = parents[0], nil
	}
	if err != nil {
		return 2, err
	}
	if parent != nil {
		if *capSpec == "" {
			*capSpec = parent.cap.String()
		}
		if *tree == "" {
			*tree = parent.tree
		}
	}
	s, err := newAutopilotSession(*level, *capSpec, *tree)
	if err != nil {
		return 2, err
	}
	if parent != nil {
		rel, e := filepath.Rel(parent.tree, s.tree)
		if levelRank(s.level) > levelRank(parent.level) || len(parent.cap.Exceeded(s.cap.Effects())) > 0 || e != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			err := s.levelRecord("refuse", "a run cannot widen its parent's level or envelope")
			return 126, errors.Join(fmt.Errorf("autopilot: run cannot widen its parent"), err)
		}
	}
	if parentCtx.Value(autopilotRunKey{}) != nil {
		err := s.levelRecord("refuse", "nested run budgets are not supported in the MVP; keep small steps in the current run")
		return 126, errors.Join(fmt.Errorf("autopilot: nested run is not supported"), err)
	}
	id := decision.NewID()
	s.confirm.session = id
	dir, err := autopilotRunDir(id)
	if err != nil {
		return 1, err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return 1, err
	}
	// Take only our own attached claim. Never release a caller's story or seat.
	claimDir := coord.DefaultDir()
	claim, lock, err := coord.AcquireAttached(claimDir, "autopilot:"+s.tree, principal.Ref{Kind: "agent", Name: id}, "autopilot run "+id, 0)
	if err != nil {
		return 1, err
	}
	released := false
	release := func() error {
		if released {
			return nil
		}
		released = true
		return coord.ReleaseAttached(claimDir, claim, lock)
	}
	defer release()
	if err = s.levelRecord("set", "owner-set envelope for autopilot run "+id); err != nil {
		return 1, err
	}
	if err = os.WriteFile(filepath.Join(dir, "active"), []byte(id), 0600); err != nil {
		return 1, err
	}
	defer os.Remove(filepath.Join(dir, "active"))
	fmt.Fprintln(stdout, "autopilot run", id)
	termination := &autopilotTermination{}
	ctx, cancel := context.WithTimeout(context.WithValue(parentCtx, autopilotRunKey{}, termination), *duration)
	defer cancel()
	ctx, interrupt := signal.NotifyContext(ctx, os.Interrupt)
	defer interrupt()
	ctx, requestStop := context.WithCancel(ctx)
	defer requestStop()
	watchDone := make(chan struct{})
	defer close(watchDone)
	go func() {
		tick := time.NewTicker(25 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-watchDone:
				return
			case <-ctx.Done():
				return
			case <-tick.C:
				if _, e := os.Stat(filepath.Join(dir, "stop")); e == nil {
					requestStop()
					return
				}
			}
		}
	}()
	reason, last, lastCode := "done-check", 0, 0
	wasForced := func() bool { termination.mu.Lock(); defer termination.mu.Unlock(); return termination.forced }
	cancelled := func() string {
		if parentCtx.Err() == context.DeadlineExceeded {
			return "budget"
		}
		// The deadline is inherited by both nested cancellation contexts.
		if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
			return "budget"
		}
		return "requested"
	}
	for last < *steps {
		if ctx.Err() != nil {
			reason = cancelled()
			break
		}
		// Check the durable request between phases as well as in the watcher: a
		// completed step must never race the next check/step past a stop request.
		if _, e := os.Stat(filepath.Join(dir, "stop")); e == nil {
			requestStop()
			reason = "requested"
			break
		}
		last++
		lastCode, err = executeAutopilot(ctx, s, fs.Args(), "", stdin, stdout, stderr)
		if ctx.Err() != nil {
			reason = cancelled()
			break
		}
		if wasForced() {
			reason = "forced"
			break
		}
		if lastCode == 6 {
			reason = "envelope"
			break
		}
		if _, e := os.Stat(filepath.Join(dir, "stop")); e == nil {
			requestStop()
			reason = "requested"
			break
		}
		code, checkErr := executeAutopilot(ctx, s, []string{"bashy", "-c", *until}, "", stdin, stdout, stderr)
		if ctx.Err() != nil {
			reason = cancelled()
			break
		}
		if _, e := os.Stat(filepath.Join(dir, "stop")); e == nil {
			requestStop()
			reason = "requested"
			break
		}
		if wasForced() {
			reason = "forced"
			break
		}
		if code == 6 {
			reason = "envelope"
			break
		}
		if code == 0 && checkErr == nil {
			reason = "done"
			break
		}
	}
	// Cancellation has waited for the interpreter's process-group teardown.
	// The external handler escalates when its two-second grace interval expires.
	trigger := reason
	if wasForced() {
		reason = "forced"
	}
	cancel()
	var pending []string
	requests, queueErr := ask.PendingForSession(id)
	for _, r := range requests {
		pending = append(pending, r.ID+": "+r.ApprovalSummary())
	}
	pendingText := strings.Join(pending, "\n")
	if pendingText == "" {
		pendingText = "none"
	}
	var approvalID string
	var briefErr, raiseErr error
	if reason != "done" {
		argv, _ := audit.Redact(fs.Args())
		resume := append([]string{"bashy", "autopilot", "run", "--level", s.level, "--cap", s.cap.String(), "--tree", s.tree, "--until", *until, "--max-steps", fmt.Sprint(*steps), "--time", duration.String(), "--"}, argv...)
		brief := fmt.Sprintf("# Autopilot resume brief\n\nRun: %s\nCause: %s\nTrigger: %s\nLast step: %d (exit %d)\nCommand: %s\nWorking tree: %s\n\nPending approval:\n%s\n\nNext action: review the cause and pending operation before starting again. Work remains in its working tree; the runner did not merge, push or deploy.\n\nResume command (starts a new run; automatic continuation is not in the MVP):\n\n    %s\n", id, reason, trigger, last, lastCode, quoteArgs(argv), s.tree, pendingText, quoteArgs(resume))
		briefErr = os.WriteFile(filepath.Join(dir, "brief.md"), []byte(brief), 0600)
	}
	releaseErr := release()
	if reason != "done" {
		r, e := ask.Raise(ask.ApprovalSpec{Source: "autopilot", Session: id, Token: id, Argv: []string{"bashy", "autopilot", "run", id}, Prompt: fmt.Sprintf("Autopilot stopped because %s (after step %d). Review autopilot/%s/brief.md before starting again. Pending operation: %s", autopilotStopDescription(reason), last, id, pendingText)})
		approvalID, raiseErr = r.ID, e
	}
	row := decision.Record{Kind: decision.Stop, Question: "Why did autopilot stop?", Choice: reason, Reason: trigger, Decider: decision.Decider{Kind: "runtime", ID: "autopilot", Version: "autopilot-v1"}, Via: "runtime", Authority: "level:" + s.level, Scope: decision.Scope{Run: id, Session: id, Level: s.level, Cap: s.cap.Effects()}, Links: decision.Links{ApprovalID: approvalID}}
	for _, choice := range []string{"done", "envelope", "budget", "done-check", "requested", "forced"} {
		row.Options = append(row.Options, decision.Option{ID: choice})
	}
	recordErr := decision.Append(row)
	if err = errors.Join(queueErr, briefErr, releaseErr, raiseErr, recordErr); err != nil {
		return 1, err
	}
	fmt.Fprintf(stdout, "autopilot %s: %s after %d steps\n", id, reason, last)
	// Safe stop is an outcome, not a failed command. Its cause lives in D2.
	return 0, nil
}

func autopilotRunDir(id string) (string, error) {
	if len(id) != 32 || strings.Trim(id, "0123456789abcdef") != "" {
		return "", fmt.Errorf("autopilot: invalid run id")
	}
	path, err := decision.Path()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(filepath.Dir(path)), "autopilot", id), nil
}
func autopilotStop(args []string, stdout io.Writer) (int, error) {
	if len(args) != 1 {
		return 2, fmt.Errorf("usage: bashy autopilot stop RUN")
	}
	dir, err := autopilotRunDir(args[0])
	if err != nil {
		return 2, err
	}
	if _, err = os.Stat(filepath.Join(dir, "active")); err != nil {
		return 1, fmt.Errorf("autopilot: run is not active: %w", err)
	}
	if err = os.WriteFile(filepath.Join(dir, "stop"), []byte("stop requested\n"), 0600); err != nil {
		return 1, err
	}
	fmt.Fprintln(stdout, "stop requested for", args[0])
	return 0, nil
}

func autopilotStopDescription(reason string) string {
	switch reason {
	case "envelope":
		return "an operation needs approval outside the run's envelope"
	case "budget":
		return "the time budget was spent"
	case "done-check":
		return "the completion check still failed at the step limit"
	case "requested":
		return "a stop was requested"
	case "forced":
		return "a command ignored graceful cancellation and the grace period expired"
	default:
		return "the completion check passed"
	}
}
