package agentos

// The dial governs this interpreter's dispatched operations, not arbitrary
// grandchildren of an external program. Use @contain for that boundary.
import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/qiangli/bash/interp"
	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/decision"
	"github.com/qiangli/yoke/pkg/policy/advice"
	"github.com/qiangli/yoke/pkg/policy/audit"
)

const autopilotLevelEnv = "BASHY_AUTOPILOT_LEVEL"
const autopilotCapEnv = "BASHY_AUTOPILOT_CAP"
const autopilotTreeEnv = "BASHY_AUTOPILOT_TREE"

type autopilotSession struct {
	level   string
	cap     advice.Cap
	tree    string
	confirm *confirmState
	mu      sync.Mutex
}
type autopilotKey struct{}

func autopilotFrom(ctx context.Context) *autopilotSession {
	s, _ := ctx.Value(autopilotKey{}).(*autopilotSession)
	return s
}
func levelRank(level string) int {
	switch level {
	case "observe":
		return 0
	case "approve":
		return 1
	case "auto":
		return 2
	case "":
		return 3
	}
	return -1
}
func newAutopilotSession(level, capSpec, tree string) (*autopilotSession, error) {
	if levelRank(level) < 0 || level == "" {
		return nil, fmt.Errorf("autopilot: invalid level %q", level)
	}
	if capSpec == "" {
		var atoms []string
		for _, atom := range atlas.Effects() {
			if !confirmGate[atom] {
				atoms = append(atoms, atom)
			}
		}
		capSpec = strings.Join(atoms, ",")
	}
	cap, err := advice.ParseCap(capSpec)
	if err != nil {
		return nil, err
	}
	if level == "auto" {
		for _, atom := range cap.Effects() {
			if confirmGate[atom] {
				return nil, fmt.Errorf("autopilot: auto envelope cannot name %s", atom)
			}
		}
	}
	if tree == "" {
		tree, err = os.Getwd()
		if err != nil {
			return nil, err
		}
	}
	tree, err = filepath.Abs(tree)
	if err != nil {
		return nil, err
	}
	tree, err = filepath.EvalSymlinks(tree)
	if err != nil {
		return nil, err
	}
	return &autopilotSession{level: level, cap: cap, tree: tree, confirm: &confirmState{fn: "bashy autopilot level " + level + " " + cap.String(), session: confirmSession(), answers: map[string]bool{}}}, nil
}
func autopilotEnvironment(env []string) (*autopilotSession, error) {
	get := func(key string) string {
		if env == nil {
			return os.Getenv(key)
		}
		value := ""
		for _, item := range env {
			if strings.HasPrefix(item, key+"=") {
				value = strings.TrimPrefix(item, key+"=")
			}
		}
		return value
	}
	level := get(autopilotLevelEnv)
	if level == "" {
		return nil, nil
	}
	s, err := newAutopilotSession(level, get(autopilotCapEnv), get(autopilotTreeEnv))
	if err == nil && get("BASHY_AUTOPILOT_CONFIRM") != "" {
		err = parseConfirmAnswers(get("BASHY_AUTOPILOT_CONFIRM"), s.confirm.answers)
	}
	return s, err
}
func (s *autopilotSession) context(ctx context.Context) context.Context {
	return advice.WithCap(context.WithValue(ctx, autopilotKey{}, s), s.cap)
}
func (s *autopilotSession) middleware(next interp.ExecHandlerFunc) interp.ExecHandlerFunc {
	return func(ctx context.Context, args []string) error {
		s.mu.Lock()
		yielded := s.confirm.yielded
		s.mu.Unlock()
		if yielded {
			return interp.ExitStatus(6)
		}
		if len(args) > 1 && baseName(args[0]) == "bashy" {
			// Keep recursive Bashy sessions on the same governance path. The
			// verb itself is control flow; each operation it launches is gated.
			var childArgs []string
			if args[1] == "autopilot" {
				childArgs = args[2:]
			} else if strings.HasPrefix(args[1], "-") {
				childArgs = append([]string{"level", s.level, s.cap.String(), "--"}, args...)
			}
			if childArgs != nil {
				hc := interp.HandlerCtx(ctx)
				parent := s
				if cap, ok := advice.CapFrom(ctx); ok {
					parent = &autopilotSession{level: s.level, cap: s.cap.Intersect(cap), tree: s.tree, confirm: s.confirm}
				}
				code, err := autopilotCommandContext(ctx, childArgs, hc.Stdin, hc.Stdout, hc.Stderr, parent)
				if err != nil {
					fmt.Fprintln(hc.Stderr, err)
				}
				if code == 6 {
					s.mu.Lock()
					s.confirm.yielded = true
					s.mu.Unlock()
				}
				if code != 0 {
					return interp.ExitStatus(code)
				}
				return nil
			}
		}
		return next(s.context(ctx), args)
	}
}

// env is a transparent command launcher; classify its operand rather than
// giving its child the generic env declaration. Unrecognised options fail closed.
func autopilotEffects(args []string) []string {
	if len(args) == 0 {
		return nil
	}
	if baseName(args[0]) == "bashy" && len(args) > 1 {
		return autopilotEffects(args[1:])
	}
	if baseName(args[0]) == "env" {
		i := 1
		for i < len(args) && strings.Contains(args[i], "=") && !strings.HasPrefix(args[i], "-") {
			i++
		}
		if i < len(args) && args[i] == "--" {
			i++
		}
		if i == len(args) {
			return declaredEffects("env")
		}
		if strings.HasPrefix(args[i], "-") {
			return nil
		}
		return autopilotEffects(args[i:])
	}
	return declaredEffects(args[0])
}

// gate shares @confirm's exact-token, session-bound, single-use queue. It is
// called at the audit/confirm boundary and by write opens. Serialising the
// decision (not execution) ensures parallel jobs raise only one pending item.
func (s *autopilotSession) gate(ctx context.Context, args, effects []string, over bool) (run bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stderr := safeHandlerStderr(ctx)
	if stderr == nil {
		stderr = os.Stderr
	}
	st := s.confirm
	if st.yielded {
		return false, interp.ExitStatus(6)
	}
	impact := impactOf(effects)
	if s.level == "observe" {
		fmt.Fprintf(stderr, "autopilot observe: %s (effects: %s)\n", renderArgv(args), renderEffects(effects))
	}
	if !over && impact != impactHigh {
		if s.level == "observe" && impact != impactNone {
			return false, s.record(ctx, args, effects, "deny", "observe describes without running", ask.Decision{})
		}
		return true, s.record(ctx, args, effects, "allow", "inside the envelope", ask.Decision{})
	}
	tok := confirmToken(args)
	yes, answered, err := st.resumeAnswer(ctx, tok, args)
	if err != nil {
		return false, err
	}
	if answered {
		if !yes {
			return false, interp.ExitStatus(confirmDeclinedStatus)
		}
		// The receipt logs before execution, including cap overrides.
		return true, nil
	}
	st.yielded = true
	id, err := raiseConfirmApproval(st.session, tok, renderArgv(args), args, effects)
	if logErr := s.record(ctx, args, effects, "yield", "person required: high impact, unknown, or outside envelope", ask.Decision{}, id); logErr != nil {
		return false, logErr
	}
	emitConfirmYield(stderr, st.fn, tok, renderArgv(args), renderEffects(effects), id, err)
	return false, interp.ExitStatus(6)
}
func (s *autopilotSession) record(ctx context.Context, args, effects []string, choice, reason string, d ask.Decision, approvalIDs ...string) error {
	argv, _ := audit.Redact(args)
	cap := s.cap
	if effective, ok := advice.CapFrom(ctx); ok {
		cap = effective
	}
	row := guardRecord(ctx, auditActor(), time.Now(), argv, effects, cap, nil, choice, d)
	row.Options = append(row.Options, decision.Option{ID: "yield"})
	if len(approvalIDs) > 0 {
		row.Links.ApprovalID = approvalIDs[0]
	}
	row.Scope.Level = s.level
	row.Scope.Session = s.confirm.session
	row.Reason = reason
	row.Key = decision.KeyOf(row.Question, row.Options)
	return decision.Append(row)
}
func (s *autopilotSession) receipt(ctx context.Context, args, effects []string) context.Context {
	return context.WithValue(ctx, confirmReceiptKey{}, func(d ask.Decision) error {
		return s.record(ctx, args, effects, "override", "person allowed the queued operation once", d)
	})
}

func (s *autopilotSession) openHandler() interp.OpenHandlerFunc {
	def := interp.DefaultOpenHandler()
	return func(ctx context.Context, path string, flag int, perm os.FileMode) (io.ReadWriteCloser, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if flag&(os.O_WRONLY|os.O_RDWR|os.O_CREATE|os.O_TRUNC|os.O_APPEND) == 0 {
			return def(ctx, path, flag, perm)
		}
		absolute := path
		if !filepath.IsAbs(absolute) {
			absolute = filepath.Join(handlerDir(ctx), path)
		}
		// Resolve existing ancestors as well as existing targets, including symlinks.
		target := filepath.Clean(absolute)
		ancestor := target
		var tail []string
		for {
			resolved, err := filepath.EvalSymlinks(ancestor)
			if err == nil {
				target = resolved
				for i := len(tail) - 1; i >= 0; i-- {
					target = filepath.Join(target, tail[i])
				}
				break
			}
			if !os.IsNotExist(err) {
				return nil, err
			}
			parent := filepath.Dir(ancestor)
			if parent == ancestor {
				return nil, err
			}
			tail = append(tail, filepath.Base(ancestor))
			ancestor = parent
		}
		rel, err := filepath.Rel(s.tree, target)
		outside := err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator))
		args := []string{"redirection", target, fmt.Sprint(flag)}
		effects := []string{atlas.EffWrite}
		ctx = s.context(ctx)
		ctx = s.receipt(ctx, args, effects)
		cap, _ := advice.CapFrom(ctx) // the session's, narrowed by an inner @guard
		run, err := s.gate(ctx, args, effects, outside || len(cap.Exceeded(effects)) > 0)
		if err != nil {
			return nil, err
		}
		if !run {
			return nopRWC{}, nil
		}
		return def(ctx, path, flag, perm)
	}
}
