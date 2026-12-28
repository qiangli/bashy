// Copyright (c) 2025 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/qiangli/bash/interp"
	"github.com/qiangli/bash/pathconv"
	outgit "github.com/qiangli/yoke/git"

	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/decision"
	"github.com/qiangli/yoke/pkg/policy/advice"
	"github.com/qiangli/yoke/pkg/policy/audit"
	"go.opentelemetry.io/otel/trace"
)

// The compliance audit: a tamper-evident, hash-chained record of every command
// the shell dispatches, with agent attribution and secrets stripped. It is the
// evidence half of the security uplift — the artifact a security team needs to
// answer "what did the agents run here, and prove it." It records; it never
// blocks unless a guard effect cap is present, and never reaches across an execve (that is
// the OS sandbox). Opt-in, off by default, and — like every AgentOS feature —
// never linked into the lean `cmd/bash` drop-in or active under --posix.
//
// Layering note: this is distinct from the sh engine's low-level
// BASHY_AUDIT_LOG raw-event hook. That writes one AuditEvent per simple command
// (builtins included) with no outcome; this writes the enriched, chained
// compliance record (resolved argv, atlas effects, exit, duration, actor). Two
// layers, two env vars.

// auditEnabled reports whether BASHY_AUDIT turns the compliance audit on. The
// value is either a boolean (default path) or an explicit log path.
func auditEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("BASHY_AUDIT"))) {
	case "", "0", "false", "off", "no":
		return false
	default:
		return true
	}
}

// auditPath is where the log lives: the BASHY_AUDIT value when it names a path,
// else a per-user default under the bashy home.
func auditPath() string {
	v := strings.TrimSpace(os.Getenv("BASHY_AUDIT"))
	switch strings.ToLower(v) {
	case "1", "true", "on", "yes":
		// a boolean-on: use the default path
	default:
		if v != "" {
			return v // an explicit path
		}
	}
	if home := strings.TrimSpace(os.Getenv("BASHY_HOME")); home != "" {
		return filepath.Join(home, "audit", "audit.jsonl")
	}
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		return filepath.Join(h, ".bashy", "audit", "audit.jsonl")
	}
	return filepath.Join(os.TempDir(), "bashy-audit", "audit.jsonl")
}

// effectsFor returns the Command Atlas security effects for a dispatched
// command name, so each audit record is self-describing about what the command
// could do. An external command the atlas does not know contributes no effects
// — recorded honestly rather than guessed.
func effectsFor(cmd string) []string {
	if e, ok := atlas.Lookup(baseName(cmd)); ok {
		return e.Effects
	}
	return nil
}

// namedOnlyByPath reports whether cmd is a path to a program outside the
// directories bashy was started to look in. Its name then says nothing about
// what it does: a script folder can carry its own `ls`.
func namedOnlyByPath(cmd string) bool {
	if !strings.ContainsAny(cmd, `/\`) {
		return runtime.GOOS == "windows" && strings.Contains(cmd, ":") // C:ls is in that drive's folder
	}
	dir := nativeDir(pathDir(cmd))
	if !filepath.IsAbs(dir) {
		return true
	}
	known := append(filepath.SplitList(os.Getenv("PATH")), "/bin", "/usr/bin", "/sbin", "/usr/sbin", "/usr/local/bin")
	if exe, err := os.Executable(); err == nil {
		known = append(known, filepath.Dir(exe))
	}
	return !slices.ContainsFunc(known, func(k string) bool {
		if !pathconv.IsAbs(k) {
			return false
		}
		if runtime.GOOS == "windows" {
			return strings.EqualFold(nativeDir(k), dir)
		}
		return filepath.Clean(k) == dir
	})
}

// pathDir is the directory part of a program path, in either spelling.
func pathDir(cmd string) string {
	if runtime.GOOS == "windows" {
		cmd = cmd[:strings.LastIndexAny(cmd, `/\\`)+1]
		if len(cmd) > 3 {
			cmd = strings.TrimRight(cmd, `/\\`)
		}
		return cmd
	}
	return filepath.Dir(cmd)
}

// effectsForCtx is effectsFor with the author's word as the fallback: inside
// an @effects function a command the atlas does not know carries the
// declaration (advice.WithVouch) instead of "unknown".
func effectsForCtx(ctx context.Context, args []string) []string {
	if _, capped := currentCap(ctx); capped {
		name := normalizeCommandName(baseName(args[0]))
		if namedOnlyByPath(args[0]) || !inProcess(name) && readerFor(ctx).startsAnother(args[0]) {
			return callVouch(ctx) // a file called ls is not ls
		}
		if strings.ContainsAny(args[0], `/\`) && onlyReads(effectsFor(args[0])) && !systemReads(args) {
			return callVouch(ctx)
		}
	}
	if e := effectsFor(args[0]); e != nil {
		if atlas.NamesOutputFile(args) && !slices.Contains(e, atlas.EffWrite) {
			e = append(slices.Clone(e), atlas.EffWrite)
		}
		return e
	}
	if v, ok := advice.VouchFrom(ctx); ok {
		return v
	}
	return nil
}

// auditHandler is the outermost ExecHandler middleware: it runs the command,
// then appends one chained record capturing the resolved argv (secrets masked),
// the atlas effects, the outcome, and the actor. It always returns the
// command's real result unchanged unless a guard cap denies execution. Caps
// are enforced even with a nil audit writer; logging itself is best-effort.
func auditHandler(w *audit.Writer, actor audit.Actor, host string) func(interp.ExecHandlerFunc) interp.ExecHandlerFunc {
	return func(next interp.ExecHandlerFunc) interp.ExecHandlerFunc {
		return func(ctx context.Context, args []string) error {
			if len(args) == 0 {
				return next(ctx, args)
			}
			if session := autopilotFrom(ctx); session != nil {
				start := time.Now()
				effects := containedEffects(ctx, args[0], autopilotEffects(args))
				cap, _ := advice.CapFrom(ctx)
				choice := "allow"
				ctx = context.WithValue(ctx, confirmReceiptKey{}, func(d ask.Decision) error {
					choice = "override"
					return session.record(ctx, args, effects, "override", "person allowed the queued operation once", d)
				})
				run, err := session.gate(ctx, args, effects, len(cap.Exceeded(effects)) > 0)
				if err == nil && run {
					err = next(ctx, args)
				} else {
					choice = "deny"
					if status, _ := exitStatusOf(err); status == 6 {
						choice = "yield"
					}
				}
				if w != nil {
					argv, masked := audit.Redact(args)
					status, _ := exitStatusOf(err)
					_, _ = w.Append(audit.Record{Time: start.UTC().Format(time.RFC3339Nano), Actor: actor, Argv: argv, Binary: baseName(args[0]), Cwd: safeHandlerDir(ctx), Effects: effects, Host: host, Decision: choice, Exit: status, DurationMs: time.Since(start).Milliseconds(), Redactions: masked})
				}
				return err
			}
			start := time.Now()

			effects := limitEffects(ctx, args)
			if _, guarded := advice.CapFrom(ctx); !guarded || gatewayOrigin(ctx) {
				// A @guard keeps its own reading: a gateway cap does not widen it.
				if ge, ok := gatewayAuditEffects(ctx, args); ok {
					effects = ge
				}
			}
			effects = containedEffects(ctx, args[0], effects)
			choice := "allow"
			var err error

			cap, capped := advice.CapFrom(ctx)
			var gwCap *GatewayCap
			if !capped {
				// The environment-carried gateway cap governs this shell
				// even though no rung has put it on the context yet (the
				// gateway middleware just inside installs it there).
				if g, present, gerr := GatewayCapFromEnv(nil); gerr == nil && present {
					cap, capped = g.Cap, true
					gwCap = &g
				}
			}
			var over []string
			if capped {
				over = cap.Exceeded(effects)
				if len(over) > 0 {
					choice = "deny"
					if gwCap != nil {
						// A gateway refusal names the gateway cause and
						// the run_tool fix, not the @guard spelling.
						if stderr := safeHandlerStderr(ctx); stderr != nil {
							fmt.Fprint(stderr, gatewayRefusalText(gatewayOffenderArgv(args, cap), effects, over, *gwCap))
						}
					} else {
						reportCapDenial(ctx, args[0], effects, over, cap)
						noteLimitOver(ctx, effects)
					}
				}
			}
			if choice == "allow" && ctx.Value(gitGuardKey{}) != nil {
				var gitArgs []string
				if normalizeCommandName(baseName(args[0])) == "git" {
					gitArgs = args[1:]
				} else if own, ok := ownGit(safeHandlerDir(ctx), args); ok {
					gitArgs = own
				}
				if len(gitArgs) > 0 {
					if hookErr := outgit.RefuseHooksForArgv(ctx, safeHandlerDir(ctx), gitArgs); hookErr != nil {
						choice = "deny"
						noteLimitStop(ctx)
						if stderr := safeHandlerStderr(ctx); stderr != nil {
							fmt.Fprintf(stderr, "bashy: git: %v; run this command outside @guard after reviewing the hook\n", hookErr)
						}
					}
				}
			}

			var override *decision.Record
			if _, ok := confirmStateFrom(ctx); ok {
				// Log explicit authority before the approved operation can take effect.
				receipt := func(d ask.Decision) error {
					argv, _ := audit.Redact(args)
					row := guardRecord(ctx, actor, start, argv, effects, cap, over, "override", d)
					if err := decision.Append(row); err != nil {
						return fmt.Errorf("recording confirmation override: %w", err)
					}
					override = &row
					return nil
				}
				ctx = context.WithValue(ctx, confirmReceiptKey{}, receipt)
			}
			if choice == "deny" {
				// 126 like the @effects boundary denial (capDeniedStatus): the
				// command was found but refused — distinct from the command's
				// own failure, which a silent 1 was indistinguishable from.
				err = interp.ExitStatus(capDeniedStatus)
			} else {
				err = next(ctx, args)
			}

			if !capped && w == nil && override == nil {
				return err
			}
			status, known := exitStatusOf(err)
			argv, masked := audit.Redact(args)
			if override != nil {
				choice = "override"
			}
			var auditHash string
			if w != nil {
				rec := audit.Record{
					Time:       start.UTC().Format(time.RFC3339Nano),
					Actor:      actor,
					Argv:       argv,
					Binary:     baseName(args[0]),
					Cwd:        safeHandlerDir(ctx),
					Effects:    effects,
					Host:       host,
					Decision:   choice,
					Exit:       status,
					DurationMs: time.Since(start).Milliseconds(),
					Redactions: masked,
				}
				// Best-effort: a failed append must not break the command. It is
				// still notable — the record simply does not land, and Verify will
				// show a shorter chain, not a corrupt one.
				stored, _ := w.Append(rec)
				auditHash = stored.Hash
			}
			if capped || override != nil {
				var row decision.Record
				var logErr error
				if override != nil {
					row = *override
				} else {
					row = guardRecord(ctx, actor, start, argv, effects, cap, over, choice, ask.Decision{})
					row.Links.AuditHash = auditHash
					logErr = decision.Append(row)
				}
				if logErr == nil {
					result := decision.Outcome{Status: "failed"}
					if known {
						result.Exit = &status
						if status == 0 {
							result.Status = "ok"
						}
					}
					row.Ref, row.ID, row.At = row.ID, decision.NewID(), time.Now().UTC()
					row.Outcome = &result
					row.Links.AuditHash = auditHash
					logErr = decision.Append(row)
				}
				if logErr != nil {
					if stderr := safeHandlerStderr(ctx); stderr != nil {
						fmt.Fprintf(stderr, "bashy: recording guard decision: %v\n", logErr)
					}
				}
			}
			return err
		}
	}
}

// A receipt is filled only when @confirm redeems a matching, recorded grant.
type confirmReceiptKey struct{}

func guardRecord(ctx context.Context, actor audit.Actor, start time.Time, argv, effects []string, cap advice.Cap, over []string, choice string, resume ask.Decision) decision.Record {
	id := decision.NewID()
	links := decision.Links{TraceID: id}
	if sc := trace.SpanContextFromContext(ctx); sc.IsValid() {
		links.TraceID = sc.TraceID().String()
		links.SpanID = sc.SpanID().String()
	}
	authority := "cap:" + cap.String()
	who := decision.Decider{Kind: "rule", ID: "effect-cap", Version: "effect-cap-v1"}
	why := "effects fit the active cap"
	if len(over) > 0 {
		why = "outside the active cap: " + strings.Join(over, ",")
	}
	if resume.Allowed() {
		links.ApprovalID = resume.ApprovalID
		authority = "approval:" + links.ApprovalID
		who = decision.Decider{Kind: "runtime", ID: "confirm", Version: "confirm-resume-v1"}
		why = "explicit resume matched the approved operation"
	}
	return decision.Record{
		ID: id, At: start.UTC(), Kind: decision.Guard, Question: "Run " + renderArgv(argv) + "?",
		Options: []decision.Option{{ID: "allow"}, {ID: "deny"}, {ID: "override"}}, Choice: choice, Reason: why,
		Decider: who, Via: "runtime", Authority: authority, Actor: actor, Links: links, Ref: resume.RecordID,
		Subject: decision.Subject{Argv: argv, Effects: effects, Cwd: safeHandlerDir(ctx)},
		Scope:   decision.Scope{Session: actor.Session, Run: os.Getenv("BASHY_EPISODE"), Sprint: os.Getenv("BASHY_SPRINT"), Story: os.Getenv("WEAVE_STORY"), Cap: cap.Effects()},
		Replay:  map[string]any{"exceeded": over, "contained_net": containNetFrom(ctx), "approved_by": resume.By},
	}
}

// reportCapDenial tells the caller WHY a command was refused under an effect
// cap (@guard / @effects): which effects it needs that the cap lacks, where its
// classification came from, and what would admit it. A denial is never silent
// — an agent that sees only a bare non-zero status retries blind (Sprint 322
// #1169: `python` under @effects("read,exec") exited 1 with empty output three
// times).
func reportCapDenial(ctx context.Context, cmd string, effects, over []string, cap advice.Cap) {
	stderr := safeHandlerStderr(ctx)
	if stderr == nil {
		return
	}
	name := baseName(cmd)
	if len(effects) == 0 {
		fmt.Fprintf(stderr, "bashy: %s: denied by the effect cap %s: its effects are unknown (not in the Command Atlas); "+
			"run it inside an @effects(\"...\") function that declares what it does\n", name, cap)
		return
	}
	why := "declared by the enclosing @effects"
	if e, ok := atlas.Lookup(name); ok {
		why = "the Command Atlas classifies it " + strings.Join(e.Effects, ",")
		if e.Group == atlas.GroupToolchains {
			why += "; a toolchain runs arbitrary code that can write: build outputs, caches such as __pycache__, its own provisioning"
		}
		if len(e.Effects) != len(effects) {
			why += "; net is dropped under @contain"
		}
	}
	fix := "declare " + strings.Join(over, ",") + " in @effects/@guard to run it"
	if slices.Contains(over, atlas.EffNet) && !containNetFrom(ctx) {
		fix += ", or add @contain(net: \"deny\") to run it without network"
	}
	fmt.Fprintf(stderr, "bashy: %s: denied by the effect cap %s: needs %s (%s); %s\n",
		name, cap, strings.Join(over, ","), why, fix)
}

// safeHandlerStderr is the command's stderr, or nil when ctx carries no
// handler context (a handler driven directly, as unit tests do).
func safeHandlerStderr(ctx context.Context) (w io.Writer) {
	defer func() {
		if recover() != nil {
			w = nil
		}
	}()
	return interp.HandlerCtx(ctx).Stderr
}

// newAuditWriter opens the configured audit log, or returns nil (disabled or
// unopenable — auditing degrades to off, it never aborts the shell).
func newAuditWriter() *audit.Writer {
	if !auditEnabled() {
		return nil
	}
	w, err := audit.Open(auditPath())
	if err != nil {
		return nil
	}
	return w
}

// auditActor resolves the accountable identity for this shell session, adding
// the tool/model the fleet launcher recorded on the way in.
func auditActor() audit.Actor {
	a := audit.ActorFromEnv()
	if a.Model == "" {
		a.Model = strings.TrimSpace(os.Getenv("BASHY_AGENT_MODEL"))
	}
	return a
}

func auditHost() string {
	h, _ := os.Hostname()
	return h
}
