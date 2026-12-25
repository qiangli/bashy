package agentos

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/qiangli/yoke/pkg/agentpty"
	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/chat"
	"github.com/qiangli/yoke/pkg/coopauth"
	"github.com/qiangli/yoke/pkg/issue"
	"github.com/qiangli/yoke/pkg/redact"
	"github.com/qiangli/yoke/pkg/room"
	"github.com/qiangli/yoke/pkg/secrets"
	"github.com/qiangli/yoke/pkg/todo"
	"github.com/qiangli/yoke/pkg/weave"
	"github.com/spf13/cobra"
)

var errRemoteWorker = errors.New("worker unavailable for this sprint. Check bashy remote list")

// The grant names this offer generation. A subsequent offer of the same
// sprint starts closed, even if the previous directive is still on the card.
func workerGrant(b remoteBinding) string { return "remote-worker:" + b.Generation }

func workerApproved(b remoteBinding) bool {
	directives, err := weave.SprintDirectives(int64(b.Sprint))
	if err != nil || b.Generation == "" {
		return false
	}
	for _, d := range directives {
		if d.ID == workerGrant(b) && slices.Contains(d.Preapprove, workerGrant(b)) {
			return true
		}
	}
	return false
}

func setWorkerApproval(b remoteBinding, enabled bool) error {
	if b.Kind != "worker" || b.Generation == "" || b.Sprint < 1 {
		return errRemoteWorker
	}
	if workerApproved(b) == enabled {
		return nil
	}
	s := strconv.Itoa(b.Sprint)
	argv := []string{"directive", "rm", s, workerGrant(b)}
	if enabled {
		argv = []string{"directive", "add", s, "Allow owner worker requests for this offer", "--id", workerGrant(b), "--preapprove", workerGrant(b)}
	}
	cmd := weave.NewSprintCmd()
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs(argv)
	if err := cmd.Execute(); err != nil {
		return err
	}
	if workerApproved(b) != enabled {
		return fmt.Errorf("worker approval did not change. Check bashy sprint directive list %d", b.Sprint)
	}
	return nil
}

// One-time approvals use the receiving machine's normal approval queue.
// Bind all arguments (including the original steer text) without putting
// untrusted text or account names in a room announcement.
func approveWorkerRequest(b remoteBinding, action string, args map[string]any, target string, decisionID *string) error {
	if workerApproved(b) {
		return nil
	}
	raw, err := json.Marshal([]any{b.User, b.Relation, b.Repo, b.Generation, b.Name, b.Sprint, action, args, target})
	if err != nil {
		return errRemoteWorker
	}
	argv := []string{"remote-worker", action, "sprint", strconv.Itoa(b.Sprint), "request", fmt.Sprintf("%x", sha256.Sum256(raw))}
	const source = "remote-worker"
	if decision, ok := ask.Resolve(source, ask.PlanToken(argv), b.Generation, argv); ok {
		if decision.Allowed() {
			*decisionID = decision.ApprovalID
			return nil
		}
		return errors.New("worker request refused locally. Check bashy approve list")
	}
	req, err := ask.Raise(ask.ApprovalSpec{Source: source, Argv: argv, Sprint: strconv.Itoa(b.Sprint), Session: b.Generation, Effects: []string{"exec"}, Prompt: fmt.Sprintf("Allow this owner request to %s a worker in sprint %d?", action, b.Sprint)})
	if err != nil {
		return errors.New("cannot request local worker approval. Check bashy approve list")
	}
	return fmt.Errorf("worker request requires local approval. On the receiving outpost check bashy approve show %s", req.ID)
}

func workerStory(b remoteBinding, id string) (*issue.Issue, error) {
	it, err := todo.RepoStore(b.Repo).Resolve(id)
	if err != nil || it.ID != id {
		return nil, errRemoteWorker
	}
	if it.SprintID != "" {
		if !strings.EqualFold(it.SprintID, b.UUID) {
			return nil, errRemoteWorker
		}
	} else if it.Sprint != int64(b.Sprint) {
		return nil, errRemoteWorker
	}
	return it, nil
}

type remoteWorkerRun struct {
	agentsQueueItem
	Register string `json:"register"`
	log      string
}

func (r remoteWorkerRun) handle() string { return fmt.Sprintf("%d-%d", r.ID, r.Created.UnixNano()) }

// A weave number is local to a queue and can be reused. Only follow a
// generation recorded by this sprint, from the bound checkout.
func findRemoteWorker(b remoteBinding, worker string) (remoteWorkerRun, error) {
	var none remoteWorkerRun
	dir, err := weave.SprintStoreDir()
	if err != nil {
		return none, errRemoteWorker
	}
	board, err := loadSprintWaitQueue(dir)
	if err != nil {
		return none, errRemoteWorker
	}
	card := findSprintWaitStory(board, int64(b.Sprint))
	if card == nil || card.Column != "doing" {
		return none, errRemoteWorker
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return none, errRemoteWorker
	}
	for _, link := range card.Runs {
		if link.Repo != filepath.Base(b.Repo) || link.Born.IsZero() || !filepath.IsLocal(link.Queue) || filepath.Base(link.Queue) != link.Queue || link.Queue == "." {
			continue
		}
		if fmt.Sprintf("%d-%d", link.ID, link.Born.UnixNano()) != worker {
			continue
		}
		for _, root := range defaultAgentWeaveRoots(home) {
			dir := filepath.Join(root, link.Queue)
			var q struct {
				Root  string
				Items []remoteWorkerRun
			}
			if ok, err := readAgentJSON(filepath.Join(dir, "queue.json"), &q); err != nil || !ok || q.Root != b.Repo {
				continue
			}
			for _, r := range q.Items {
				if r.handle() != worker || r.Register == "" {
					continue
				}
				story, err := workerStory(b, r.Register)
				if err != nil || story.Weave != r.ID {
					return none, errRemoteWorker
				}
				r.log = filepath.Join(dir, "logs", fmt.Sprintf("issue-%d.log", r.ID))
				return r, nil
			}
		}
	}
	return none, errRemoteWorker
}

func (r remoteWorkerRun) output() (string, error) {
	f, err := os.Open(r.log)
	if err != nil {
		return "", errRemoteWorker
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", errRemoteWorker
	}
	start := max(0, info.Size()-(64<<10))
	raw, err := io.ReadAll(io.NewSectionReader(f, start, 64<<10))
	if err != nil {
		return "", errRemoteWorker
	}
	lines := strings.Split(strings.TrimSuffix(secrets.RedactKnownValues(string(raw)), "\n"), "\n")
	if start > 0 {
		lines = lines[1:]
	}
	// A recycled slot may have an older launch in its append-only log.
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.HasPrefix(lines[i], "[weave] launch started at=") {
			lines = lines[i+1:]
			break
		}
	}
	return redact.FromHost().String(strings.Join(lines[max(0, len(lines)-40):], "\n")), nil
}

func (r remoteWorkerRun) live() (room.Card, error) {
	id := fmt.Sprintf("weave-%d-%d", r.ID, r.WrapperPID)
	c, ok, err := room.Find(id)
	if err != nil || !ok || c.ID != id || c.Mode != "weave" || c.PID != r.WrapperPID || r.State != "working" || r.Workspace == "" || c.Cwd != r.Workspace {
		return room.Card{}, errRemoteWorker
	}
	return c, nil
}

type workerActions struct {
	launch func(context.Context, remoteBinding, string, string, func() error) (string, error)
	steer  func(room.Card, string, string) (chat.SteerReceipt, error)
	stop   func(context.Context, string, func(string, string, time.Time) error) error
}

// steerRemoteWorker types for the run's signed-in owner. run has checked the
// owner's relation and the approval of this exact text; this service itself
// has no terminal and no seat to prove.
var steerRemoteWorker = chat.SteerAsPerson

func runRemoteWorker(ctx context.Context, b remoteBinding, action string, args map[string]any) (any, error) {
	if action == "start" && ctx.Value(workerLaunchKey{}) == nil {
		if b.Check == nil || b.Check() != nil || b.Relation != coopauth.RelOwner || b.User == "" {
			return nil, errRemoteWorker
		}
		return startWorkerWrapper(ctx, b, args)
	}
	return (workerActions{launch: launchRemoteWorker, steer: steerRemoteWorker, stop: func(ctx context.Context, id string, approve func(string, string, time.Time) error) error {
		return weave.StopSprintWorker(ctx, id, buildWeaveResourceHooks().LookupIdentity, approve)
	}}).run(ctx, b, action, args)
}

func (w workerActions) run(ctx context.Context, b remoteBinding, action string, args map[string]any) (any, error) {
	if b.Kind != "worker" || b.Generation == "" || b.Sprint < 1 || !filepath.IsAbs(b.Repo) || strings.TrimSpace(b.User) == "" || b.Relation != coopauth.RelOwner || b.Check == nil || b.Check() != nil {
		return nil, errRemoteWorker
	}
	var decisionID string
	check := func(target string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if b.Check() != nil {
			return errRemoteWorker
		}
		return approveWorkerRequest(b, action, args, target, &decisionID)
	}
	approvalValid := func() error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if decisionID != "" {
			d, ok := ask.LoadDecision(decisionID)
			if !ok || !d.Allowed() || time.Since(d.At) >= ask.DecisionRetention {
				return errRemoteWorker
			}
		} else if !workerApproved(b) {
			return errRemoteWorker
		}
		return nil
	}
	if action == "start" {
		story, _ := args["story"].(string)
		agent, _ := args["agent"].(string)
		it, err := workerStory(b, story)
		if err != nil || it.Weave != 0 || strings.HasPrefix(it.Reporter, "remote-") || todo.IsClosed(it.Status) || agent == "" || strings.HasPrefix(agent, "-") || strings.ContainsAny(agent, " \t\r\n\x00") || len(args) != 2 {
			return nil, errRemoteWorker
		}
		if err := check(story + "\x00" + it.Title + "\x00" + it.Body); err != nil {
			return nil, err
		}
		worker, err := w.launch(ctx, b, story, agent, func() error {
			current, err := workerStory(b, story)
			if err != nil || current.Reporter != it.Reporter || current.Title != it.Title || current.Body != it.Body || todo.IsClosed(current.Status) || b.Check() != nil {
				return errRemoteWorker
			}
			return approvalValid()
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"worker": worker, "story": story, "agent": agent, "user": b.User, "relation": b.Relation, "sprint": b.Sprint}, nil
	}
	worker, _ := args["worker"].(string)
	if worker == "" || (action == "steer" && len(args) != 2) || (action != "steer" && len(args) != 1) {
		return nil, errRemoteWorker
	}
	run, err := findRemoteWorker(b, worker)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"worker": worker, "state": run.State, "user": b.User, "relation": b.Relation, "sprint": b.Sprint}
	switch action {
	case "status":
		return out, nil
	case "output":
		output, err := run.output()
		if err != nil {
			return nil, err
		}
		out["output"] = output
		return out, nil
	case "steer", "stop":
		c, err := run.live()
		if err != nil {
			return nil, err
		}
		text, _ := args["text"].(string)
		if action == "steer" && (strings.TrimSpace(text) == "" || strings.ContainsAny(text, "\x00\r\n\x1b")) {
			return nil, errors.New("supply one text line with --text")
		}
		if err := check(c.ID); err != nil {
			return nil, err
		}
		if action == "stop" {
			if err := w.stop(ctx, c.ID, func(root, story string, born time.Time) error {
				if root != b.Repo || story != run.Register || !born.Equal(run.Created) || b.Check() != nil {
					return errRemoteWorker
				}
				current, err := findRemoteWorker(b, worker)
				if err != nil || current.WrapperPID != c.PID || current.Register != story {
					return errRemoteWorker
				}
				return approvalValid()
			}); err != nil {
				return nil, errRemoteWorker
			}
			out["state"] = "stopped"
			return out, nil
		}
		receipt, err := w.steer(c, "remote-owner", text)
		switch {
		case errors.Is(err, agentpty.ErrHeldTyping):
			out["delivery"], out["reason"] = "held", agentpty.ErrHeldTyping.Error()
		case err != nil:
			out["delivery"], out["reason"] = "refused", "session refused the steer. Check bashy chat sessions"
		case receipt.Headless:
			out["delivery"], out["reason"] = "held", "saved for resume"
		case receipt.LineWaiting:
			out["delivery"], out["reason"] = "held", "line waiting in input"
		case receipt.Queued && !receipt.TurnStarted:
			out["delivery"], out["reason"] = "held", "queued for session input"
		default:
			out["delivery"], out["reason"] = "delivered", "session accepted input"
		}
		return out, nil
	default:
		return nil, errRemoteWorker
	}
}

// The wrapper owns the long-running sprint assign. Only its guarded
// before-launch callback can reply to the short-lived offer invocation.
type workerLaunchKey struct{}

func startWorkerWrapper(ctx context.Context, b remoteBinding, args map[string]any) (any, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, errRemoteWorker
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, errRemoteWorker
	}
	cmd := exec.Command(exe, "remote", "work", "launch-worker")
	cmd.Dir = b.Repo
	cmd.Stdin = bytes.NewReader(raw)
	r, w, err := os.Pipe()
	if err != nil {
		return nil, errRemoteWorker
	}
	defer r.Close()
	cmd.Stdout = w
	err = cmd.Start()
	w.Close()
	if err != nil {
		return nil, errRemoteWorker
	}
	go func() { _ = cmd.Wait() }()
	// If the caller leaves, the launch guard must not lose its acknowledgement
	// and proceed anyway. A closed pipe makes the guard fail before execution.
	stop := context.AfterFunc(ctx, func() { r.Close() })
	defer stop()
	var reply map[string]any
	if json.NewDecoder(io.LimitReader(r, 4096)).Decode(&reply) != nil || reply["worker"] == nil {
		return nil, errors.New("worker launch refused. On the receiving outpost check bashy approve list and bashy weave list --all")
	}
	return reply, nil
}

func remoteWorkerLaunchCmd() *cobra.Command {
	return &cobra.Command{Use: "launch-worker", Hidden: true, Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		var args map[string]any
		if json.NewDecoder(io.LimitReader(cmd.InOrStdin(), 1<<20)).Decode(&args) != nil {
			return errRemoteWorker
		}
		caller := coopauth.OfferCaller{User: os.Getenv("BASHY_OFFER_USER"), Relation: os.Getenv("BASHY_OFFER_RELATION")}
		generation := os.Getenv("BASHY_WORK_SET")
		for _, key := range []string{"BASHY_OFFER_USER", "BASHY_OFFER_RELATION", "BASHY_WORK_SET"} {
			if err := os.Unsetenv(key); err != nil {
				return errRemoteWorker
			}
		}
		ctx := context.WithValue(cmd.Context(), workerLaunchKey{}, cmd.OutOrStdout())
		_, err := invokeWork(ctx, "work-worker-start", generation, caller, args)
		return err
	}}
}

func launchRemoteWorker(ctx context.Context, b remoteBinding, story, agent string, recheck func() error) (string, error) {
	out, ok := ctx.Value(workerLaunchKey{}).(io.Writer)
	if !ok {
		return "", errRemoteWorker
	}
	cmd := newSprintCmd()
	cmd.SetArgs([]string{"assign", strconv.Itoa(b.Sprint), story, "--repo", b.Repo, "--agent", agent})
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	var worker string
	weave.WithSprintAssignGuard(cmd, func(run int64, born time.Time, registered, selected string) error {
		if registered != story || selected != agent || born.IsZero() || run < 1 {
			return errRemoteWorker
		}
		if err := recheck(); err != nil {
			return err
		}
		worker = fmt.Sprintf("%d-%d", run, born.UnixNano())
		return json.NewEncoder(out).Encode(map[string]any{"worker": worker, "story": story, "agent": agent, "user": b.User, "relation": b.Relation, "sprint": b.Sprint})
	})
	if err := cmd.Execute(); err != nil || worker == "" {
		return "", errRemoteWorker
	}
	return worker, nil
}
