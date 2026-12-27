package agentos

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/qiangli/bash/expand"
	"github.com/qiangli/bash/interp"
	"github.com/qiangli/bash/syntax"

	"github.com/bashsharp/bashsharp/cli"
	"github.com/qiangli/yoke/pkg/dag"
	"github.com/qiangli/yoke/pkg/policy/advice"
)

// runSkillBashSharp uses the same decorator-aware execution seam as dag
// bodies (dagBashPPInterp): dag's CapExecHandler outermost, so a @guard cap
// inside the body denies exactly as it does in a dag target, and the host's
// job carrier, so `cmd &` in a skill body is the same probeable job it is
// everywhere else. The body handed in is the one unit yoke's catalog
// extracted (pkg/unit.BashSharpBody) — this seam never re-reads fences.
//
// A body that says what it writes is run as the script file it would be: that
// limit holds a whole process.
func runSkillBashSharp(ctx context.Context, dir string, env []string, body string, stdout, stderr io.Writer) (code int, err error) {
	if heldBody([]byte(body)) {
		return runHeldBody(ctx, "SKILL.md", dir, env, body, nil, stdout, stderr)
	}
	path, rec := startRan([]byte(body), dir)
	checks := &passedChecks{}
	ctx = context.WithValue(ctx, ranChecksKey{}, checks)
	ctx, stops := withLimitRoot(ctx)
	defer func() {
		if path != "" {
			checks.ranSnapshot(&rec)
			rec.LimitRefused = stops.n.Load() > 0
			rec.finish(code)
			saveRan(path, rec)
		}
	}()
	prog, err := syntax.NewParser(syntax.Variant(syntax.LangBashPP)).Parse(strings.NewReader(body), "SKILL.md")
	if err != nil {
		return 2, err
	}
	checks.declare("SKILL.md", prog)
	opts := []interp.RunnerOption{
		interp.Lang(syntax.LangBashPP),
		interp.Dir(dir),
		interp.Env(expand.ListEnviron(env...)),
		interp.ExecHandlers(watchLimit(dag.CapExecHandler())),
	}
	if carrier := cli.JobCarrier(); carrier != nil {
		opts = append(opts, interp.WithJobCarrier(carrier))
	}
	opts = wireExec(opts, false, env, nil, stdout, stderr, false)
	runner, err := interp.New(opts...)
	if err != nil {
		return 1, err
	}
	code, err = dagExitCodeFromErr(runner.Run(ctx, prog))
	return stops.scriptStatus(code), err
}

// bodyNameEnv tells the bashy that runs a body, as FILE:NAME, what $0 is in it.
const bodyNameEnv = "BASHY_BODY_NAME"

var bodyName string

// runHeldBody runs a body that opens with `# Writes only: FILES` or `# One at a
// time: NAME` in a bashy of its own, held to that. It runs nothing where it cannot pass on a limit that
// the caller set.
func runHeldBody(ctx context.Context, name, dir string, env []string, body string, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	if _, limited := advice.CapFrom(ctx); limited || gatewayOrigin(ctx) || len(runClaims) > 0 {
		fmt.Fprintln(stderr, "bashy: not run: this body says what it writes or that it takes turns, and bashy cannot hold it to that and to the limit around it at once; save it as a script file")
		return capDeniedStatus, nil
	}
	tmp, err := os.MkdirTemp("", "bashy-body-")
	if err != nil {
		return 1, err
	}
	defer os.RemoveAll(tmp)
	file := filepath.Join(tmp, "body.bsh")
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		return 1, err
	}
	cmd := exec.CommandContext(ctx, bashySelfPath(), "--bashsharp", file)
	if env == nil {
		env = os.Environ()
	}
	cmd.Env = append(slices.Clone(env), bodyNameEnv+"="+file+":"+name)
	cmd.Dir, cmd.Stdin, cmd.Stdout, cmd.Stderr = dir, stdin, stdout, stderr
	err = cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if code := exit.ExitCode(); code >= 0 {
			return code, nil
		}
		return 1, err // ended by a signal
	}
	if err != nil {
		return 1, err
	}
	return 0, nil
}
