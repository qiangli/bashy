// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/qiangli/coreutils/pkg/weavecli"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/steward"
	"github.com/spf13/cobra"
)

// The Steward app (sprint 780): the tray opens a dedicated page with the
// owner's private steward chat and controls that show the steward's state and
// drive it. meet owns the routes and the host-owner gate; these verbs own the
// steward. They are hidden: the app is their caller, and the public verbs stay
// status/start/stop/switch.

// stewardWindowStatus is the steward's state as the window shows it.
func stewardWindowStatus() meet.StewardStatus {
	out := meet.StewardStatus{Seat: "unknown", Agents: []meet.StewardAgentOption{}}
	if st, err := openHostStewardStore(); err == nil {
		if view, err := st.Status(time.Now()); err == nil {
			out.Seat = string(view.Liveness)
			if view.Authority.Vacant {
				out.Seat = "vacant"
			}
			out.Epoch = view.Authority.Epoch
			out.Authority = &view.Authority
			out.SeatKept = steward.SeatKept(st.Dir(), view) && keptStewardSeatAgent(st.Dir(), view.Authority.Holder.Name)
			if !view.Heartbeat.IsZero() {
				out.Heartbeat = view.Heartbeat.UTC().Format(time.RFC3339)
			}
		} else {
			out.Detail = "seat: " + err.Error()
		}
	}
	if dir, err := stewardStateDir(); err == nil {
		if b, err := os.ReadFile(filepath.Join(dir, "start-outcome.json")); err == nil {
			_ = json.Unmarshal(b, &out.StartOutcome)
		}
	}
	// Resolve each registered member independently of the window's deduplicated
	// and eligibility-filtered agent list.
	cat := fleet.New()
	if agents, err := cat.Agents(); err == nil {
		out.Bindings = map[string]string{}
		for _, agent := range agents {
			a, _, _, err := cat.Binding(agent.Name)
			if err == nil {
				out.Bindings[agent.Name] = a.MatrixKey()
			}
		}
	}
	out.StoppedByUser = stewardStoppedByUser()
	if sess, stale, err := liveStewardSession(); err == nil && sess != nil && !stale {
		out.Running = true
		out.Agent = sess.Agent
		if p, perr := stewardControlPath(); perr == nil {
			if b, rerr := os.ReadFile(p); rerr == nil {
				var req stewardControlRequest
				if json.Unmarshal(b, &req) == nil && req.Action != "" {
					out.Busy = req.Action
				}
			}
		}
	}
	sel, err := selectStewardAgent("", "", 0)
	if sel != nil {
		out.Members = map[string]string{}
		for _, s := range sel.Skipped {
			out.Members[s.Name] = meet.StewardMemberNotReady
			if s.NoQuota {
				out.Members[s.Name] = meet.StewardMemberNoQuota
			}
		}
	}
	if err == nil {
		// ONE ENTRY PER TOOL AND MODEL, the best-ranked agent for it. A host's
		// fleet carries per-sprint clones of the same binding (252 agents for
		// 20 bindings on the dev box), and the window is for choosing the
		// tool and model, not a clone. The running agent is always listed.
		seen := map[string]bool{}
		for _, c := range append([]stewardCandidate{sel.Chosen}, sel.Runners...) {
			out.Members[c.Name] = meet.StewardMemberOK
			key := c.Tool + ":" + c.Model
			if seen[key] && c.Name != out.Agent {
				continue
			}
			seen[key] = true
			out.Agents = append(out.Agents, meet.StewardAgentOption{
				Name: c.Name, Tool: c.Tool, Model: c.Model, Band: c.Band, Current: c.Name == out.Agent,
			})
		}
	} else if out.Detail == "" {
		out.Detail = strings.TrimPrefix(err.Error(), "steward start: ")
	}
	return out
}

// The "stopped by the person" marker. The steward is meant to be on: the
// Steward app starts a stopped steward by itself (auto-start), EXCEPT after the
// person stopped it on purpose (`steward stop`, or Stop in the app). Then it
// stays off until the person starts it again. A crash, a reboot or an agent
// that exited is not a deliberate stop, so it never sets this.
func stewardStoppedByUserPath() (string, error) {
	dir, err := stewardStateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "stopped-by-user"), nil
}

func markStewardStoppedByUser() {
	if p, err := stewardStoppedByUserPath(); err == nil {
		_ = os.MkdirAll(filepath.Dir(p), 0o700)
		_ = os.WriteFile(p, []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o600)
	}
}

func clearStewardStoppedByUser() {
	if p, err := stewardStoppedByUserPath(); err == nil {
		_ = os.Remove(p)
	}
}

func stewardStoppedByUser() bool {
	p, err := stewardStoppedByUserPath()
	if err != nil {
		return false
	}
	_, err = os.Stat(p)
	return err == nil
}

// stewardStoreOptions adds options to every host seat-store open; tests point
// it at a private registry.
var stewardStoreOptions = func() []steward.Option { return nil }

// openHostStewardStore opens this host's steward seat store.
func openHostStewardStore(extra ...steward.Option) (*steward.Store, error) {
	return steward.Open("", append(stewardStoreOptions(), extra...)...)
}

// stewardAppVerifier is the seat verifier for a Start from the Steward app.
//
// The person types the epoch shown in the app, and meet carries it here from a
// local request by this host's own user. Like the terminal's typed epoch it is
// AUDIT grade: it records a deliberate, attended act, and proves nothing about
// who typed it. It is recorded as channel "steward-app", so the journal says
// exactly how the seat was taken.
type stewardAppVerifier struct{ typed string }

func (stewardAppVerifier) Name() string { return "steward-app" }

func (v stewardAppVerifier) VerifyCapability(_ context.Context, c steward.Capability) (steward.Attestation, error) {
	if strings.TrimSpace(v.typed) != fmt.Sprint(c.FromEpoch) {
		return steward.Attestation{Approved: false, Grade: steward.GradeAudit, Channel: "steward-app",
			Why: fmt.Sprintf("the confirmation typed in the Steward app did not match the epoch: expected %d, received %q", c.FromEpoch, strings.TrimSpace(v.typed))}, nil
	}
	return steward.Attestation{Approved: true, Grade: steward.GradeAudit, Channel: "steward-app",
		Why: "the epoch typed in the local Steward app by this host's user — deliberate and attended, NOT proof a human was present"}, nil
}

// stewardAutoStartVerifier approves the seat for the Steward app's
// AUTO-START: the person opened the app and the steward was off without having
// been stopped on purpose. Nobody types anything, so it is recorded under its
// own channel, steward-app-autostart, and only ever reached through the
// host-owner-only, local-only meet route (never from an agent session).
type stewardAutoStartVerifier struct{}

func (stewardAutoStartVerifier) Name() string { return "steward-app-autostart" }

func (stewardAutoStartVerifier) VerifyCapability(_ context.Context, c steward.Capability) (steward.Attestation, error) {
	if stewardStoppedByUser() {
		return steward.Attestation{Approved: false, Grade: steward.GradeAudit, Channel: "steward-app-autostart",
			Why: "the person stopped the steward on purpose; only their own Start brings it back"}, nil
	}
	return steward.Attestation{Approved: true, Grade: steward.GradeAudit, Channel: "steward-app-autostart",
		Why: "auto-start: this host's user opened the Steward app and the steward was off without a deliberate stop"}, nil
}

// A kept seat saves confirmation only for the member who holds it.
// Check both before dispatch and again at the actual start.
func stewardWindowReuse(dir string, view steward.View, name string, auto bool) (bool, error) {
	if steward.SeatKept(dir, view) && strings.EqualFold(strings.TrimSpace(view.Authority.Holder.Name), strings.TrimSpace(name)) {
		return true, nil
	}
	if auto && !view.Authority.Vacant && !strings.EqualFold(strings.TrimSpace(view.Authority.Holder.Name), strings.TrimSpace(name)) {
		return false, fmt.Errorf("another holder has the steward seat; press Start and type the seat number to take it over")
	}
	return false, nil
}

// stewardAppStartCheck validates a Start from the app without changing
// anything: the agent resolves, and the typed epoch matches the seat. It is
// what lets the app report a mistake at once, before the slow start.
func stewardAppStartCheck(agent, confirm string, auto bool) (string, string, error) {
	if sess, stale, err := liveStewardSession(); err == nil && sess != nil && !stale {
		return "", fmt.Sprintf("the steward is already running on %s; use Switch to change the agent", sess.Agent), nil
	}
	if auto && stewardStoppedByUser() {
		return "", "", fmt.Errorf("the steward was stopped on purpose; press Start to bring it back")
	}
	if auto && strings.TrimSpace(agent) == "" {
		// The agent the person last chose (rooms.json steward.agent), else
		// the automatic pick.
		agent, _ = configuredStewardAgent()
	}
	sel, err := selectHostStewardAgent(strings.TrimSpace(agent), "", 0)
	if err != nil {
		return "", "", fmt.Errorf("%s", strings.TrimPrefix(err.Error(), "steward start: "))
	}
	st, err := openHostStewardStore()
	if err != nil {
		return "", "", err
	}
	view, err := st.Status(time.Now())
	if err != nil {
		return "", "", err
	}
	reuse, err := stewardWindowReuse(st.Dir(), view, sel.Chosen.Name, auto)
	if err != nil {
		return "", "", err
	}
	if !auto && !reuse && strings.TrimSpace(confirm) != fmt.Sprint(view.Authority.Epoch) {
		return "", "", fmt.Errorf("type the seat's epoch (%d) to confirm taking the seat", view.Authority.Epoch)
	}
	return sel.Chosen.Name, "", nil
}

// stewardAppStart takes the seat and starts the steward, all in this process:
// no terminal. The seat is taken with the epoch the person typed in the app.
func stewardAppStart(agent, confirm string, auto bool, out io.Writer) (string, error) {
	name, already, err := stewardAppStartCheck(agent, confirm, auto)
	if err != nil || already != "" {
		return already, err
	}
	cmd := stewardStartCommand(func(name string) error {
		var verifier steward.Verifier = stewardAppVerifier{typed: confirm}
		reason := "start from the Steward app"
		if auto {
			verifier, reason = stewardAutoStartVerifier{}, "auto-start from the Steward app"
		}
		st, err := openHostStewardStore(steward.WithVerifier(verifier))
		if err != nil {
			return err
		}
		view, err := st.Status(time.Now())
		if err != nil {
			return err
		}
		if reuse, err := stewardWindowReuse(st.Dir(), view, name, auto); err != nil || reuse {
			return err
		}
		action := steward.ActionClaim
		if !view.Authority.Vacant && (!view.Claimable || steward.SeatKept(st.Dir(), view)) {
			action = steward.ActionTakeover
		}
		actor := os.Getenv("USER")
		if actor == "" {
			actor = os.Getenv("USERNAME")
		}
		ctx := context.Background()
		now := time.Now()
		holder := steward.Self()
		holder.Name = name
		g, err := st.Authorize(ctx, steward.GrantRequest{Action: action, Grantee: holder, Actor: actor,
			Reason: reason, Attended: true}, now)
		if err != nil {
			return err
		}
		req := steward.SeatRequest{GrantID: g.ID, Attended: true, Intent: "background steward: " + name}
		if action == steward.ActionTakeover {
			view, err = st.Takeover(ctx, holder, req, time.Now())
		} else {
			view, err = st.Claim(ctx, holder, req, time.Now())
		}
		if err != nil {
			return err
		}
		if err := steward.ExportEpoch(view.Authority.Epoch); err != nil {
			return err
		}
		return nil
	})

	cmd.SetOut(out)
	cmd.SetErr(out)
	cmd.SetArgs([]string{"--agent", name})
	if err := cmd.Execute(); err != nil {
		return "", err
	}
	clearStewardStoppedByUser()
	return fmt.Sprintf("the steward is running on %s (seat epoch %d).", name, steward.EpochFromEnv()), nil
}

// runStewardWindowStop stops the steward and posts the outcome to replyRoom.
func runStewardWindowStop(replyRoom string, errW io.Writer) error {
	cmd := newStewardStopCmd()
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	cmd.SetArgs([]string{})
	err := cmd.Execute()
	text := "the steward stopped."
	if o, lerr := loadStewardOutcome(); lerr == nil && o != nil {
		switch {
		case o.NoteBy == "agent":
			text = fmt.Sprintf("the steward (%s) stopped and wrote its handoff note %s.", o.Agent, o.NoteID)
		case o.NoteWritten:
			text = fmt.Sprintf("the steward (%s) stopped; it left no note, so bashy wrote a placeholder (%s). The next steward should run `bashy steward reconcile`.", o.Agent, o.NoteID)
		}
		if o.SeatReleased {
			text += " The seat is released."
		}
	}
	if err != nil {
		text = fmt.Sprintf("steward stop failed: %v %s", err, tailLines(buf.String(), 4))
	}
	fmt.Fprintln(errW, text)
	if replyRoom != "" {
		_ = switchPostToStewardRoom(replyRoom, text)
	}
	return err
}

// stewardRefusalLine is the reason line from a failed verb's output: its last
// line, without cobra's "Error: " or the "bashy steward: " prefix.
func stewardRefusalLine(out string) string {
	line := tailLines(out, 1)
	for _, p := range []string{"Error: ", "bashy steward: ", "steward: "} {
		line = strings.TrimPrefix(line, p)
	}
	return line
}

func tailLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " ")
}

// ensureUserBinPath adds the person's own bin folders to PATH. The app's verbs
// run under the meet service, whose PATH is the service's, not the person's
// login shell's: on the dev box it lacked ~/.local/bin, so claude, muse and agy
// looked "not installed" to the agent picker, and a steward started from the
// app would inherit the same short PATH.
func ensureUserBinPath() {
	home, _ := os.UserHomeDir()
	var dirs []string
	if d := strings.TrimSpace(os.Getenv("DHNT_BIN_DIR")); d != "" {
		dirs = append(dirs, d)
	}
	if home != "" {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"), filepath.Join(home, "bin"), filepath.Join(home, "go", "bin"))
	}
	dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin")
	have := map[string]bool{}
	cur := filepath.SplitList(os.Getenv("PATH"))
	for _, d := range cur {
		have[d] = true
	}
	var add []string
	for _, d := range dirs {
		if have[d] {
			continue
		}
		if fi, err := os.Stat(d); err == nil && fi.IsDir() {
			add = append(add, d)
			have[d] = true
		}
	}
	if len(add) > 0 {
		_ = os.Setenv("PATH", strings.Join(append(cur, add...), string(os.PathListSeparator)))
	}
}

func newStewardWindowCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:    "window",
		Short:  "the Steward app's verbs (status, start, stop); used by meet",
		Hidden: true,
		PersistentPreRun: func(*cobra.Command, []string) {
			ensureUserBinPath()
		},
	}
	status := &cobra.Command{
		Use:   "status",
		Short: "the steward's state and selectable agents as JSON",
		RunE: func(c *cobra.Command, _ []string) error {
			return json.NewEncoder(c.OutOrStdout()).Encode(stewardWindowStatus())
		},
	}
	var confirm, startReply string
	var check, auto bool
	start := &cobra.Command{
		Use:   "start [AGENT]",
		Short: "take the seat with the epoch typed in the app (--confirm) and start the steward",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			// NOT FOR AGENTS. The app's typed epoch reaches this verb as an
			// argument, which an agent could pass itself. Only a person's app
			// (through meet, which runs outside any agent session) may use it.
			if weavecli.IsAgentDriven() {
				return fmt.Errorf("steward window start is for the Steward app; an agent session may not take the seat this way (use `bashy steward start` at a terminal)")
			}
			agent := ""
			if len(args) == 1 {
				agent = args[0]
			}
			if check {
				_, already, err := stewardAppStartCheck(agent, confirm, auto)
				if err == nil && already != "" {
					fmt.Fprintln(c.OutOrStdout(), already)
				}
				return err
			}
			var log bytes.Buffer
			msg, err := stewardAppStart(agent, confirm, auto, &log)
			if err != nil {
				msg = fmt.Sprintf("steward start failed: %v %s", err, tailLines(log.String(), 4))
			}
			fmt.Fprintln(c.OutOrStdout(), msg)
			if startReply != "" {
				_ = switchPostToStewardRoom(startReply, msg)
			}
			return err
		},
	}
	start.Flags().StringVar(&confirm, "confirm", "", "the seat's epoch, as typed by the person in the app")
	start.Flags().BoolVar(&check, "check", false, "validate the agent and the typed epoch, change nothing")
	start.Flags().BoolVar(&auto, "auto", false, "auto-start: no typed epoch; refused after a deliberate stop")
	start.Flags().StringVar(&startReply, "reply-room", "", "meet room to post the outcome to")
	var replyRoom string
	stop := &cobra.Command{
		Use:   "stop",
		Short: "stop the steward and post the outcome to --reply-room",
		RunE: func(c *cobra.Command, _ []string) error {
			return runStewardWindowStop(replyRoom, c.ErrOrStderr())
		},
	}
	stop.Flags().StringVar(&replyRoom, "reply-room", "", "meet room to post the outcome to")
	// The window is behind its server's door (Sprint 975): this verb is the
	// opener. It reads the server's secret file, presents the secret, and
	// prints one link that opens the window once.
	open := &cobra.Command{
		Use:   "open",
		Short: "print a one-time link that opens the Steward window",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			// As for start: the window is the person's, and an agent session is
			// never the person. An agent that needs the steward's state reads it
			// with `bashy steward status`.
			if weavecli.IsAgentDriven() {
				return fmt.Errorf("steward window open is for the person's tray or a plain terminal; an agent session may not open the owner's window (read `bashy steward status`)")
			}
			addr, err := meet.StewardServeAddr()
			if err != nil {
				return err
			}
			link, err := meet.OpenStewardWindow(c.Context(), addr)
			if err != nil {
				return err
			}
			fmt.Fprintln(c.OutOrStdout(), link)
			return nil
		},
	}
	cmd.AddCommand(status, start, stop, open)
	return cmd
}

// execStewardHost is meet.StewardHost: each call runs this bashy's hidden
// `steward window` verbs, so the in-process front door and the standalone
// meet adapter (yoke/meet) behave the same.
type execStewardHost struct{ exe string }

// ChangeConditional executes in the authenticated page's process. The final
// acquisition rechecks the exact seat, owner, expiry, member and binding.
func (h execStewardHost) ChangeConditional(ctx context.Context, change meet.StewardConditionalChange, _ string) (string, error) {
	if action, err := stewardStartAction(change.Authority); err != nil || change.Action != action {
		return "", fmt.Errorf("the question does not match the steward seat; ask again: bashy steward start --agent %s --ask", change.Agent)
	}
	var out, logs bytes.Buffer
	err := startStewardSession(ctx, &out, &logs, stewardStartOptions{
		AgentName: change.Agent, StaleAfter: stewardHandoffStale, StopTimeout: 5 * time.Minute, NudgeWait: 10 * time.Minute,
		conditionalAcquire: conditionalStewardAcquire(ctx, change, change.ExpiresAt, change.Owner),
	})
	if err != nil {
		return "", err
	}
	if _, err := saveStewardAgentToRoomsJSON(change.Agent); err != nil {
		return "", fmt.Errorf("steward started but service configuration could not be saved: %w", err)
	}
	clearStewardStoppedByUser()
	return strings.TrimSpace(out.String()), nil
}

func (h execStewardHost) Status(ctx context.Context) (meet.StewardStatus, error) {
	var st meet.StewardStatus
	out, err := exec.CommandContext(ctx, h.exe, "steward", "window", "status").Output()
	if err != nil {
		return st, fmt.Errorf("steward status: %w", err)
	}
	if err := json.Unmarshal(out, &st); err != nil {
		return st, fmt.Errorf("steward status: %w", err)
	}
	return st, nil
}

// Start validates at once (so a wrong epoch is reported in the app), then
// starts in the background; the outcome is posted to replyRoom.
func (h execStewardHost) Start(ctx context.Context, req meet.StewardStartRequest, replyRoom string) (string, error) {
	return stewardHostStart(ctx, h.exe, req, replyRoom)
}

func stewardHostStart(ctx context.Context, exe string, req meet.StewardStartRequest, replyRoom string) (string, error) {
	agent := req.Agent
	args := []string{"steward", "window", "start", "--confirm", req.Confirm}
	if req.Auto {
		args = append(args, "--auto")
	}
	if strings.TrimSpace(agent) != "" {
		args = append(args, agent)
	}
	out, err := exec.CommandContext(ctx, exe, append(args, "--check")...).CombinedOutput()
	msg := strings.TrimSpace(string(out))
	if err != nil {
		// The last line is the refusal; earlier lines are logs (budget
		// warnings) that buried it on the first live run.
		return "", fmt.Errorf("%s", stewardRefusalLine(msg))
	}
	if msg != "" {
		return msg, nil // already running
	}
	if replyRoom != "" {
		args = append(args, "--reply-room", replyRoom)
	}
	cmd := exec.Command(exe, args...)
	if err := cmd.Start(); err != nil {
		return "", err
	}
	go func() { _ = cmd.Wait() }()
	return "starting the steward: taking the seat and launching the agent; the outcome will be posted in this chat", nil
}

func (h execStewardHost) Stop(_ context.Context, replyRoom string) (string, error) {
	args := []string{"steward", "window", "stop"}
	if replyRoom != "" {
		args = append(args, "--reply-room", replyRoom)
	}
	// The stop waits minutes for the handoff note; it posts its own outcome.
	cmd := exec.Command(h.exe, args...)
	if err := cmd.Start(); err != nil {
		return "", err
	}
	go func() { _ = cmd.Wait() }()
	return "stopping: the steward is writing its handoff note; the outcome will be posted in this chat", nil
}

func newExecStewardHost() meet.StewardHostControl {
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	return execStewardHost{exe: exe}
}

type keptStewardSeat struct {
	Epoch uint64    `json:"epoch"`
	Agent string    `json:"agent"`
	At    time.Time `json:"at"`
}

func keepStewardSeat(sess *stewardSession) error {
	dir, err := stewardStateDir()
	if err != nil {
		return err
	}
	return writeStewardJSONAtomic(filepath.Join(dir, "kept-seat.json"), keptStewardSeat{sess.Epoch, sess.Agent, time.Now().UTC()})
}

func recordStewardStart(agent string, failure error, errW io.Writer) {
	result := meet.StewardStartOutcome{SchemaVersion: stewardSessionSchema, Agent: agent, StartedAt: time.Now().UTC(), OK: failure == nil}
	if failure != nil {
		result.Detail = failure.Error()
		result.Fix = "bashy steward start --agent-from-config"
	}
	dir, err := stewardStateDir()
	if err == nil {
		err = writeStewardJSONAtomic(filepath.Join(dir, "start-outcome.json"), result)
	}
	if err != nil {
		fmt.Fprintf(errW, "steward: cannot record start outcome (%v), check bashy steward status\n", err)
	}
}
