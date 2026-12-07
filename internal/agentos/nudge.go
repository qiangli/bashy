// Copyright (c) 2025 qiangli
// See LICENSE for licensing information

// The proactive half of the nudge subsystem (the advisor is the reactive half).
// When an agent uses a legacy tool that has a better agentic counterpart, bashy
// emits ONE rate-limited hint pointing at it — never changing the tool's
// behavior. First nudge: cd/pushd/popd → suggest `awd` (run one command
// elsewhere without leaking the shell's cwd).
//
// Prime invariant: help, don't obstruct. Nudges are stderr-only (stdout stays
// pure data), rate-limited to once per (tool, session) so they teach without
// becoming noise, and fully silenceable. They are observers — they never block
// or alter the command.
package agentos

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"strings"

	"github.com/qiangli/bash/interp"

	"github.com/qiangli/coreutils/pkg/nudge"
	"github.com/qiangli/coreutils/pkg/weavecli"
	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/fleet"
)

const nudgeSchemaVersion = nudge.SchemaVersion

// nudger emits proactive tool-hints, rate-limited via the shared session memory.
type nudger struct {
	agent bool
	mem   *memory
	w     io.Writer
	live  *adoptionLive // notes emitted hints for the execution record; nil-safe
}

// newNudger shares the advisor's memory so hint rate-limiting is per session.
func newNudger(mem *memory) *nudger {
	return &nudger{agent: weavecli.IsAgentDriven(), mem: mem, w: os.Stderr, live: processAdoption()}
}

// onAudit is the [interp.WithAuditHandler] callback. It fires once per simple
// command (post-expansion); we act only on watched tools, once per session.
// Builtins (cd/pushd/popd) get the awd nudge; external search tools (grep/find)
// get an argv-conditioned routing hint toward --agentic / the code-intel verbs.
func (n *nudger) onAudit(ev interp.AuditEvent) {
	if len(ev.Args) == 0 {
		return
	}
	name := ev.Args[0]
	// Rules live in coreutils/pkg/nudge — the single source of truth shared with
	// ycode and any other consumer of the in-process userland, plus declared
	// adoption rows generated from the vocabulary (failure/improvisation paths).
	// bashy keeps its own session-memory rate-limiting + emit below.
	suggest := nudge.Suggest(ev.Args, ev.IsBuiltin)
	if suggest == "" {
		suggest = SuggestDeclared(ev.Args, ev.IsBuiltin)
	}
	if suggest == "" {
		return
	}
	if n.mem != nil && !n.mem.firstHint("nudge:"+name) {
		return // already nudged for this tool this session
	}
	n.emit(name, suggest)
	n.live.hintShown(ev.Args, ev.IsBuiltin, name, suggest)
}

// nudgeLine is the agent-mode JSON shape (one line on stderr).
type nudgeLine struct {
	Schema  string `json:"schema_version"`
	Kind    string `json:"kind"` // "hint"
	Tool    string `json:"tool"`
	Suggest string `json:"suggest"`
	Off     string `json:"off"`
}

func (n *nudger) emit(tool, suggest string) {
	if n.w == nil {
		return
	}
	if n.agent {
		b, _ := json.Marshal(nudgeLine{
			Schema:  nudgeSchemaVersion,
			Kind:    "hint",
			Tool:    tool,
			Suggest: suggest,
			Off:     "BASHY_HINTS=off",
		})
		fmt.Fprintf(n.w, "%s\n", b)
		return
	}
	fmt.Fprintf(n.w, "─── bashy hint ─── %s (silence: BASHY_HINTS=off)\n", suggest)
}

// agenticDisabled reports the master off-switch: BASHY_AGENTIC set to an off-ish
// value turns off agentic defaults AND all nudges/advice.
func agenticDisabled() bool {
	switch strings.ToLower(os.Getenv("BASHY_AGENTIC")) {
	case "0", "false", "off", "no":
		return true
	}
	return false
}

// hintsEnabled reports whether proactive tool-hints should fire. BASHY_AGENTIC
// off is the master kill; otherwise BASHY_HINTS is the explicit control
// (off-ish silences, on-ish forces on); unset defaults to agent mode only.
func hintsEnabled() bool {
	if agenticDisabled() {
		return false
	}
	switch strings.ToLower(os.Getenv("BASHY_HINTS")) {
	case "0", "false", "off", "no":
		return false
	case "1", "true", "on", "yes":
		return true
	}
	return weavecli.IsAgentDriven()
}

// unread mail hints ("you have mail") live here, on the existing hint engine:
// the same stderr-only channel as tool nudges (agent mode: one JSON hint
// line; human mode: one prose line), so structured stdout/NDJSON stays clean.
// The unread view is the managed-turn-delivery snapshot (snapshotUnifiedInbox)
// read strictly read-only — its ack closures are never invoked — so a hint
// never consumes mail. Arrival scoping comes from the persisted fingerprint
// state (inboxHintArrivals): a hint fires once per store fingerprint, which
// suppresses duplicates within a turn and re-hints when new mail arrives.

// unreadHintSkipVerbs are front-door verbs that never trigger the ambient
// unread probe. Mail readers (inbox/mb/notify) are about to see the mail
// itself; serve/mcp own long-lived or protocol stdio where a hint is noise;
// inbox-hook is the hook entrypoint below — probing there would announce the
// arrival on stderr AND mark it hinted, silencing the hook's own stdout
// envelope for the very turn it was installed to serve.
var unreadHintSkipVerbs = map[string]bool{
	"inbox": true, "mb": true, "messages": true, "notify": true,
	"serve": true, "mcp": true, "inbox-hook": true,
}

// unreadSummary is the attributable shape behind one hint: how many, from
// which sources, from whom — never bodies.
type unreadSummary struct {
	count      int
	incomplete bool
	bySource   []string // "mb:2", "meet/room:1", ... in first-seen order
	senders    []string // distinct non-empty From, capped, in first-seen order
}

// summarizeUnreadHint reduces a read-only snapshot to its attributable shape.
// Empty batches (no unread) report ok=false: silence, not "no mail".
func summarizeUnreadHint(batch inboxBatch) (unreadSummary, bool) {
	s := unreadSummary{incomplete: batch.hintIncomplete}
	counts := map[string]int{}
	var order []string
	seenSender := map[string]bool{}
	for _, e := range batch.events {
		s.count++
		src := e.Source
		if e.Room != "" {
			src += "/" + e.Room
		}
		if counts[src] == 0 {
			order = append(order, src)
		}
		counts[src]++
		from := strings.TrimSpace(e.From)
		if from == "" || strings.EqualFold(from, "unknown") {
			continue
		}
		if !seenSender[from] {
			seenSender[from] = true
			if len(s.senders) < 3 {
				s.senders = append(s.senders, from)
			}
		}
	}
	if s.count == 0 && !s.incomplete {
		return unreadSummary{}, false
	}
	for _, src := range order {
		s.bySource = append(s.bySource, fmt.Sprintf("%s:%d", src, counts[src]))
	}
	return s, true
}

// formatUnreadHint renders the concise model-visible line: unread count,
// source attribution, sender attribution, and the one reader to run.
func formatUnreadHint(s unreadSummary) string {
	var b strings.Builder
	if s.incomplete && s.count == 0 {
		return "you may have unread mail — run `bashy inbox`"
	}
	if s.incomplete {
		fmt.Fprintf(&b, "you have at least %d unread (%s)", s.count, strings.Join(s.bySource, ", "))
	} else {
		fmt.Fprintf(&b, "you have %d unread (%s)", s.count, strings.Join(s.bySource, ", "))
	}
	if len(s.senders) > 0 {
		fmt.Fprintf(&b, " from %s", strings.Join(s.senders, ", "))
	}
	b.WriteString(" — run `bashy inbox`")
	return b.String()
}

// liveUnreadSnapshot is the read-only unread view, shared with managed turn
// delivery. includeBus=false matches the turn preamble: bus pending is drained
// by bus.TurnPreamble itself and must not be double-reported here.
func liveUnreadSnapshot(reader string) (inboxBatch, error) {
	return snapshotUnifiedInbox(reader, 0, false)
}

// localUnreadSnapshot is liveUnreadSnapshot without the relay delivery pass:
// the per-command hint runs on every verb and must never wait on the network.
func localUnreadSnapshot(reader string) (inboxBatch, error) {
	return snapshotInboxWithHint(reader, 0, false, false, true)
}

// checkUnreadArrivals is the arrival-scoped gate. fp is the store fingerprint
// for reader (fpOK=false when it could not be sampled); snapshot reads unread
// mail without consuming it; refingerprint re-samples the stores after a read
// (nil skips this). It returns the hint text ("" when silent) and the next
// persisted state, plus whether a snapshot ran (the caller saves state only
// then, so a failed snapshot retries next turn instead of suppressing).
//
// The re-sample matters because the first read lazily materializes cursor
// files, which moves the fingerprint without any mail arriving: recording the
// pre-read generation would re-hint on the very next turn. The recorded
// generation is therefore the post-read one, re-reading (bounded) while the
// store keeps moving under us so a racing arrival is included, not missed.
func checkUnreadArrivals(reader string, fp uint64, fpOK bool, st inboxHintArrivals, snapshot func(string) (inboxBatch, error), refingerprint func(string) (uint64, bool)) (string, inboxHintArrivals, bool) {
	if fpOK && fp != 0 {
		if st.Hinted[reader] == fp || st.Probed[reader] == fp {
			return "", st, false // announced, or probed quiet since the last change
		}
	}
	pre, preOK := fp, fpOK
	var batch inboxBatch
	var err error
	for tries := 0; tries < 3; tries++ {
		if batch, err = snapshot(reader); err != nil {
			return "", st, false
		}
		if refingerprint == nil {
			break
		}
		post, postOK := refingerprint(reader)
		if !postOK || post == 0 || (preOK && post == pre) {
			break
		}
		pre, preOK = post, postOK
	}
	next := inboxHintArrivals{
		Probed: maps.Clone(st.Probed),
		Hinted: maps.Clone(st.Hinted),
	}
	if next.Probed == nil {
		next.Probed = map[string]uint64{}
	}
	if next.Hinted == nil {
		next.Hinted = map[string]uint64{}
	}
	if preOK && pre != 0 {
		next.Probed[reader] = pre
	}
	sum, ok := summarizeUnreadHint(batch)
	if !ok {
		return "", next, true
	}
	if preOK && pre != 0 {
		next.Hinted[reader] = pre
	}
	return formatUnreadHint(sum), next, true
}

// resolveHintReader scopes a hint exactly like `bashy inbox` would: the same
// reader resolution, hence the same instance cursors and the same authorized
// role mail — never another instance's. retired reports a principal that names
// an agent with no live fleet definition: retired mail is archived and never
// inherited, so a stale session stays silent. The login-user legacy fallback
// (no agent principal) is unaffected: it reads its own mail as before.
func resolveHintReader(as string) (reader string, retired bool, err error) {
	// A native agent session with no declared identity reads its ad hoc
	// mailbox. The identity is borrowed for this lookup only: the command the
	// hint precedes may be one that grants authority, and it must not inherit
	// an identity it would not have been given.
	bus.WithAdHocIdentity(func() { reader, err = resolveInboxReader(as) })
	if err != nil {
		return "", false, err
	}
	principal := strings.TrimSpace(os.Getenv("BASHY_PRINCIPAL"))
	if !strings.Contains(principal, "agent/") {
		return reader, false, nil
	}
	if _, ok := fleet.New().Agent(reader); !ok {
		return "", true, nil
	}
	return reader, false, nil
}

// maybeHintUnreadMail is the narrow dispatch callback: every ordinary `bashy`
// command surfaces the same unread hint on stderr (stdout stays pure data).
// It runs before the command so one choke point covers all verbs; mail
// readers and protocol verbs are skipped above.
func maybeHintUnreadMail(argv []string) {
	if !hintsEnabled() {
		return
	}
	emitUnreadHint(argv, os.Stderr, weavecli.IsAgentDriven())
}

// emitUnreadHint is the testable body behind maybeHintUnreadMail: same gate,
// caller-chosen writer and mode.
func emitUnreadHint(argv []string, w io.Writer, agent bool) {
	if !hintsEnabled() || chatInboxOff() {
		return
	}
	if len(argv) == 0 {
		return
	}
	verb := argv[0]
	if verb == "" || verb[0] == '-' || verb[0] == '+' || strings.ContainsRune(verb, '/') {
		return
	}
	if unreadHintSkipVerbs[verb] {
		return
	}
	reader, retired, err := resolveHintReader("")
	if err != nil || retired || reader == "" {
		return
	}
	fp, fpOK := inboxSourcesFingerprint(reader)
	st := loadInboxHintArrivals()
	hint, next, ran := checkUnreadArrivals(reader, fp, fpOK, st, localUnreadSnapshot, inboxSourcesFingerprint)
	if ran {
		next.save()
	}
	if hint == "" {
		return
	}
	(&nudger{agent: agent, w: w}).emit("inbox", hint)
}

// chatInboxOff reports a session launched by `bashy chat` with
// BASHY_CHAT_INBOX=off (the agent bench's unattended PTY): the host's mail is
// kept out of that session, so the unread hint — counts and sender names —
// must stay out too. Every bashy the agent runs inherits the variable. Tool
// nudges are unaffected; BASHY_HINTS=off silences those.
func chatInboxOff() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("BASHY_CHAT_INBOX")), "off")
}

// hintsForceOff reports the explicit kill switches (BASHY_AGENTIC master off,
// or BASHY_HINTS off-ish). Unlike hintsEnabled it never defaults on: the
// hook entrypoint honors an operator's explicit off without requiring an
// agent-driven session to speak at all.
func hintsForceOff() bool {
	if agenticDisabled() {
		return true
	}
	switch strings.ToLower(os.Getenv("BASHY_HINTS")) {
	case "0", "false", "off", "no":
		return true
	}
	return false
}

// sniffHookEvent names the turn-boundary event a hook fired for, accepting
// both harnesses' stdin field casings (Claude Code and Codex both send the
// event name in the hook JSON object). "" means the input carried no name.
func sniffHookEvent(data []byte) string {
	var m map[string]any
	if json.Unmarshal(data, &m) != nil {
		return ""
	}
	for _, k := range []string{"hook_event_name", "hookEventName", "hook_event", "hookEvent"} {
		if v, _ := m[k].(string); strings.TrimSpace(v) != "" {
			name := strings.TrimSpace(v)
			switch strings.ToLower(name) {
			case "sessionstart":
				return "SessionStart"
			case "userpromptsubmit":
				return "UserPromptSubmit"
			case "preinvocation":
				return "PreInvocation"
			}
			return name
		}
	}
	return ""
}

const (
	inboxHookFormatAdditionalContext = "additional-context"
	inboxHookFormatInjectSteps       = "inject-steps"
)

// hookEnvelope renders the hookSpecificOutput.additionalContext JSON output
// honored by Claude Code, Codex and Muse. Empty hint never reaches here —
// callers on this format stay silent instead, so an empty turn costs zero tokens.
func hookEnvelope(event, hint string) string {
	b, _ := json.Marshal(map[string]any{
		"hookSpecificOutput": map[string]any{
			"hookEventName":     event,
			"additionalContext": hint,
		},
	})
	return string(b)
}

// injectStepsHookEnvelope renders Antigravity's protojson SessionStartHookResult /
// PreInvocationHookResult injectSteps output. That contract requires a JSON object
// on every invocation ({} when quiet, injectSteps systemMessage when hinting).
func injectStepsHookEnvelope(hint string) string {
	b, _ := json.Marshal(map[string]any{
		"injectSteps": []any{
			map[string]any{
				"systemMessage": map[string]any{
					"systemMessage": hint,
				},
			},
		},
	})
	return string(b)
}

// dispatchInboxHook runs `bashy inbox-hook [--as NAME] [--for EVENT] [--format FORMAT]`,
// the turn/invocation-boundary entrypoint installed by `bashy install-agent <agent> --hooks`.
// Under the default additional-context format it prints at most one JSON
// envelope on stdout when unread mail waits, else exits 0 silent; under
// inject-steps it prints {} when quiet so JSON-only hook runners always receive
// a valid JSON object. Stdin carries the harness hook JSON (used only to name
// the event); stdout is the model-visible channel here, so diagnostics stay on
// stderr and errors that would pollute context exit quietly.
func dispatchInboxHook(args []string) int {
	return dispatchInboxHookTo(args, os.Stdin, os.Stdout, os.Stderr)
}

func dispatchInboxHookTo(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("inbox-hook", flag.ContinueOnError)
	fs.SetOutput(stderr)
	as := fs.String("as", "", "read as this identity (same as `bashy inbox --as`)")
	forName := fs.String("for", "", "hook event name (default: sniffed from hook JSON on stdin, else SessionStart)")
	format := fs.String("format", "", "output envelope format: additional-context (default) or inject-steps")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	fmtName := strings.TrimSpace(*format)
	switch fmtName {
	case "", inboxHookFormatAdditionalContext, inboxHookFormatInjectSteps:
	default:
		fmt.Fprintf(stderr, "inbox-hook: unknown --format %q (cause: only %q and %q are supported; fix: pass --format %s or --format %s, or omit --format)\n",
			fmtName, inboxHookFormatAdditionalContext, inboxHookFormatInjectSteps, inboxHookFormatAdditionalContext, inboxHookFormatInjectSteps)
		return 2
	}
	quiet := func() int {
		if fmtName == inboxHookFormatInjectSteps {
			fmt.Fprintln(stdout, "{}")
		}
		return 0
	}
	if hintsForceOff() || chatInboxOff() {
		return quiet()
	}
	event := strings.TrimSpace(*forName)
	var payload []byte
	if event == "" && stdin != nil {
		payload, _ = io.ReadAll(stdin)
		event = sniffHookEvent(payload)
	}
	if event == "" {
		event = "SessionStart"
	}
	reader, retired, err := resolveHintReader(strings.TrimSpace(*as))
	if err != nil || retired || reader == "" {
		if err != nil {
			fmt.Fprintf(stderr, "inbox-hook: no attributable identity (%v)\n", err)
		} else if retired {
			fmt.Fprintf(stderr, "inbox-hook: identity is retired; staying silent\n")
		}
		return quiet()
	}
	fp, fpOK := inboxSourcesFingerprint(reader)
	st := loadInboxHintArrivals()
	// Local stores only, like the per-command hint: the hook must finish in
	// well under the harness timeout, so it never waits on the relay delivery
	// pass (up to 20 s on the network) and never files relay mail as a side
	// effect. Cross-host mail still surfaces via managed turn delivery and
	// `bashy inbox`, which keep the delivery pass.
	hint, next, ran := checkUnreadArrivals(reader, fp, fpOK, st, localUnreadSnapshot, inboxSourcesFingerprint)
	if ran {
		next.save()
	}
	if hint == "" {
		return quiet()
	}
	if fmtName == inboxHookFormatInjectSteps {
		fmt.Fprintln(stdout, injectStepsHookEnvelope(hint))
		return 0
	}
	fmt.Fprintln(stdout, hookEnvelope(event, hint))
	return 0
}
