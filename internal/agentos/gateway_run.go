package agentos

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/qiangli/bash/interp"
	"github.com/qiangli/coreutils/tool"
	yokemcp "github.com/qiangli/yoke/mcp"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/bus"
)

type gatewayDescription struct {
	Group   string   `json:"group"`
	Effects []string `json:"effects"`
	Plan    string   `json:"plan,omitempty"`
	Digest  string   `json:"digest,omitempty"`
}

func (p *gatewayPlan) describe(ctx context.Context, in yokemcp.RunToolInput) (gatewayDescription, error) {
	argv := gatewayArgv(in)
	group, effects := p.classify(argv)
	info := gatewayDescription{Group: group, Effects: effects}
	if group != "approve" {
		return info, nil
	}
	preview := *p
	preview.preview = true
	preview.admitted = argv
	out, err := preview.run(ctx, in)
	if err != nil {
		return info, err
	}
	if out.ExitCode != 0 {
		return info, fmt.Errorf("gateway preview failed: %s; check the arguments and ask again", out.Stderr)
	}
	info.Plan = out.Stdout
	binding, err := json.Marshal([]any{argv, in.Dir, in.Env, in.Stdin, info})
	if err != nil {
		return info, err
	}
	info.Digest = fmt.Sprintf("%x", sha256.Sum256(binding))
	return info, nil
}

// Only applets declaring the common local-preview contract can enter their
// effect planner. A foreign executable must never be probed with a guessed flag.
func (p *gatewayPlan) previewLeaf(ctx context.Context, in yokemcp.RunToolInput, effects, env []string) error {
	hc := interp.HandlerCtx(ctx)
	argv := append([]string{in.Name}, in.Args...)
	fmt.Fprintf(hc.Stdout, "command %q\neffects %s\nworkdir %q\n", argv, strings.Join(effects, ", "), hc.Dir)
	if p.external(in.Name) {
		fmt.Fprintf(hc.Stdout, "no preview; runs contained in %s\n", hc.Dir)
		return nil
	}
	t := tool.Lookup(in.Name)
	previewFlag := "--dry-run"
	if t != nil && slices.Contains([]string{"tee", "sed", "patch"}, t.Name) {
		previewFlag = "--explain"
	}
	if in.Env["VSC_PROFILE"] == "cert" || t == nil || (t.PreviewLevel != "local-preview" && previewFlag != "--explain") {
		fmt.Fprintln(hc.Stdout, "no preview")
		return nil
	}
	// A second spelling of the preview switch can disable it during flag parsing.
	for _, arg := range in.Args {
		name, _, _ := strings.Cut(strings.ReplaceAll(arg, "_", "-"), "=")
		if name == "--dry-run" {
			previewFlag = "--explain"
		}
	}
	rc := &tool.RunContext{Ctx: ctx, Dir: hc.Dir, Env: env, FS: tool.NewLocalFS(), Stdio: tool.Stdio{In: strings.NewReader(""), Out: hc.Stdout, Err: hc.Stderr}}
	if status := t.Run(rc, append([]string{previewFlag}, in.Args...)); status != 0 {
		return interp.ExitStatus(status)
	}
	if in.Name == "cp" || in.Name == "mv" {
		for _, arg := range in.Args {
			path := arg
			if !filepath.IsAbs(path) {
				path = filepath.Join(hc.Dir, path)
			}
			st, err := os.Stat(path)
			if err != nil || !st.Mode().IsRegular() {
				continue
			}
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			hash := sha256.New()
			_, err = io.Copy(hash, f)
			f.Close()
			if err != nil {
				return err
			}
			fmt.Fprintf(hc.Stdout, "file %q sha256 %x\n", arg, hash.Sum(nil))
		}
	}
	return nil
}

func dispatchGateway(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("gateway "+args[0], flag.ContinueOnError)
	flags.SetOutput(stderr)
	task := flags.String("task", "", "gateway task id")
	key := flags.String("key", "", "gateway idempotency key")
	caller := flags.String("caller", "", "gateway caller reference")
	digest := flags.String("approved-plan", "", "locally settled plan digest")
	sep := slices.Index(args, "--")
	if sep < 1 || sep+1 >= len(args) || flags.Parse(args[1:sep]) != nil || flags.NArg() != 0 {
		fmt.Fprintln(stderr, "usage: bashy gateway run|plan --caller REF -- COMMAND [ARG...]")
		return 2
	}
	argv := args[sep+1:]
	dir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 126
	}
	in := yokemcp.RunToolInput{Name: "bashy", Args: argv, Dir: dir}
	var expected string
	if path := gatewayInputPath(*task, *key); path != "" {
		data, readErr := os.ReadFile(path)
		if readErr == nil {
			var saved gatewaySavedInput
			if json.Unmarshal(data, &saved) != nil || !slices.Equal(argv, gatewayArgv(saved.Input)) {
				fmt.Fprintln(stderr, "the plan changed; ask again")
				return 126
			}
			in, expected = saved.Input, saved.Digest
			dir = in.Dir
		} else if !errors.Is(readErr, os.ErrNotExist) {
			fmt.Fprintf(stderr, "gateway plan unavailable: %v; ask again\n", readErr)
			return 126
		}
	}
	p, err := loadGatewayPlan()
	if err != nil {
		fmt.Fprintf(stderr, "gateway policy: %v; check the host gateway defaults\n", err)
		return 126
	}
	if leaseMsg := gatewayLeaseTokenRefusal(dir, argv); leaseMsg != "" {
		fmt.Fprint(stderr, leaseMsg)
		return 126
	}
	if gatewayGitMerge(dir, argv) {
		fmt.Fprintln(stderr, gatewayGitAdvice(argv))
		return 126
	}
	group, effects := p.classify(argv)
	if msg := gatewayTypedHint(group, argv); msg != "" {
		fmt.Fprint(stderr, msg)
		return 127
	}
	if group != "approve" && group != "allow" && group != "audit" {
		out := gatewayDenied(argv[0], group, effects).StructuredContent.(yokemcp.RunToolOutput)
		if argv[0] == "git" && atlas.GitReadRefusal(argv) == "" {
			out.Stderr = "Git reads need a live connection, so bring the paired computer online, run `outpost restart` there if disconnected and retry with the workspace directory.\n"
		}
		fmt.Fprint(stderr, out.Stderr)
		return out.ExitCode
	}
	if p.external(argv[0]) {
		if _, err := p.table.Workspace(dir); err != nil {
			fmt.Fprintln(stderr, err)
			return 126
		}
	}
	info, err := p.describe(ctx, in)
	if err != nil {
		if *digest != "" || expected != "" {
			fmt.Fprintln(stderr, "the plan changed; ask again")
		} else {
			fmt.Fprintln(stderr, err)
		}
		return 126
	}
	if expected != "" && expected != info.Digest {
		fmt.Fprintln(stderr, "the plan changed; ask again")
		return 126
	}
	if args[0] == "plan" {
		if err := json.NewEncoder(stdout).Encode(info); err != nil {
			return 1
		}
		return 0
	}
	if group == "approve" && *digest == "" {
		fmt.Fprintln(stderr, "gateway approval required; request pull-route approval")
		return 126
	}
	if *digest != info.Digest {
		fmt.Fprintln(stderr, "the plan changed; ask again")
		return 126
	}
	if group == "approve" {
		p.admitted = argv
	}
	actor := auditActor()
	if *caller != "" {
		actor.Human = *caller
	}
	// Pull collects both streams as the command answer. The MCP server's
	// stderr fallback would prepend an audit row to that answer.
	if auditEnabled() {
		p.audit = mcpAuditFor(actor)
	}
	if f := takeGatewayRecordPipe(); f != nil && (argv[0] == "todo" || argv[0] == "sprint") {
		if record, ok := bus.ProveGatewayParent(f, bus.DirectConductorParent()); ok {
			if display := gatewayDisplayRecord(record.Owner, record.Client); display.Owner != "" {
				ctx = context.WithValue(ctx, gatewayRecordKey{}, display)
			}
		}
	} else if f != nil {
		f.Close()
	}
	if *caller != "" {
		ctx = WithGatewayCaller(ctx, *caller)
	}
	out, err := p.run(ctx, in)
	if err != nil {
		fmt.Fprintf(stderr, "gateway: %v; check the host policy and arguments\n", err)
		return 126
	}
	fmt.Fprint(stdout, out.Stdout)
	fmt.Fprint(stderr, out.Stderr)
	return out.ExitCode
}

// The sync response and pull directive share a host and task identity. Preserve
// the exact MCP input (including dir and stdin) without claiming the task.
type gatewaySavedInput struct {
	Input  yokemcp.RunToolInput
	Digest string
}

func gatewayInputPath(task, key string) string {
	if task == "" || key == "" {
		return ""
	}
	b, _ := json.Marshal([]string{task, key})
	return filepath.Join(effectiveBashyHome(os.Getenv("BASHY_HOME")), "gateway", "previews", fmt.Sprintf("%x.json", sha256.Sum256(b)))
}

func rememberGatewayInput(task, key string, in yokemcp.RunToolInput, digest string) error {
	path := gatewayInputPath(task, key)
	if path == "" {
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.Marshal(gatewaySavedInput{in, digest})
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".preview-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = os.Link(f.Name(), path); errors.Is(err, os.ErrExist) {
		old, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		if !bytes.Equal(old, data) {
			return errors.New("the plan changed; ask again")
		}
		return nil
	}
	return err
}

// effectiveBashyHome resolves an unset BASHY_HOME to the default ~/.bashy.
func effectiveBashyHome(v string) string {
	if v = strings.TrimSpace(v); v == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			h = os.TempDir()
		}
		v = filepath.Join(h, ".bashy")
	}
	return filepath.Clean(v)
}
