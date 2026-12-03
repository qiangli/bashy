// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/steward"
	"github.com/spf13/cobra"
)

// The Steward window (sprint 780): the tray opens the owner's private steward
// chat, and a panel there shows the steward's state and drives it. meet owns
// the routes and the host-owner gate; these verbs own the steward. They are
// hidden: the window is their caller, and the public verbs stay
// status/start/stop/switch.

// stewardWindowStatus is the steward's state as the window shows it.
func stewardWindowStatus() meet.StewardStatus {
	out := meet.StewardStatus{Seat: "unknown", Agents: []meet.StewardAgentOption{}}
	if st, err := steward.Open(""); err == nil {
		if view, err := st.Status(time.Now()); err == nil {
			out.Seat = string(view.Liveness)
			if view.Authority.Vacant {
				out.Seat = "vacant"
			}
			out.Epoch = view.Authority.Epoch
			if !view.Heartbeat.IsZero() {
				out.Heartbeat = view.Heartbeat.UTC().Format(time.RFC3339)
			}
		} else {
			out.Detail = "seat: " + err.Error()
		}
	}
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
	if sel, err := selectStewardAgent("", "", 0); err == nil {
		// ONE ENTRY PER TOOL AND MODEL, the best-ranked agent for it. A host's
		// fleet carries per-sprint clones of the same binding (252 agents for
		// 20 bindings on the dev box), and the window is for choosing the
		// tool and model, not a clone. The running agent is always listed.
		seen := map[string]bool{}
		for _, c := range append([]stewardCandidate{sel.Chosen}, sel.Runners...) {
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

// openStewardTerminal opens a terminal window running exe with args, for the
// attended seat claim. A seam for tests.
var openStewardTerminal = openTerminalWindow

// openTerminalWindow opens a new terminal window on the person's desktop that
// runs exe with args. macOS opens a .command file in Terminal (no automation
// permission needed); Windows starts a new console; Linux tries the common
// terminal emulators.
func openTerminalWindow(exe string, args []string) error {
	quoted := shellQuote(exe)
	for _, a := range args {
		quoted += " " + shellQuote(a)
	}
	switch runtime.GOOS {
	case "darwin":
		dir, err := os.MkdirTemp("", "bashy-steward-")
		if err != nil {
			return err
		}
		script := filepath.Join(dir, "start-steward.command")
		if err := os.WriteFile(script, []byte("#!/bin/sh\nexec "+quoted+"\n"), 0o700); err != nil {
			return err
		}
		return exec.Command("open", "-a", "Terminal", script).Run()
	case "windows":
		return exec.Command("cmd", append([]string{"/c", "start", "Steward", exe}, args...)...).Start()
	default:
		for _, term := range [][]string{
			{"x-terminal-emulator", "-e"}, {"gnome-terminal", "--"}, {"konsole", "-e"}, {"xterm", "-e"},
		} {
			if _, err := exec.LookPath(term[0]); err == nil {
				return exec.Command(term[0], append(term[1:], "sh", "-c", quoted)...).Start()
			}
		}
		return fmt.Errorf("no terminal emulator found; run `bashy steward window attend` in a terminal")
	}
}

// stewardWindowStart starts the steward from the window. A running steward is
// left alone. Otherwise the seat must be taken at a terminal (the typed epoch
// is the only verifier), so this opens one running `steward window attend`.
func stewardWindowStart(exe, agent string) (string, error) {
	if sess, stale, err := liveStewardSession(); err == nil && sess != nil && !stale {
		return fmt.Sprintf("the steward is already running on %s; use switch to change the agent", sess.Agent), nil
	}
	sel, err := selectStewardAgent(strings.TrimSpace(agent), "", 0)
	if err != nil {
		return "", fmt.Errorf("%s", strings.TrimPrefix(err.Error(), "steward start: "))
	}
	name := sel.Chosen.Name
	if err := openStewardTerminal(exe, []string{"steward", "window", "attend", "--agent", name}); err != nil {
		return "", fmt.Errorf("could not open a terminal for the seat confirmation: %w", err)
	}
	return fmt.Sprintf("a terminal window opened: type the epoch number there to take the seat, and the steward starts on %s", name), nil
}

// runStewardAttend is the terminal half of Start: authorize, claim (the person
// types the epoch at each), then start the supervisor. Each step is a child
// bashy on this terminal, so the prompts reach the person directly.
func runStewardAttend(exe, agent string, in io.Reader, out io.Writer) error {
	fmt.Fprintf(out, "Starting the steward on %s.\nThe seat must be taken by a person: type the epoch number when asked (twice).\n\n", agent)
	action := string(steward.ActionClaim)
	if st, err := steward.Open(""); err == nil {
		if view, err := st.Status(time.Now()); err == nil && !view.Authority.Vacant && !view.Claimable {
			action = string(steward.ActionTakeover)
		}
	}
	actor := os.Getenv("USER")
	if actor == "" {
		actor = os.Getenv("USERNAME")
	}
	var grantOut bytes.Buffer
	auth := exec.Command(exe, "steward", "authorize", "--action", action, "--actor", actor,
		"--reason", "start from the Steward window", "--json")
	auth.Stdin, auth.Stdout, auth.Stderr = os.Stdin, &grantOut, os.Stderr
	if err := auth.Run(); err != nil {
		return fmt.Errorf("authorize: %w", err)
	}
	var grant struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(grantOut.Bytes(), &grant); err != nil || grant.ID == "" {
		return fmt.Errorf("authorize returned no grant id: %s", strings.TrimSpace(grantOut.String()))
	}
	var claimOut bytes.Buffer
	claim := exec.Command(exe, "steward", action, "--grant", grant.ID,
		"--intent", "background steward: "+agent, "--export")
	claim.Stdin, claim.Stdout, claim.Stderr = os.Stdin, &claimOut, os.Stderr
	if err := claim.Run(); err != nil {
		return fmt.Errorf("%s: %w", action, err)
	}
	env := os.Environ()
	sc := bufio.NewScanner(&claimOut)
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(sc.Text()), "export "))
		if k, v, ok := strings.Cut(line, "="); ok && k != "" {
			env = append(env, k+"="+strings.Trim(v, `'"`))
		}
	}
	start := exec.Command(exe, "steward", "start", "--agent", agent)
	start.Env = env
	start.Stdin, start.Stdout, start.Stderr = os.Stdin, out, os.Stderr
	return start.Run()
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

func tailLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " ")
}

func newStewardWindowCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:    "window",
		Short:  "the Steward window's verbs (status, start, stop, attend); used by meet",
		Hidden: true,
	}
	status := &cobra.Command{
		Use:   "status",
		Short: "the steward's state and selectable agents as JSON",
		RunE: func(c *cobra.Command, _ []string) error {
			enc := json.NewEncoder(c.OutOrStdout())
			return enc.Encode(stewardWindowStatus())
		},
	}
	start := &cobra.Command{
		Use:   "start [AGENT]",
		Short: "start the steward; opens a terminal for the seat confirmation when needed",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			agent := ""
			if len(args) == 1 {
				agent = args[0]
			}
			msg, err := stewardWindowStart(exe, agent)
			if err != nil {
				return err
			}
			fmt.Fprintln(c.OutOrStdout(), msg)
			return nil
		},
	}
	var replyRoom string
	stop := &cobra.Command{
		Use:   "stop",
		Short: "stop the steward and post the outcome to --reply-room",
		RunE: func(c *cobra.Command, _ []string) error {
			return runStewardWindowStop(replyRoom, c.ErrOrStderr())
		},
	}
	stop.Flags().StringVar(&replyRoom, "reply-room", "", "meet room to post the outcome to")
	var agent string
	attend := &cobra.Command{
		Use:   "attend",
		Short: "take the seat at this terminal, then start the steward (opened by the window)",
		RunE: func(c *cobra.Command, _ []string) error {
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			err = runStewardAttend(exe, agent, c.InOrStdin(), c.OutOrStdout())
			if err != nil {
				fmt.Fprintf(c.ErrOrStderr(), "\nsteward: %v\n", err)
			}
			fmt.Fprint(c.OutOrStdout(), "\nPress Enter to close this window.")
			_, _ = bufio.NewReader(c.InOrStdin()).ReadString('\n')
			return err
		},
	}
	attend.Flags().StringVar(&agent, "agent", "", "the agent to start")
	cmd.AddCommand(status, start, stop, attend)
	return cmd
}

// execStewardHost is meet.StewardHost: each call runs this bashy's hidden
// `steward window` verbs, so the in-process front door and the standalone
// meet adapter (yoke/meet) behave the same.
type execStewardHost struct{ exe string }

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

func (h execStewardHost) Start(ctx context.Context, agent, _ string) (string, error) {
	args := []string{"steward", "window", "start"}
	if strings.TrimSpace(agent) != "" {
		args = append(args, agent)
	}
	out, err := exec.CommandContext(ctx, h.exe, args...).CombinedOutput()
	msg := strings.TrimSpace(string(out))
	if err != nil {
		return "", fmt.Errorf("%s", tailLines(msg, 3))
	}
	return msg, nil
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
