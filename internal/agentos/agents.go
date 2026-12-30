// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

// The `agents` view is a reconciled projection of the three local execution
// stores: weave queues (workers), the sprint board (conductor leases), and the
// host room (process liveness). None of those stores alone is enough to say
// that an agent is really working. In particular, a queue item can survive a
// killed wrapper and a sprint lease can outlive its conductor.

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/qiangli/yoke/pkg/agentcmd"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/role"
	"github.com/qiangli/yoke/pkg/room"
	"github.com/qiangli/yoke/pkg/team"
	"github.com/qiangli/yoke/pkg/weave"
	"github.com/spf13/cobra"
)

// The envelope name is kept stable; the reconciled fields are additive so an
// existing `agents --json` consumer can continue reading Assignments.
const agentsRosterSchema = "bashy-agents-v1"

type agentsQueue struct {
	Root    string             `json:"root"`
	Items   []agentsQueueItem  `json:"items"`
	Stories []agentsQueueStory `json:"stories"`
}

type agentsQueueItem struct {
	ID          int64             `json:"id"`
	Title       string            `json:"title"`
	State       string            `json:"state"`
	Tool        string            `json:"tool"`
	Owner       string            `json:"owner"`
	Points      int               `json:"points,omitempty"`
	Created     time.Time         `json:"created"`
	StartedAt   time.Time         `json:"started_at"`
	FinishedAt  time.Time         `json:"finished_at,omitempty"`
	WrapperPID  int               `json:"wrapper_pid,omitempty"`
	Stale       bool              `json:"stale,omitempty"`
	Blocked     bool              `json:"blocked,omitempty"`
	LaunchPhase string            `json:"launch_phase,omitempty"`
	LaunchSpec  *agentsLaunchSpec `json:"launch_spec,omitempty"`
	Comments    []agentsComment   `json:"comments,omitempty"`
	Workspace   string            `json:"workspace,omitempty"`
}

type agentsLaunchSpec struct {
	Agent      string        `json:"agent,omitempty"`
	Tool       string        `json:"tool,omitempty"`
	MaxRuntime time.Duration `json:"max_runtime,omitempty"`
}

type agentsComment struct {
	At   time.Time `json:"at"`
	Kind string    `json:"kind,omitempty"`
}

type agentsQueueStory struct {
	ID      int64             `json:"id"`
	Column  string            `json:"column"`
	Updated time.Time         `json:"updated_at,omitempty"`
	Runs    []agentsSprintRun `json:"runs"`
}

type agentsSprintBoard struct {
	Stories []agentsSprint `json:"stories"`
}

type agentsSprint struct {
	ID      int64              `json:"id"`
	Title   string             `json:"title"`
	Column  string             `json:"column"`
	Lease   *agentsSprintLease `json:"lease,omitempty"`
	Runs    []agentsSprintRun  `json:"runs,omitempty"`
	Boxes   []agentsSprintBox  `json:"boxes,omitempty"`
	Updated time.Time          `json:"updated_at,omitempty"`
	Thread  []agentsThreadNote `json:"thread,omitempty"`
}

type agentsThreadNote struct {
	At     time.Time `json:"at"`
	Author string    `json:"author,omitempty"`
	Kind   string    `json:"kind,omitempty"`
	Body   string    `json:"body"`
}

type agentsSprintLease struct {
	Holder string    `json:"holder"`
	At     time.Time `json:"at"`
	// AttachedPID mirrors weaveStoryLease.AttachedPID: the process holding the
	// seat open in the foreground, or zero when no process claims to be.
	AttachedPID int `json:"attached_pid,omitempty"`
}

type agentsSprintRun struct {
	Repo  string    `json:"repo"`
	ID    int64     `json:"id"`
	Queue string    `json:"queue,omitempty"`
	Born  time.Time `json:"born,omitempty"`
	Story string    `json:"story,omitempty"`
}

type agentsSprintBox struct {
	StartedAt time.Time  `json:"started_at"`
	Cutoff    time.Time  `json:"cutoff"`
	StoppedAt *time.Time `json:"stopped_at,omitempty"`
}

// agentAssignment is deliberately a union: conductors have a sprint but no
// run, workers have a run and may have a sprint. Zero-valued fields are omitted
// in JSON so old consumers can continue reading the assignment fields.
type assignmentActivity struct {
	Member     string    `json:"member,omitempty"`
	Activity   string    `json:"activity,omitempty"`
	Todo       string    `json:"todo,omitempty"`
	Task       string    `json:"task,omitempty"`
	Since      time.Time `json:"since,omitzero"`
	LastOutput time.Time `json:"last_output,omitzero"`
	ReportsTo  string    `json:"reports_to,omitempty"`
	Sessions   []string  `json:"sessions,omitempty"`
	Reach      string    `json:"reach,omitempty"`
}

type agentAssignment struct {
	session string
	assignmentActivity
	Agent          string `json:"agent"`
	Binding        string `json:"binding,omitempty"`
	Role           string `json:"role"`
	InvocationRole string `json:"invocation_role,omitempty"`
	Mode           string `json:"mode,omitempty"`
	Source         string `json:"source,omitempty"`
	Owner          string `json:"owner,omitempty"`
	PID            int    `json:"pid,omitempty"`
	Repo           string `json:"repo"`
	// Cwd is the room card's working directory: the concrete path this agent is
	// writing in, which the repo basename alone cannot say (two workspaces of
	// one repo share a basename). JSON only — the table stays as it was.
	Cwd          string    `json:"cwd,omitempty"`
	Run          int64     `json:"run"`
	Sprint       int64     `json:"sprint,omitempty"`
	Points       int       `json:"points,omitempty"`
	Deadline     time.Time `json:"deadline,omitempty"`
	LastProgress time.Time `json:"last_progress,omitempty"`
	// ProgressKind names the last output (file, commit, submission, note);
	// Output is "producing" or "alive, not producing".
	ProgressKind string `json:"progress_kind,omitempty"`
	Output       string `json:"output,omitempty"`
	State        string `json:"state"`
	Health       string `json:"health"`
	HealthReason string `json:"health_reason,omitempty"`
	Age          string `json:"age,omitempty"`
	Title        string `json:"title"`
}

type agentsRoster struct {
	SchemaVersion string             `json:"schema_version"`
	Summary       agentRosterSummary `json:"summary"`
	Assignments   []agentAssignment  `json:"assignments"`
}

type agentRosterSummary struct {
	Live         int `json:"live"`
	Blocked      int `json:"blocked"`
	Inconsistent int `json:"inconsistent"`
	// Overrun counts LIVE rows whose sprint cycle cutoff has passed. It joins
	// blocked/inconsistent as a flag ON a live row rather than a state instead
	// of one — the work may well still be going, and the operator needs to see
	// that it is going past the clock it set.
	Overrun int `json:"overrun"`
	// NotProducing counts LIVE rows with no output inside the stall window.
	NotProducing int `json:"not_producing"`
	Stale        int `json:"stale"`
	Orphaned     int `json:"orphaned"`
}

// encoding/json does not omit a zero time.Time with `omitempty` because it is
// a struct. Keep the internal projection convenient for comparisons while
// making the public envelope honest about absent evidence.
func (a agentAssignment) MarshalJSON() ([]byte, error) {
	type wire struct {
		assignmentActivity
		Agent          string     `json:"agent"`
		Binding        string     `json:"binding,omitempty"`
		Role           string     `json:"role"`
		InvocationRole string     `json:"invocation_role,omitempty"`
		Mode           string     `json:"mode,omitempty"`
		Source         string     `json:"source,omitempty"`
		Owner          string     `json:"owner,omitempty"`
		PID            int        `json:"pid,omitempty"`
		Repo           string     `json:"repo"`
		Cwd            string     `json:"cwd,omitempty"`
		Run            int64      `json:"run"`
		Sprint         int64      `json:"sprint,omitempty"`
		Points         int        `json:"points,omitempty"`
		Deadline       *time.Time `json:"deadline,omitempty"`
		LastProgress   *time.Time `json:"last_progress,omitempty"`
		ProgressKind   string     `json:"progress_kind,omitempty"`
		Output         string     `json:"output,omitempty"`
		State          string     `json:"state"`
		Health         string     `json:"health"`
		HealthReason   string     `json:"health_reason,omitempty"`
		Age            string     `json:"age,omitempty"`
		Title          string     `json:"title"`
	}
	var deadline, progress *time.Time
	if !a.Deadline.IsZero() {
		v := a.Deadline
		deadline = &v
	}
	if !a.LastProgress.IsZero() {
		v := a.LastProgress
		progress = &v
	}
	return json.Marshal(wire{assignmentActivity: a.assignmentActivity,
		Agent: a.Agent, Binding: a.Binding, Role: a.Role, InvocationRole: a.InvocationRole, Mode: a.Mode, Source: a.Source,
		Owner: a.Owner, PID: a.PID, Repo: a.Repo, Cwd: a.Cwd, Run: a.Run,
		Sprint: a.Sprint, Points: a.Points, Deadline: deadline, LastProgress: progress,
		ProgressKind: a.ProgressKind, Output: a.Output,
		State: a.State, Health: a.Health, HealthReason: a.HealthReason, Age: a.Age, Title: a.Title,
	})
}

var agentsHomeDir = os.UserHomeDir

func newAgentsRosterCmd(opts ...fleet.Option) *cobra.Command {
	cmd := fleet.NewAgentsCmd(opts...)
	if f := cmd.Flags().Lookup("all"); f != nil {
		f.Usage = "include stale, orphaned, and idle presence records"
	}
	cmd.Short = "Show every live agent assignment (use `agent list` for the catalog)"
	cmd.Long = "Show all live named and ad-hoc work reconciled from sprint leases, weave queues, and room membership, including one-shot invocations and interactive sessions.\n\n" +
		"Stale and orphaned records are counted but hidden by default; use --all to inspect them. " +
		"Use --json for the machine-readable workload view. Use `bashy agent list` to list all registered agent bindings, " +
		"`bashy agent whoami` for the identity this process acts as."
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		for _, name := range []string{"band", "min-band"} {
			if f := cmd.Flags().Lookup(name); f != nil && f.Changed {
				return fmt.Errorf("--%s applies to `bashy agent list`, not the active-assignment view", name)
			}
		}
		showAll, err := cmd.Flags().GetBool("all")
		if err != nil {
			return err
		}
		return renderAgentRosterView(cmd.OutOrStdout(), cmd.Flags().Lookup("json").Changed, showAll)
	}
	cmd.AddCommand(newAgentsTrackCmd())
	// `agent whoami` used to be a top-level `agent` verb one letter away from
	// `agents` — two unrelated commands an agent had to tell apart by number.
	// The identity helper lives under the noun it is about.
	whoami := agentcmd.NewWhoamiCmd()
	resolve := whoami.RunE
	whoami.RunE = func(cmd *cobra.Command, args []string) error {
		if err := resolve(cmd, args); err != nil {
			return fmt.Errorf("%w\nOpen an instance in this shell, using your tool:model binding in place of the example, then retry bashy agent whoami:\n  eval \"$(bashy instance open claude:opus5.5)\"", err)
		}
		return nil
	}
	cmd.AddCommand(whoami)
	return cmd
}

const externalAssignmentMode = "external"

func newAgentsTrackCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "track",
		Short: "Publish externally launched work into the live agent roster",
		Long: "Publish work launched by an external orchestrator into `bashy agent`.\n\n" +
			"Bashy-managed chat/weave launches publish automatically. Codex collaboration,\n" +
			"MCP, and other out-of-process launchers must start, heartbeat, and stop an\n" +
			"assignment explicitly so their work is visible and stale work expires.",
	}
	root.AddCommand(newAgentsTrackStartCmd(), newAgentsTrackHeartbeatCmd(), newAgentsTrackStopCmd())
	return root
}

func externalAssignmentID(id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", fmt.Errorf("agents track: assignment id is empty")
	}
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			continue
		}
		return "", fmt.Errorf("agents track: assignment id %q contains %q; use letters, digits, dot, underscore, or dash", id, r)
	}
	return "external-" + id, nil
}

func trackedOwnerPID(pid int) (int, error) {
	if pid == 0 {
		pid = os.Getppid()
	}
	if pid <= 1 || !room.PidAlive(pid) {
		return 0, fmt.Errorf("agents track: owner pid %d is not live", pid)
	}
	return pid, nil
}

func newAgentsTrackStartCmd() *cobra.Command {
	var agent, binding, role, task, cwd string
	var ownerPID int
	var ttl time.Duration
	c := &cobra.Command{
		Use:   "start <assignment-id>",
		Short: "Publish one externally managed assignment",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			id, err := externalAssignmentID(args[0])
			if err != nil {
				return err
			}
			agent = strings.TrimSpace(agent)
			if agent == "" {
				return fmt.Errorf("agents track: --agent is required")
			}
			if ttl <= 0 {
				return fmt.Errorf("agents track: --ttl must be positive")
			}
			pid, err := trackedOwnerPID(ownerPID)
			if err != nil {
				return err
			}
			binding = strings.TrimSpace(binding)
			if binding == "" {
				binding = agent
			}
			tool, model := binding, ""
			if before, after, ok := strings.Cut(binding, ":"); ok {
				tool, model = before, after
			}
			if cwd == "" {
				cwd, _ = os.Getwd()
			}
			card := room.Card{
				ID: id, Principal: fmt.Sprintf("pid:%d", pid), Tool: tool, Model: model,
				Binding: binding, Nick: agent, Mode: externalAssignmentMode, Role: strings.TrimSpace(role),
				Task: strings.TrimSpace(task), PID: pid, Cwd: cwd,
				LeaseUntil: time.Now().UTC().Add(ttl).Format(time.RFC3339),
			}
			if err := room.Join(card); err != nil {
				return fmt.Errorf("agents track: publish %s: %w", args[0], err)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "TRACKING %s agent=%s pid=%d ttl=%s\n", args[0], agent, pid, ttl)
			return err
		},
	}
	c.Flags().StringVar(&agent, "agent", "", "display name of the named or ad-hoc worker")
	c.Flags().StringVar(&binding, "binding", "", "resolved tool:model binding when known")
	c.Flags().StringVar(&role, "role", "worker", "assignment role, e.g. worker or reviewer")
	c.Flags().StringVar(&task, "task", "", "safe one-line work label")
	c.Flags().StringVar(&cwd, "cwd", "", "assignment workspace (defaults to current directory)")
	c.Flags().IntVar(&ownerPID, "owner-pid", 0, "long-lived managing process pid (defaults to this command's parent)")
	c.Flags().DurationVar(&ttl, "ttl", 30*time.Minute, "heartbeat lease duration")
	return c
}

func trackedCard(id string, ownerPID int) (room.Card, int, error) {
	cardID, err := externalAssignmentID(id)
	if err != nil {
		return room.Card{}, 0, err
	}
	pid, err := trackedOwnerPID(ownerPID)
	if err != nil {
		return room.Card{}, 0, err
	}
	card, ok, err := room.Find(cardID)
	if err != nil {
		return room.Card{}, 0, err
	}
	if !ok || card.ID != cardID || card.Mode != externalAssignmentMode {
		return room.Card{}, 0, fmt.Errorf("agents track: external assignment %q is not active", id)
	}
	if card.PID != pid {
		return room.Card{}, 0, fmt.Errorf("agents track: assignment %q is owned by pid %d, not %d", id, card.PID, pid)
	}
	return card, pid, nil
}

func newAgentsTrackHeartbeatCmd() *cobra.Command {
	var ownerPID int
	var ttl time.Duration
	c := &cobra.Command{
		Use:   "heartbeat <assignment-id>",
		Short: "Renew an externally managed assignment lease",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if ttl <= 0 {
				return fmt.Errorf("agents track: --ttl must be positive")
			}
			card, pid, err := trackedCard(args[0], ownerPID)
			if err != nil {
				return err
			}
			card.LeaseUntil = time.Now().UTC().Add(ttl).Format(time.RFC3339)
			if err := room.Join(card); err != nil {
				return fmt.Errorf("agents track: heartbeat %s: %w", args[0], err)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "HEARTBEAT %s pid=%d ttl=%s\n", args[0], pid, ttl)
			return err
		},
	}
	c.Flags().IntVar(&ownerPID, "owner-pid", 0, "long-lived managing process pid (defaults to this command's parent)")
	c.Flags().DurationVar(&ttl, "ttl", 30*time.Minute, "renewed lease duration")
	return c
}

func newAgentsTrackStopCmd() *cobra.Command {
	var ownerPID int
	c := &cobra.Command{
		Use:   "stop <assignment-id>",
		Short: "Retire an externally managed assignment",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			card, pid, err := trackedCard(args[0], ownerPID)
			if err != nil {
				return err
			}
			room.LeavePID(card.ID, pid)
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "STOPPED %s pid=%d\n", args[0], pid)
			return err
		},
	}
	c.Flags().IntVar(&ownerPID, "owner-pid", 0, "long-lived managing process pid (defaults to this command's parent)")
	return c
}

func renderAgentRoster(w io.Writer, asJSON bool) error {
	return renderAgentRosterView(w, asJSON, false)
}

func renderAgentRosterView(w io.Writer, asJSON, showAll bool) error {
	assignments, err := reconciledAgentRoster()
	if err != nil {
		return err
	}
	inventory, err := team.PeekMembers()
	if err != nil {
		return err
	}
	assignments = withMemberActivity(assignments, team.GroupWork(inventory))
	summary := summarizeAgentRoster(assignments)
	visible := assignments
	if !showAll {
		visible = visible[:0]
		for _, assignment := range assignments {
			if assignmentLive(assignment) || assignment.Activity == "free" {
				visible = append(visible, assignment)
			}
		}
	}
	if asJSON {
		return json.NewEncoder(w).Encode(agentsRoster{SchemaVersion: agentsRosterSchema, Summary: summary, Assignments: visible})
	}
	fmt.Fprintf(w, "LIVE %d (blocked %d, inconsistent %d, overrun %d, not producing %d) | STALE %d | ORPHANED %d\n",
		summary.Live, summary.Blocked, summary.Inconsistent, summary.Overrun, summary.NotProducing, summary.Stale, summary.Orphaned)
	if !showAll && len(visible) == 0 && (summary.Stale > 0 || summary.Orphaned > 0) {
		fmt.Fprintln(w, "No live assignments. Inspect stale records with: bashy agent --all")
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	// Keep the original columns first. Consumers commonly use the human view
	// in a terminal copy/paste workflow; reconciled fields follow additively.
	fmt.Fprintln(tw, "AGENT\tOWNER\tREPO\tRUN\tSPRINT\tSTATE\tAGE\tWORK\tROLE\tPOINTS\tDEADLINE\tHEALTH\tLAST PROGRESS\tMODE\tROUTED AS\tPID\tBINDING\tSOURCE\tACTIVITY\tTODO\tREPORTS TO\tSINCE\tLAST OUTPUT\tSESSIONS\tREACH")
	for _, a := range visible {
		run, sprint := "-", "-"
		if a.Run != 0 {
			run = fmt.Sprintf("#%d", a.Run)
		}
		if a.Sprint != 0 {
			sprint = fmt.Sprintf("#%d", a.Sprint)
		}
		owner := a.Owner
		if owner == "" {
			owner = "-"
		}
		points := "-"
		if a.Points != 0 {
			points = strconv.Itoa(a.Points)
		}
		deadline := "-"
		if !a.Deadline.IsZero() {
			deadline = a.Deadline.Local().Format("15:04:05")
		}
		last := "-"
		if !a.LastProgress.IsZero() {
			last = assignmentAgeAt(a.LastProgress, time.Now()) + " ago (" + dash(a.ProgressKind) + ")"
		}
		if a.Output == outputNotProducing || a.Output == outputUnattributed {
			last += ", " + a.Output
		}
		title := a.Title
		if title == "" {
			title = "-"
		}
		pid := "-"
		if a.PID > 0 {
			pid = strconv.Itoa(a.PID)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%d\t%s\n",
			a.Agent, owner, dash(a.Repo), run, sprint, dash(a.State), dash(a.Age), title,
			a.Role, points, deadline, healthLabel(a), last, dash(a.Mode), dash(a.InvocationRole), pid, dash(a.Binding), dash(a.Source), dash(a.Activity), dash(a.Todo), dash(a.ReportsTo), activityTime(a.Since), activityTime(a.LastOutput), len(a.Sessions), dash(a.Reach))
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, "Track: bashy watch -n 2 bashy agent | JSON: bashy agent --json | Catalog: bashy agent list")
	return err
}

func summarizeAgentRoster(assignments []agentAssignment) agentRosterSummary {
	var summary agentRosterSummary
	for _, assignment := range assignments {
		if assignmentLive(assignment) {
			summary.Live++
			if assignment.Output == outputNotProducing {
				summary.NotProducing++
			}
		}
		switch assignment.Health {
		case "blocked":
			summary.Blocked++
		case "inconsistent":
			summary.Inconsistent++
		case "overrun":
			summary.Overrun++
		case "stale":
			summary.Stale++
		case "orphaned", "unknown":
			summary.Orphaned++
		}
	}
	return summary
}

func assignmentLive(assignment agentAssignment) bool {
	switch assignment.Health {
	case "healthy", "blocked", "inconsistent", "overrun":
		return true
	default:
		return false
	}
}

func dash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

func healthLabel(a agentAssignment) string {
	if a.HealthReason == "" {
		return a.Health
	}
	return a.Health + " (" + a.HealthReason + ")"
}

// reconciledAgentRoster reads all stores before rendering either output mode.
// This is intentionally one function: JSON and human output cannot disagree
// about who is assigned when they share the same snapshot.
func reconciledAgentRoster() ([]agentAssignment, error) {
	home, err := agentsHomeDir()
	if err != nil {
		return nil, err
	}
	weaveRoots, sprintRoot := agentStoreRoots(home)
	roomMembers, err := room.Members()
	if err != nil {
		return nil, err
	}
	roomByRunPID := make(map[string][]room.Card)
	for _, card := range roomMembers {
		if id, pid, ok := roomRunIdentity(card.ID); ok {
			roomByRunPID[roomRunPIDKey(id, pid)] = append(roomByRunPID[roomRunPIDKey(id, pid)], card)
		}
	}
	consumedRoomCards := make(map[string]bool)

	sprints, err := loadAgentSprints(sprintRoot)
	if err != nil {
		return nil, err
	}
	bySprint := make(map[int64]agentsSprint)
	var links []weave.SprintRunLink
	var out []agentAssignment
	now := time.Now()
	window := producingWindow()
	workspaces := workspaceOutputs{}
	for _, sprint := range sprints {
		bySprint[sprint.ID] = sprint
		for _, run := range sprint.Runs {
			links = append(links, weave.SprintRunLink{Sprint: sprint.ID, Done: sprint.Column == "done", UpdatedAt: sprint.Updated, Repo: run.Repo, ID: run.ID, Queue: run.Queue, Born: run.Born})
		}
		if !activeSprintColumn(sprint.Column) || sprint.Lease == nil || strings.TrimSpace(sprint.Lease.Holder) == "" {
			continue
		}
		a := agentAssignment{
			Agent: sprint.Lease.Holder, Role: "conductor", Owner: sprint.Lease.Holder,
			Sprint: sprint.ID, State: sprint.Column, Title: sprint.Title,
			Source: "sprint",
		}
		if a.State == "" {
			a.State = "assigned"
		}
		if deadline := sprintDeadline(sprint, now); !deadline.IsZero() {
			a.Deadline = deadline
		}
		a.Health, a.HealthReason = sprintConductorHealth(*sprint.Lease, a.Deadline, now)
		applyOutput(&a, conductorOutput(sprint, sprint.Lease.Holder), time.Time{}, now, window)
		a.Age = assignmentAgeAt(sprint.Lease.At, now)
		out = append(out, a)
	}

	for _, base := range weaveRoots {
		entries, err := os.ReadDir(base)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			path := filepath.Join(base, entry.Name(), "queue.json")
			var q agentsQueue
			found, err := readAgentJSON(path, &q)
			if err != nil {
				return nil, fmt.Errorf("read weave queue %s: %w", path, err)
			}
			if !found {
				continue
			}
			repo := filepath.Base(q.Root)
			if repo == "." || repo == "" {
				repo = entry.Name()
			}
			// Older per-repo queues carried only the sprint/run link. Keep that
			// link visible when the global sprint board is absent; the board is
			// still preferred because it supplies the conductor/deadline facts.
			queueLinks := append([]weave.SprintRunLink(nil), links...)
			queueSprints := make(map[int64]agentsSprint, len(bySprint))
			for id, sprint := range bySprint {
				queueSprints[id] = sprint
			}
			for _, story := range q.Stories {
				if _, global := bySprint[story.ID]; global {
					continue
				}
				queueSprints[story.ID] = agentsSprint{ID: story.ID, Column: story.Column, Updated: story.Updated}
				for _, run := range story.Runs {
					queueLinks = append(queueLinks, weave.SprintRunLink{Sprint: story.ID, Done: story.Column == "done", UpdatedAt: story.Updated, Repo: run.Repo, ID: run.ID, Queue: run.Queue, Born: run.Born})
				}
			}
			for _, item := range q.Items {
				if !agentItemActive(item) {
					continue
				}
				sprintID := weave.SprintForRun(queueLinks, repo, item.ID, entry.Name(), item.Created)
				sprint, hasSprint := queueSprints[sprintID]
				a := agentAssignment{
					Agent: agentItemName(item), Role: "worker", Owner: item.Owner,
					Repo: repo, Run: item.ID, State: item.State, Title: item.Title,
					Points: item.Points, Source: "weave",
				}
				if hasSprint {
					a.Sprint = sprint.ID
				}
				// A worker's deadline is its own bounded launch runtime. The
				// sprint box is a conductor review cutoff, not a worker cap.
				if !item.StartedAt.IsZero() && item.LaunchSpec != nil && item.LaunchSpec.MaxRuntime > 0 {
					a.Deadline = item.StartedAt.Add(item.LaunchSpec.MaxRuntime)
				}
				a.Age = assignmentAgeAt(itemLastProgress(item), now)
				since := item.StartedAt
				if since.IsZero() {
					since = item.Created
				}
				{
					o := workerNoteOutput(item)
					ws := workspaces.of(item.Workspace)
					o = o.newer(ws.At, ws.Kind)
					applyOutput(&a, o, since, now, window)
				}
				cards := roomByRunPID[roomRunPIDKey(item.ID, item.WrapperPID)]
				a.Health, a.HealthReason = workerHealth(item, cards)
				// A wrapper joins the room a moment after it is allocated; inside
				// the start grace that gap is a start, not a fault.
				if a.Health == "inconsistent" && len(cards) == 0 && !since.IsZero() && now.Sub(since) < startGrace {
					a.Health, a.HealthReason = "healthy", "starting"
				}
				for _, card := range cards {
					consumedRoomCards[card.ID] = true
					if a.Binding == "" {
						a.Binding = card.Binding
						a.Mode = card.Mode
						a.session = card.ID
						a.InvocationRole = card.Role
						a.PID = card.PID
						a.Cwd = card.Cwd
					}
				}
				out = append(out, a)
			}
		}
	}

	// Room membership is the common denominator across launch paths. Project
	// every live card that was not already represented by a weave queue item so
	// short-lived invocations, interactive sessions, meet/foreman workers, and
	// ad-hoc tool:model launches are visible through the same `bashy agent`
	// surface. A live process with no durable sprint/run is still consuming an
	// agent identity and provider capacity; hiding it defeats workload routing.
	// One agent may publish several cards (a pool seat and its instance) and
	// also hold a sprint lease. It is one agent: one row. A checkout that
	// several agents sit in says nothing about which of them wrote to it, so
	// its files and commits are credited to nobody; each agent's own session
	// log is what it alone produced.
	leaseRow := make(map[string]int)
	for i := range out {
		if out[i].Source == "sprint" {
			if _, dup := leaseRow[out[i].Agent]; !dup {
				leaseRow[out[i].Agent] = i
			}
		}
	}
	cwdAgents := make(map[string]map[string]bool)
	bestCard := make(map[string]string)
	for _, card := range roomMembers {
		if consumedRoomCards[card.ID] || card.Mode == shellSessionMode {
			continue
		}
		key := roomAgentKey(card)
		if cwd := strings.TrimSpace(card.Cwd); cwd != "" {
			if cwdAgents[cwd] == nil {
				cwdAgents[cwd] = make(map[string]bool)
			}
			cwdAgents[cwd][key] = true
		}
		if _, ok := bestCard[key]; !ok || strings.TrimSpace(card.Task) != "" && !bestCardHasTask(roomMembers, bestCard[key]) {
			bestCard[key] = card.ID
		}
	}
	for _, card := range roomMembers {
		if consumedRoomCards[card.ID] {
			continue
		}
		if card.Mode != shellSessionMode && bestCard[roomAgentKey(card)] != card.ID {
			continue
		}
		joined := parseRoomJoined(card.Joined)
		own := authoredOutput(sprints, roomAgentName(card), card.ID)
		shared := len(cwdAgents[strings.TrimSpace(card.Cwd)]) > 1
		if !shared {
			ws := workspaces.of(card.Cwd)
			own = own.newer(ws.At, ws.Kind)
		}
		// Fold into the lease row only while that lease is live: a lapsed
		// lease is hidden, and a live agent must never be hidden with it.
		if i, held := leaseRow[roomAgentName(card)]; held && card.Mode != shellSessionMode && assignmentLive(out[i]) {
			row := &out[i]
			row.session = card.ID
			row.Binding, row.Mode, row.PID, row.Cwd = card.Binding, card.Mode, card.PID, card.Cwd
			if row.InvocationRole == "" {
				row.InvocationRole = card.Role
			}
			if !own.At.IsZero() && own.At.After(joined) && own.At.After(row.LastProgress) {
				applyOutput(row, own, joined, now, window)
			}
			continue
		}
		source := "room"
		if card.Mode == externalAssignmentMode {
			source = externalAssignmentMode
		}
		a := agentAssignment{
			session: card.ID, Agent: roomAgentName(card),
			assignmentActivity: assignmentActivity{Member: roomAgentName(card), Activity: "working", Sessions: []string{card.ID}, Task: card.Task, Since: joined, Todo: card.Todo, ReportsTo: card.LaunchedBy, Reach: card.ID},
			Sprint:             card.Sprint,
			Binding:            card.Binding,
			Role:               "worker",
			InvocationRole:     card.Role,
			Mode:               card.Mode,
			Source:             source,
			Owner:              card.Principal,
			PID:                card.PID,
			Repo:               roomRepo(card.Cwd),
			Cwd:                card.Cwd,
			State:              "working",
			Health:             "healthy",
			HealthReason:       "live room member",
			Age:                assignmentAgeAt(joined, now),
			Title:              strings.TrimSpace(card.Task),
		}
		if card.Mode == "oneshot" {
			a.Reach = card.LaunchedBy
			if a.Reach == "" {
				a.Reach = card.Principal
			}
		}
		if a.Sprint > 0 {
			a.ReportsTo = fmt.Sprintf("conductor:%d", a.Sprint)
		}
		if a.Title == "" {
			a.Title = "unlabeled live " + dash(card.Mode)
		}
		if strings.EqualFold(card.Mode, "steward") {
			a.Role = "steward"
		}
		// The card's update stamp is a heartbeat; only what this agent itself
		// wrote says whether it produced anything since it joined.
		applyOutput(&a, own, joined, now, window)
		// In a shared checkout with nothing of its own on record, silence is
		// not evidence: say the output cannot be attributed, never that the
		// agent is idle, so nothing acts on a guess.
		if shared && a.LastProgress.IsZero() {
			a.Output = outputUnattributed
		}
		// A raw tool process is presence/capacity, not evidence of assigned
		// work. Keep it inspectable with --all, but never count it as LIVE.
		if card.Mode == shellSessionMode {
			a.Health = "idle"
			a.HealthReason = "raw shell presence has no published assignment"
		}
		if card.Mode == externalAssignmentMode {
			until := parseRoomJoined(card.LeaseUntil)
			if until.IsZero() || !until.After(now) {
				a.Health = "stale"
				a.HealthReason = "external assignment heartbeat expired"
			} else {
				a.HealthReason = "external assignment heartbeat current"
			}
		}
		if strings.EqualFold(card.Mode, "weave") {
			a.Health = "inconsistent"
			a.HealthReason = "live weave room member has no active queue assignment"
		}
		// An inbox watcher's own process staying alive proves nothing: it is
		// the AGENT SESSION it reads for that makes the identity occupied.
		// Once that session is gone the card must stop counting as live
		// immediately — there is no lease to expire here, and a roster that
		// keeps showing it sends the next assignment to nobody.
		if strings.EqualFold(card.Mode, inboxWatcherMode) && inboxWatcherOrphaned(card) {
			a.Health = "orphaned"
			a.HealthReason = "inbox watcher outlived the agent session that owns its identity"
		}
		out = append(out, a)
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Role != out[j].Role {
			return out[i].Role == "conductor"
		}
		if out[i].Repo != out[j].Repo {
			return out[i].Repo < out[j].Repo
		}
		if out[i].Sprint != out[j].Sprint {
			return out[i].Sprint < out[j].Sprint
		}
		if out[i].Run != out[j].Run {
			return out[i].Run < out[j].Run
		}
		return out[i].Agent < out[j].Agent
	})
	return out, nil
}

// startGrace is how long a run may exist before its wrapper is expected in
// the room.
const startGrace = 2 * time.Minute

// roomAgentKey names one agent across the cards it publishes: the same name
// on the same process.
func roomAgentKey(card room.Card) string {
	return roomAgentName(card) + "|" + strconv.Itoa(card.PID)
}

func bestCardHasTask(cards []room.Card, id string) bool {
	for _, c := range cards {
		if c.ID == id {
			return strings.TrimSpace(c.Task) != ""
		}
	}
	return false
}

func parseRoomJoined(joined string) time.Time {
	when, _ := time.Parse(time.RFC3339, strings.TrimSpace(joined))
	return when
}

func roomAgentName(card room.Card) string {
	if name := strings.TrimSpace(card.Nick); name != "" {
		return name
	}
	if binding := strings.TrimSpace(card.Binding); binding != "" {
		return binding
	}
	if id := strings.TrimSpace(card.ID); id != "" {
		return id
	}
	return "?"
}

func roomRepo(cwd string) string {
	cwd = strings.TrimSpace(cwd)
	if cwd == "" {
		return ""
	}
	clean := filepath.Clean(cwd)
	for dir := clean; ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return filepath.Base(dir)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
	}
	return filepath.Base(clean)
}

func activeSprintColumn(column string) bool {
	switch strings.ToLower(strings.TrimSpace(column)) {
	case "doing", "review":
		return true
	default:
		return false
	}
}

func agentStoreRoots(home string) ([]string, string) {
	if configured := strings.TrimSpace(os.Getenv("BASHY_HOME")); configured != "" {
		return []string{filepath.Join(configured, "weave")}, agentSprintRoot(configured, home)
	}
	return defaultAgentWeaveRoots(home), agentSprintRoot("", home)
}

func defaultAgentWeaveRoots(home string) []string {
	return []string{
		filepath.Join(home, ".bashy", "weave"),
		filepath.Join(home, ".agents", "weave"),
		filepath.Join(home, ".agents", "ycode", "weave"),
	}
}

func agentSprintRoot(configuredHome, home string) string {
	if dir := strings.TrimSpace(os.Getenv("BASHY_SPRINT_DIR")); dir != "" {
		return dir
	}
	if configuredHome != "" {
		return filepath.Join(configuredHome, "sprint")
	}
	return filepath.Join(home, ".bashy", "sprint")
}

func loadAgentSprints(root string) ([]agentsSprint, error) {
	var board agentsSprintBoard
	found, err := readAgentJSON(filepath.Join(root, "queue.json"), &board)
	if err != nil {
		return nil, fmt.Errorf("read sprint board: %w", err)
	}
	if !found {
		return nil, nil
	}
	return board.Stories, nil
}

func readAgentJSON(path string, dst any) (bool, error) {
	for attempt := 0; attempt < 3; attempt++ {
		b, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			return false, nil
		}
		if err != nil {
			return true, err
		}
		if err := json.Unmarshal(b, dst); err == nil {
			return true, nil
		} else if attempt == 2 {
			return true, err
		}
		time.Sleep(time.Millisecond)
	}
	return false, nil
}

func runKey(repo string, id int64) string {
	return strings.ToLower(strings.TrimSpace(repo)) + "/" + strconv.FormatInt(id, 10)
}

func agentItemActive(item agentsQueueItem) bool {
	switch item.State {
	case "allocated", "working", "finalizing":
		return true
	case "todo":
		return item.Owner != "" || item.Tool != "" || item.LaunchSpec != nil
	default:
		return false
	}
}

func agentItemName(item agentsQueueItem) string {
	if item.Owner != "" {
		return item.Owner
	}
	if item.LaunchSpec != nil && item.LaunchSpec.Agent != "" {
		return item.LaunchSpec.Agent
	}
	if item.Tool != "" {
		return item.Tool
	}
	return "?"
}

func itemLastProgress(item agentsQueueItem) time.Time {
	for i := len(item.Comments) - 1; i >= 0; i-- {
		if relevantWorkerComment(item.Comments[i].Kind) && !item.Comments[i].At.IsZero() {
			return item.Comments[i].At
		}
	}
	if !item.StartedAt.IsZero() {
		return item.StartedAt
	}
	return item.Created
}

func sprintDeadline(s agentsSprint, now time.Time) time.Time {
	for i := len(s.Boxes) - 1; i >= 0; i-- {
		box := s.Boxes[i]
		if !box.StartedAt.IsZero() && box.StoppedAt == nil {
			return box.Cutoff
		}
	}
	return time.Time{}
}

func roomRunID(id string) (int64, bool) {
	run, _, ok := roomRunIdentity(id)
	return run, ok
}

func roomRunIdentity(id string) (int64, int, bool) {
	parts := strings.Split(id, "-")
	if len(parts) < 3 || parts[0] != "weave" {
		return 0, 0, false
	}
	run, runErr := strconv.ParseInt(parts[1], 10, 64)
	pid, pidErr := strconv.Atoi(parts[2])
	return run, pid, runErr == nil && pidErr == nil && pid > 0
}

func roomRunPIDKey(run int64, pid int) string {
	return strconv.FormatInt(run, 10) + "/" + strconv.Itoa(pid)
}

func relevantWorkerComment(kind string) bool {
	switch kind {
	case "blocker", "progress", "decision", "review":
		return true
	default:
		return false
	}
}

func workerBlocked(item agentsQueueItem) bool {
	for i := len(item.Comments) - 1; i >= 0; i-- {
		if !relevantWorkerComment(item.Comments[i].Kind) {
			continue
		}
		return item.Comments[i].Kind == "blocker"
	}
	return false
}

func workerHealth(item agentsQueueItem, cards []room.Card) (string, string) {
	if item.WrapperPID > 0 && !room.PidAlive(item.WrapperPID) {
		return "stale", fmt.Sprintf("worker wrapper pid %d is not alive", item.WrapperPID)
	}
	if item.WrapperPID <= 0 {
		return "orphaned", "active queue item has no worker wrapper heartbeat"
	}
	if workerBlocked(item) {
		return "blocked", "latest worker note is a blocker"
	}
	if len(cards) > 0 {
		if item.WrapperPID > 0 {
			for _, card := range cards {
				if card.PID == item.WrapperPID {
					return "healthy", "room member and wrapper are live"
				}
			}
			return "inconsistent", "room member pid differs from queue wrapper"
		}
		return "healthy", "room member is live"
	}
	if item.WrapperPID > 0 {
		return "inconsistent", "live wrapper has no room member"
	}
	return "unknown", "no worker heartbeat recorded"
}

// sprintConductorHealth grades a sprint's conductor lease.
//
// A conductor is NOT a process. An LLM conductor invokes commands ephemerally,
// so between turns there is nothing to look up: the lease heartbeat is the only
// evidence the roster has, and this arithmetic is the whole of the liveness
// judgment. That is why the rule is delegated to role.Seat rather than
// rewritten here — the canonical model answers with THREE states, and the one
// a bare subtraction cannot express is the one that strands a row. The TTL
// comes from weave for the same reason: a roster ageing leases on a different
// clock than the board reports a conductor the board has already released.
//
// UNKNOWN maps to "orphaned" and not to "stale" on purpose. Both hide the row
// from the default view, but the words are a claim about evidence: "stale" says
// the conductor stopped heartbeating, which is a fact about them; "orphaned"
// says the record cannot support any statement at all. Reporting an unproved
// lease as stale would assert the holder is gone on no evidence, and a
// successor reads that as an invitation to seize the seat.
func sprintConductorHealth(lease agentsSprintLease, deadline, now time.Time) (health, reason string) {
	// A NAMED PROCESS THAT IS GONE OUTRANKS THE ARITHMETIC ABOVE IT.
	//
	// The heartbeat says somebody was alive when it was written, and nothing
	// more. An attached watch beats every TTL/3, so at the moment it dies its
	// last beat is up to a third of the TTL old and STILL INSIDE the window —
	// the seat then reads healthy for the remaining two thirds with no process
	// anywhere, which is the ghost row this check exists to kill. When the
	// lease names the process that wrote the beat, its absence is evidence,
	// and evidence beats an inference drawn from a clock.
	//
	// "stale" rather than "orphaned" on purpose: the record supports a
	// statement here, and the statement is that the holder stopped — the exact
	// claim "stale" is reserved for. A successor may take the seat.
	if lease.AttachedPID > 0 && !room.PidAlive(lease.AttachedPID) {
		return "stale", fmt.Sprintf("attached sprint watch pid %d is not alive", lease.AttachedPID)
	}
	seat := role.Seat{
		Holder:      strings.TrimSpace(lease.Holder),
		HeartbeatAt: lease.At,
		TTL:         weave.SprintLeaseTTL,
	}
	switch seat.Live(now) {
	case role.LivenessLive:
		// A CURRENT HEARTBEAT IS NOT A CLAIM THAT THE WORK IS ON SCHEDULE.
		//
		// The lease is refreshed by ATTENTION — the holder reading its mail —
		// and attention is cheap. Anything that reads that mailbox on a timer
		// renews a full TTL, so a lease alone can keep a seat "healthy"
		// indefinitely with no work behind it. Measured on this host: a sprint
		// whose two-hour cycle had ended FOURTEEN HOURS earlier and whose
		// conductor had not checkpointed in eleven, held open by a short-lived
		// process that read the mailbox every half hour.
		//
		// The sprint already states the bound its own conductor agreed to, and
		// the roster was already PRINTING it in the DEADLINE column while
		// grading the row without it. So consult it. Overrun is reported, not
		// hidden: a conductor legitimately running long must stay on the board,
		// and the operator needs the row precisely BECAUSE the clock says
		// something is wrong with it. What changes is the word — "healthy" is
		// the one claim the evidence does not support.
		if !deadline.IsZero() && now.After(deadline) {
			return "overrun", fmt.Sprintf("heartbeat current but the sprint cycle cutoff passed %s ago",
				now.Sub(deadline).Round(time.Minute))
		}
		return "healthy", "conductor lease heartbeat is current"
	case role.LivenessLapsed:
		return "stale", "conductor lease heartbeat expired"
	case role.LivenessVacant:
		// Unreachable: the caller skips a lease with no holder. Graded rather
		// than assumed, so a future caller cannot inherit a silent "healthy".
		return "orphaned", "conductor lease records no holder"
	default:
		if lease.At.IsZero() {
			return "orphaned", "missing conductor heartbeat"
		}
		// Beyond clock skew, and therefore never able to lapse: left as
		// "healthy" this row would hold a conductor seat on the board forever.
		return "orphaned", "conductor lease heartbeat is dated in the future and cannot be aged"
	}
}

func assignmentAgeAt(then, now time.Time) string {
	if then.IsZero() || then.After(now) {
		return ""
	}
	d := now.Sub(then).Round(time.Second)
	if d >= time.Hour {
		return fmt.Sprintf("%dh%02dm", int(d.Hours()), int(d.Minutes())%60)
	}
	if d >= time.Minute {
		return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%ds", int(d.Seconds()))
}

// Kept for callers/tests that used the old helper directly.
func activeAgentAssignments() ([]agentAssignment, error) { return reconciledAgentRoster() }

func assignmentAge(item agentsQueueItem, now time.Time) string {
	return assignmentAgeAt(itemLastProgress(item), now)
}

func activityTime(t time.Time) string {
	if t.IsZero() {
		return "unknown"
	}
	return t.Format(time.RFC3339)
}

// Preserve queue, lease and diagnostic records. Collapse only live room
// windows proven to belong to the same team member.
func withMemberActivity(rows []agentAssignment, work []team.Work) []agentAssignment {
	bySession := map[string]team.Work{}
	for _, w := range work {
		for _, id := range w.Sessions {
			bySession[id] = w
		}
	}
	seen := map[string]bool{}
	out := rows[:0]
	add := func(a agentAssignment, w team.Work) {
		reach := w.Newest.Session
		if w.Newest.OneShot {
			reach = w.Newest.Starter
		}
		a.assignmentActivity = assignmentActivity{Member: w.Name, Activity: w.Activity, Todo: w.Todo, Task: w.Task, Since: w.Since, LastOutput: w.LastOutput, ReportsTo: w.ReportsTo, Sessions: w.Sessions, Reach: reach}
		if w.Sprint > 0 {
			a.Sprint = w.Sprint
		}
		if w.Task != "" {
			a.Title = w.Task
		}
		seen[w.Name] = true
		out = append(out, a)
	}
	for _, a := range rows {
		if w, ok := bySession[a.session]; ok && assignmentLive(a) {
			if !seen[w.Name] || a.Source != "room" {
				add(a, w)
			}
		} else {
			out = append(out, a)
		}
	}
	for _, w := range work {
		if !seen[w.Name] && (w.Leased || w.Bench && len(w.Sessions) == 0) {
			a := agentAssignment{Agent: w.Name, Role: "member", State: w.Activity, Health: "idle", Source: "pool"}
			if w.Leased {
				a.Health = "healthy"
			}
			add(a, w)
		}
	}
	return out
}
