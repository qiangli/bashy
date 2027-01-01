// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/qiangli/yoke/pkg/bus"
	"github.com/qiangli/yoke/pkg/chat"
	"github.com/qiangli/yoke/pkg/meet"
	"github.com/qiangli/yoke/pkg/steward"
)

// THE CONTROL CHANNEL: how `steward stop` and `steward switch` reach a running
// supervisor without a signal.
//
// A signal was the wrong tool for both. `stop` sent SIGTERM to the supervisor's
// process GROUP, and the agent is in that group, so the agent died at the same
// moment the wrap-up began asking it for a handoff note. Every stop fell back
// to the mechanical note (sprint 776 real-agent test). On Windows a stop was
// a hard kill. And `switch` was a stop followed by a start, and the stop gave
// up the seat. A start needs a fresh, attended claim, so a switch asked for
// from a chat could never finish.
//
// A request file works the same on every OS, and it lets the supervisor do
// the work while it still holds the seat and the agent is still alive. The
// supervisor polls for it, consumes it, and writes a result file with the
// same id.

const (
	stewardControlStop   = "stop"
	stewardControlSwitch = "switch"
)

// stewardControlPoll is how often the supervisor looks for a request.
var stewardControlPoll = time.Second

type stewardControlRequest struct {
	ID        string    `json:"id"`
	Action    string    `json:"action"`
	Agent     string    `json:"agent,omitempty"`
	ReplyRoom string    `json:"reply_room,omitempty"`
	Reason    string    `json:"reason,omitempty"`
	At        time.Time `json:"at"`
}

type stewardControlResult struct {
	ID          string    `json:"id"`
	Action      string    `json:"action"`
	OK          bool      `json:"ok"`
	Agent       string    `json:"agent,omitempty"`
	Previous    string    `json:"previous,omitempty"`
	NoteWritten bool      `json:"note_written,omitempty"`
	NoteID      string    `json:"note_id,omitempty"`
	NoteBy      string    `json:"note_by,omitempty"`
	NoteDetail  string    `json:"note_detail,omitempty"`
	RolledBack  bool      `json:"rolled_back,omitempty"`
	Error       string    `json:"error,omitempty"`
	At          time.Time `json:"at"`
}

func stewardControlPath() (string, error) {
	dir, err := stewardStateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "control.json"), nil
}

func stewardControlResultPath() (string, error) {
	dir, err := stewardStateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "control-result.json"), nil
}

func newStewardControlID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// writeStewardJSONAtomic writes v so a reader never sees a half-written file.
func writeStewardJSONAtomic(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// postStewardControl leaves a request for the running supervisor. It
// replaces any request still waiting: the newest instruction wins.
func postStewardControl(req *stewardControlRequest) error {
	if req.ID == "" {
		req.ID = newStewardControlID()
	}
	req.At = time.Now().UTC()
	p, err := stewardControlPath()
	if err != nil {
		return err
	}
	return writeStewardJSONAtomic(p, req)
}

// takeStewardControl consumes the waiting request, if any.
func takeStewardControl() (*stewardControlRequest, error) {
	p, err := stewardControlPath()
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	_ = os.Remove(p)
	var req stewardControlRequest
	if err := json.Unmarshal(b, &req); err != nil {
		return nil, fmt.Errorf("steward: unreadable control request (%w)", err)
	}
	return &req, nil
}

// pendingStewardControl reports whether a request is still waiting.
func pendingStewardControl(id string) bool {
	p, err := stewardControlPath()
	if err != nil {
		return false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return false
	}
	var req stewardControlRequest
	return json.Unmarshal(b, &req) == nil && req.ID == id
}

func saveStewardControlResult(res *stewardControlResult) error {
	res.At = time.Now().UTC()
	p, err := stewardControlResultPath()
	if err != nil {
		return err
	}
	return writeStewardJSONAtomic(p, res)
}

func loadStewardControlResult(id string) (*stewardControlResult, error) {
	p, err := stewardControlResultPath()
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var res stewardControlResult
	if err := json.Unmarshal(b, &res); err != nil {
		return nil, err
	}
	if res.ID != id {
		return nil, nil
	}
	return &res, nil
}

// errStewardControlIgnored means the supervisor did not pick the request up:
// it predates the control channel, or it is wedged. The caller falls back.
var errStewardControlIgnored = errors.New("the steward supervisor did not pick up the request")

// waitStewardControlResult waits for the result of request id. pickup bounds
// how long the request may sit unconsumed; timeout bounds the whole wait.
func waitStewardControlResult(id string, pid int, pickup, timeout time.Duration) (*stewardControlResult, error) {
	start := time.Now()
	for time.Since(start) < timeout {
		if res, err := loadStewardControlResult(id); err != nil || res != nil {
			return res, err
		}
		if pendingStewardControl(id) && time.Since(start) > pickup {
			return nil, errStewardControlIgnored
		}
		if pid > 0 && !stewardProcAlive(pid) {
			if res, err := loadStewardControlResult(id); err != nil || res != nil {
				return res, err
			}
			return nil, fmt.Errorf("the steward supervisor (pid %d) exited before reporting", pid)
		}
		time.Sleep(250 * time.Millisecond)
	}
	return nil, fmt.Errorf("no result within %s", timeout)
}

// stewardChatOptions is the ONE description of how the steward's agent is
// launched, shared by start, the in-place switch, and the preflight that
// guards both, so the preflight cannot approve a launch the real start would
// refuse.
func stewardChatOptions(sess *stewardSession, opt stewardStartOptions, brief string) chat.SessionOptions {
	return chat.SessionOptions{
		Prompt: brief,
		Cwd:    sess.Cwd,
		// Mode labels the host-room card, so `bashy chat sessions` shows WHAT
		// this agent is — the difference between "an agent is running" and "the
		// steward is running".
		Mode: "steward",
		// NOT Attended. No human is driving this turn by turn; the room, the
		// bus and `chat attach` are the supervision. Marking it attended would
		// claim an oversight that is not there.
		Attended:     false,
		ReadOnly:     false,
		AllowPremium: opt.AllowPremium,
		AllowUnsafe:  opt.Yolo,
	}
}

// preflightStewardAgent asks whether the steward's agent launch would be
// refused, without launching anything. The unsafe-launch guard is the usual
// refusal: muse and ycode need the operator's explicit risk acceptance to run
// unattended, and finding that out AFTER stopping a working steward left the
// host with none (sprint 776 real-agent test).
var preflightStewardAgent = func(agent string, sess *stewardSession, opt stewardStartOptions) error {
	return chat.PreflightStart(agent, stewardChatOptions(sess, opt, ""))
}

// stewardSwitchInPlace hands the seat's agent over INSIDE the supervisor. The
// seat, its epoch, and the supervisor process are kept. In order:
//
//  1. PREFLIGHT the successor. A launch that would be refused is refused here,
//     before the incumbent is disturbed.
//  2. ASK the incumbent for its handoff note while it is still alive, and
//     verify one landed (the same wrap-up stop uses, minus the seat release).
//  3. MOVE the room to the successor and START it with the role brief, which
//     carries that note and the private-chat history.
//  4. ROLL BACK if the successor will not start: relaunch the incumbent, so a
//     failed switch never leaves the host without a steward.
//
// It returns the session now running (the successor, or the relaunched
// incumbent) and the result to report. A nil session means neither could be
// started; the supervisor then stands down as if stopped.
func stewardSwitchInPlace(ctx context.Context, errW io.Writer, current stewardChatSession, sess *stewardSession, opt stewardStartOptions, req *stewardControlRequest) (stewardChatSession, *stewardControlResult) {
	res := &stewardControlResult{ID: req.ID, Action: stewardControlSwitch, Previous: sess.Agent}
	sel, err := selectHostStewardAgent(req.Agent, "", 0)
	if err != nil {
		res.Error = err.Error()
		return current, res
	}
	next := sel.Chosen
	res.Agent = next.Name
	if strings.EqualFold(next.Name, sess.Agent) {
		res.OK = true
		return current, res
	}
	if err := bus.CheckRoleSession(next.Name); err != nil {
		res.Error = err.Error()
		return current, res
	}
	if err := preflightStewardAgent(next.Name, sess, opt); err != nil {
		res.Error = fmt.Sprintf("%s cannot be launched, so %s stays on: %v", next.Name, sess.Agent, err)
		return current, res
	}

	fmt.Fprintf(errW, "steward: switching %s → %s — asking %s for a handoff note\n", sess.Agent, next.Name, sess.Agent)
	note := stewardCollectNote(errW, current, sess, opt, "switching to "+next.Name)
	res.NoteWritten, res.NoteID, res.NoteBy, res.NoteDetail = note.NoteWritten, note.NoteID, note.NoteBy, note.NoteDetail
	_ = current.Quit()
	current.Close()

	prev := *sess
	if line := steward.ReleaseRoom(prev.Agent); line != "" {
		fmt.Fprint(errW, line)
	}
	applyStewardCandidate(sess, next, sel.Why)
	if line := steward.EnsureRoom(sess.Agent); line != "" {
		fmt.Fprint(errW, line)
	}
	brief, state := stewardBootstrapBrief(sess, opt)
	sess.Handoff = state
	sess.AgentLiveAt = time.Time{}
	_ = saveStewardSession(sess)

	fmt.Fprintf(errW, "steward: launching %s (%s) as the host steward\n", sess.Agent, sess.Binding)
	started, err := startStewardChat(ctx, sess.Agent, stewardChatOptions(sess, opt, brief))
	if err == nil {
		sess.AgentLiveAt = time.Now().UTC()
		_ = saveStewardSession(sess)
		fmt.Fprintf(errW, "steward: %s is live; reachable on bus %s\n", sess.Agent, sess.Topic)
		res.OK = true
		return started, res
	}

	// ROLL BACK. The incumbent's note is already in the store, so its relaunch
	// resumes from it.
	res.Error = fmt.Sprintf("%s would not start: %v", next.Name, err)
	fmt.Fprintf(errW, "steward: %s — relaunching %s\n", res.Error, prev.Agent)
	if line := steward.ReleaseRoom(sess.Agent); line != "" {
		fmt.Fprint(errW, line)
	}
	restored := prev
	*sess = restored
	if line := steward.EnsureRoom(sess.Agent); line != "" {
		fmt.Fprint(errW, line)
	}
	brief, state = stewardBootstrapBrief(sess, opt)
	sess.Handoff = state
	again, rerr := startStewardChat(ctx, sess.Agent, stewardChatOptions(sess, opt, brief))
	if rerr != nil {
		res.Error += fmt.Sprintf("; relaunching %s also failed: %v", prev.Agent, rerr)
		_ = saveStewardSession(sess)
		return nil, res
	}
	sess.AgentLiveAt = time.Now().UTC()
	_ = saveStewardSession(sess)
	res.RolledBack = true
	res.Agent = prev.Agent
	return again, res
}

// applyStewardCandidate points the session record at a newly chosen agent.
func applyStewardCandidate(sess *stewardSession, c stewardCandidate, why string) {
	sess.Agent, sess.Nick, sess.Binding = c.Name, c.Nick, c.Binding
	sess.Tool, sess.Model = c.Tool, c.Model
	sess.Band, sess.BandSource = c.Band, c.BandSource
	sess.Billing, sess.WhyChosen = c.Billing, why
}

// stewardSwitchOutcomeText renders a switch result for people.
func stewardSwitchOutcomeText(res *stewardControlResult) string {
	if res == nil {
		return "steward switch: no outcome was reported"
	}
	if !res.OK {
		text := "steward switch failed: " + res.Error
		if res.RolledBack {
			text += fmt.Sprintf(" %s is still the steward.", res.Agent)
		}
		return text
	}
	if res.Previous == "" || strings.EqualFold(res.Previous, res.Agent) {
		return fmt.Sprintf("steward is already %s; nothing to switch.", res.Agent)
	}
	text := fmt.Sprintf("steward switched: %s → %s", res.Previous, res.Agent)
	switch {
	case res.NoteWritten && res.NoteBy == "agent":
		text += fmt.Sprintf(" — handoff note %s", res.NoteID)
		if d := strings.TrimSpace(res.NoteDetail); d != "" {
			text += ": " + d
		}
	case res.NoteWritten:
		text += fmt.Sprintf(" — %s left no note; bashy recorded a mechanical one (%s)", res.Previous, res.NoteID)
	}
	return text
}

// postStewardSwitchOutcome tells the steward room, and the room the request
// came from if that is a different one, how the switch went.
var postStewardSwitchOutcome = func(replyRoom, text string) {
	_, _ = meet.Post("steward", "steward", text)
	if r := strings.TrimSpace(replyRoom); r != "" {
		if st, _, err := meet.Room(r); err != nil || st == nil || !(st.Permanent && st.DMRole == "" && st.Name == "steward") {
			_, _ = meet.Post(r, "steward", text)
		}
	}
}
