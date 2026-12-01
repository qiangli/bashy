package agentos

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/qiangli/bash/expand"
	"github.com/qiangli/bash/interp"
	"github.com/qiangli/bash/syntax"
	"github.com/qiangli/yoke/pkg/decision"
)

func runAutopilot(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	code, err := autopilotCommand(args, stdin, stdout, stderr)
	if err != nil {
		fmt.Fprintln(stderr, err)
	}
	return code
}
func autopilotCommand(args []string, stdin io.Reader, stdout, stderr io.Writer, parents ...*autopilotSession) (int, error) {
	return autopilotCommandContext(context.Background(), args, stdin, stdout, stderr, parents...)
}
func autopilotCommandContext(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, parents ...*autopilotSession) (int, error) {
	if len(args) > 0 && args[0] == "run" {
		return autopilotRun(ctx, args[1:], stdin, stdout, stderr, parents...)
	}
	if len(args) > 0 && args[0] == "stop" {
		return autopilotStop(args[1:], stdout)
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(stdout, "Usage: bashy autopilot run --level L [--cap ATOMS] [--tree DIR] --until CHECK [--max-steps N] [--time DUR] -- STEP CMD\n       bashy autopilot stop RUN\n       bashy autopilot level LEVEL [EFFECTS] [--confirm=TOKEN:yes] -- COMMAND\n       bashy autopilot level\nLevels: observe, approve, auto. EFFECTS is a comma-separated @guard cap.\nHigh-impact and unknown commands wait for a person at every level.\nChildren may only narrow. External descendants require @contain.")
		return 0, nil
	}
	if len(args) == 0 || args[0] != "level" {
		return 2, fmt.Errorf("usage: bashy autopilot level [observe|approve|auto [EFFECTS] [--confirm=TOKEN:yes] -- COMMAND]")
	}
	parent, err := autopilotEnvironment(nil)
	if len(parents) > 0 {
		parent = parents[0]
		err = nil
	}
	if err != nil {
		return 2, err
	}
	if len(args) == 1 {
		level := "unset"
		if parent != nil {
			level = parent.level
		}
		fmt.Fprintln(stdout, level)
		return 0, nil
	}
	level := args[1]
	capSpec, answers := "", ""
	i := 2
	for i < len(args) && args[i] != "--" {
		switch {
		case strings.HasPrefix(args[i], "--confirm="):
			answers = strings.TrimPrefix(args[i], "--confirm=")
		case capSpec == "" && !strings.HasPrefix(args[i], "-"):
			capSpec = args[i]
		default:
			return 2, fmt.Errorf("autopilot: unexpected envelope argument %q", args[i])
		}
		i++
	}
	if i == len(args) || i+1 == len(args) {
		return 2, fmt.Errorf("autopilot: -- COMMAND is required")
	}
	tree := ""
	if parent != nil {
		tree = parent.tree
		if capSpec == "" {
			capSpec = parent.cap.String()
		}
	}
	s, err := newAutopilotSession(level, capSpec, tree)
	if err != nil {
		refused := &autopilotSession{level: level, confirm: &confirmState{session: confirmSession()}}
		if logErr := refused.levelRecord("refuse", err.Error()); logErr != nil {
			return 2, fmt.Errorf("%w; recording refusal: %v", err, logErr)
		}
		return 2, err
	}
	choice := "set"
	if parent != nil {
		s.confirm.session = parent.confirm.session
		for token, answer := range parent.confirm.answers {
			s.confirm.answers[token] = answer
		}
		choice = "narrow"
		if levelRank(level) > levelRank(parent.level) || len(parent.cap.Exceeded(s.cap.Effects())) > 0 {
			err = s.levelRecord("refuse", "a child cannot widen its parent's level or envelope")
			if err != nil {
				return 1, err
			}
			return 126, fmt.Errorf("autopilot: a child cannot widen its parent; start a new owner-authorized session")
		}
	}
	if answers != "" {
		if err = parseConfirmAnswers(answers, s.confirm.answers); err != nil {
			return 2, err
		}
	}
	command := args[i+1:]
	if baseName(command[0]) == "bashy" {
		for _, arg := range command[1:] {
			if arg == "-c" || !strings.HasPrefix(arg, "-") {
				break
			}
			if arg == "--posix" {
				return 2, fmt.Errorf("autopilot: --posix cannot enforce a level")
			}
		}
	}
	if err = s.levelRecord(choice, "owner-set envelope for the launched command"); err != nil {
		return 1, err
	}
	return executeAutopilot(ctx, s, command, answers, stdin, stdout, stderr)
}

func executeAutopilot(ctx context.Context, s *autopilotSession, command []string, answers string, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	if err := ctx.Err(); err != nil {
		return 1, err
	}
	env := os.Environ()
	for key, value := range map[string]string{autopilotLevelEnv: s.level, autopilotCapEnv: s.cap.String(), autopilotTreeEnv: s.tree, "BASHY_SESSION_CLAIM": s.confirm.session, "BASHY_AUTOPILOT_CONFIRM": answers} {
		env = append(stripEnvKey(env, key), key+"="+value)
	}
	source := quoteArgs(command)
	lang := syntax.LangBash
	// Interpret an explicitly requested Bashy script in this session, so the
	// final result seals a yield even if shell control flow later returns zero.
	if baseName(command[0]) == "bashy" {
		shellArgs := command[1:]
		if len(shellArgs) > 0 && shellArgs[0] == "--bashsharp" {
			lang = syntax.LangBashPP
			shellArgs = shellArgs[1:]
		}
		if len(shellArgs) == 2 && shellArgs[0] == "-c" {
			source = shellArgs[1]
		} else if len(shellArgs) == 1 && !strings.HasPrefix(shellArgs[0], "-") {
			path := shellArgs[0]
			if !filepath.IsAbs(path) {
				path = filepath.Join(s.tree, path)
			}
			b, e := os.ReadFile(path)
			if e != nil {
				return 1, e
			}
			source = string(b)
		} else {
			return 2, fmt.Errorf("autopilot: use bashy [--bashsharp] -c SCRIPT or bashy FILE")
		}
	}
	prog, err := syntax.NewParser(syntax.Variant(lang)).Parse(strings.NewReader(source), "autopilot")
	if err != nil {
		return 2, err
	}
	// A phase owns its commands, including background work. Close admission,
	// cancel, and join them before the runner starts another phase or writes a stop.
	phaseCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var jobs sync.WaitGroup
	var admission sync.Mutex
	closed := false
	lifecycle := func(next interp.ExecHandlerFunc) interp.ExecHandlerFunc {
		return func(callCtx context.Context, argv []string) error {
			admission.Lock()
			if closed || callCtx.Err() != nil {
				admission.Unlock()
				return context.Canceled
			}
			jobs.Add(1)
			admission.Unlock()
			defer jobs.Done()
			return next(callCtx, argv)
		}
	}
	opts := []interp.RunnerOption{interp.ExecProcessGroups(true), interp.ExecHandlers(lifecycle), interp.Lang(lang), interp.Env(expand.ListEnviron(env...)), interp.Dir(s.tree)}
	opts = wireExec(opts, false, env, stdin, stdout, stderr, false, s)
	opts = append(opts, interp.ExecHandlers(func(next interp.ExecHandlerFunc) interp.ExecHandlerFunc {
		return func(callCtx context.Context, argv []string) error {
			var mu sync.Mutex
			finished := false
			stop := context.AfterFunc(callCtx, func() {
				time.AfterFunc(2*time.Second, func() {
					mu.Lock()
					defer mu.Unlock()
					if termination, ok := callCtx.Value(autopilotRunKey{}).(*autopilotTermination); !finished && ok {
						termination.mu.Lock()
						termination.forced = true
						termination.mu.Unlock()
					}
				})
			})
			err := next(callCtx, argv)
			mu.Lock()
			finished = true
			mu.Unlock()
			stop()
			return err
		}
	}))
	runner, err := interp.New(opts...)
	if err != nil {
		return 1, err
	}
	err = runner.Run(phaseCtx, prog)
	admission.Lock()
	closed = true
	admission.Unlock()
	cancel()
	runner.Reset()
	jobs.Wait()
	s.mu.Lock()
	yielded := s.confirm.yielded
	s.mu.Unlock()
	if yielded {
		return 6, nil
	}
	if err == nil {
		return 0, nil
	}
	var status interp.ExitStatus
	if errors.As(err, &status) {
		return int(status), err
	}
	return 1, err
}
func (s *autopilotSession) levelRecord(choice, reason string) error {
	row := decision.Record{Kind: decision.Level, Question: "Set autonomy level " + s.level + "?", Options: []decision.Option{{ID: "set"}, {ID: "narrow"}, {ID: "raise"}, {ID: "refuse"}}, Choice: choice, Reason: reason, Decider: decision.Decider{Kind: "runtime", ID: "autopilot", Version: "autopilot-v1"}, Via: "runtime", Authority: "level:" + s.level, Scope: decision.Scope{Level: s.level, Cap: s.cap.Effects(), Session: s.confirm.session}}
	row.Key = decision.KeyOf(row.Question, row.Options)
	return decision.Append(row)
}
