// Copyright (c) 2025 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/qiangli/yoke/pkg/meet"
)

// `bashy steward switch <agent>` — change the agent holding the steward seat
// without losing context. With a steward running, the switch is handed to its
// supervisor (steward_control.go), which keeps the seat: it asks the incumbent
// for a handoff note, starts the successor on a brief that resumes from it,
// rolls back if the successor will not start, and posts the outcome. With
// none running, it is an ordinary start. The choice is saved in rooms.json
// (steward.agent) once the switch has happened.

const stewardRoomsSchema = "bashy-meet-permanent-rooms-v1"

// stewardSwitchPostedMarker is printed (stderr) once the outcome of a switch
// has been posted to the rooms. The meet hooks run `steward switch` in the
// background and report a failure themselves only when this line is absent:
// a command that died before posting (an unknown flag on an older bashy, say)
// used to fail silently.
const stewardSwitchPostedMarker = "steward switch: outcome posted"

type stewardSwitchOptions struct {
	Timeout time.Duration
	AsJSON  bool
	// ReplyRoom is the meet room the request came from (the owner's private
	// chat, say); the outcome is posted there as well as to the steward room.
	ReplyRoom string
}

type stewardSwitchResult struct {
	SchemaVersion string `json:"schema_version"`
	Previous      string `json:"previous,omitempty"`
	Agent         string `json:"agent"`
	Already       bool   `json:"already,omitempty"`
	NoteWritten   bool   `json:"note_written"`
	NoteID        string `json:"note_id,omitempty"`
	NoteBy        string `json:"note_by,omitempty"`
	PersistedPath string `json:"persisted_path,omitempty"`
	RoomPosted    bool   `json:"room_posted"`
}

var (
	validateStewardSwitchAgent = validateStewardAgentViaCatalog
	saveStewardSwitchAgent     = saveStewardAgentToRoomsJSON
	switchLiveStewardSession   = liveStewardSession
	switchStopStewardSession   = stopStewardSession
	switchStartStewardSession  = startStewardSession
	switchPostToStewardRoom    = postStewardSwitchToRoom
	switchPostControl          = postStewardControl
	switchWaitControl          = waitStewardControlResult
)

// validateStewardAgentViaCatalog resolves AGENT via Catalog.Binding. An
// unknown or dangling agent is refused before any side effect.
func validateStewardAgentViaCatalog(name string) (string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "", fmt.Errorf("steward switch: an agent name is required")
	}
	// The same resolution as `steward start --agent`: a full agent name, or a
	// bare tool name ("codex") meaning that tool's best operable agent.
	sel, err := selectStewardAgent(trimmed, "", 0)
	if err != nil {
		return "", fmt.Errorf("steward switch: %s", strings.TrimPrefix(err.Error(), "steward start: "))
	}
	if canonical := strings.TrimSpace(sel.Chosen.Name); canonical != "" {
		return canonical, nil
	}
	return trimmed, nil
}

func stewardRoomsFilePath() (string, error) {
	if p := strings.TrimSpace(os.Getenv("BASHY_MEET_ROOMS_FILE")); p != "" {
		return p, nil
	}
	if d := strings.TrimSpace(os.Getenv("BASHY_MEET_DIR")); d != "" {
		return filepath.Join(d, "rooms.json"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".bashy", "meet", "rooms.json"), nil
}

type stewardRoomsFile struct {
	Schema string                     `json:"schema"`
	Rooms  []meet.PermanentRoomConfig `json:"rooms"`
}

// saveStewardAgentToRoomsJSON writes the rooms.json override for the steward
// entry's Agent field, preserving every other room and field. The file is
// decoded with DisallowUnknownFields (mirroring meet's reader) so the writer
// stays compatible with it and fails closed on a malformed file.
func saveStewardAgentToRoomsJSON(agent string) (string, error) {
	path, err := stewardRoomsFilePath()
	if err != nil {
		return "", err
	}
	f := stewardRoomsFile{Schema: stewardRoomsSchema, Rooms: []meet.PermanentRoomConfig{}}
	b, err := os.ReadFile(path)
	switch {
	case err == nil:
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&f); err != nil {
			return "", fmt.Errorf("steward switch: parse %s: %w", path, err)
		}
		if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
			return "", fmt.Errorf("steward switch: parse %s: trailing JSON", path)
		}
		if f.Schema != stewardRoomsSchema {
			return "", fmt.Errorf("steward switch: %s has schema %q, want %q", path, f.Schema, stewardRoomsSchema)
		}
	case errors.Is(err, os.ErrNotExist):
	default:
		return "", fmt.Errorf("steward switch: read %s: %w", path, err)
	}
	found := false
	for i := range f.Rooms {
		if strings.EqualFold(strings.TrimSpace(f.Rooms[i].Name), "steward") {
			f.Rooms[i].Name = "steward"
			f.Rooms[i].Agent = agent
			found = true
			break
		}
	}
	if !found {
		// A file entry replaces the built-in by name and meet keeps only its
		// start policy and bands, so seed topic and agenda from the configured
		// steward room; otherwise the first switch drops the default agenda.
		entry := meet.PermanentRoomConfig{Name: "steward", Topic: "Steward", Agent: agent}
		if rooms, err := meet.ConfiguredPermanentRooms(); err == nil {
			for _, r := range rooms {
				if r.Name == "steward" {
					entry.Topic, entry.Agenda = r.Topic, append([]string(nil), r.Agenda...)
				}
			}
		}
		f.Rooms = append(f.Rooms, entry)
	}
	out, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".rooms-*.tmp")
	if err != nil {
		return "", err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(append(out, '\n')); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return "", err
	}
	return path, nil
}

// postStewardSwitchToRoom posts the switch event to the steward room so the
// handoff note shows in the room timeline.
func postStewardSwitchToRoom(replyRoom, text string) error {
	postStewardSwitchOutcome(replyRoom, text)
	return nil
}

func switchStewardAgent(ctx context.Context, out, errW io.Writer, agent string, opt stewardSwitchOptions) (*stewardSwitchResult, error) {
	res, posted, err := switchStewardAgentOnce(ctx, out, errW, agent, opt)
	defer func() {
		if posted {
			fmt.Fprintln(errW, stewardSwitchPostedMarker)
		}
	}()
	if err != nil {
		// A request from a room gets its failure reported in that room,
		// unless the supervisor already did. Before, a failure from a chat
		// request landed only in the shared room while the chat said
		// "switched" (sprint 776). A terminal caller sees the error itself.
		if !posted && strings.TrimSpace(opt.ReplyRoom) != "" {
			if perr := switchPostToStewardRoom(opt.ReplyRoom, fmt.Sprintf("steward switch to %s failed: %v", strings.TrimSpace(agent), err)); perr == nil {
				posted = true
			}
		}
		return nil, err
	}
	// Saved only once the switch has happened, so a refused or rolled-back
	// switch does not leave rooms.json naming an agent that is not running.
	path, err := saveStewardSwitchAgent(res.Agent)
	if err != nil {
		return nil, err
	}
	res.PersistedPath = path
	return res, nil
}

// switchStewardAgentOnce performs the switch. posted reports whether the
// outcome has already been posted to the rooms (by the supervisor).
func switchStewardAgentOnce(ctx context.Context, out, errW io.Writer, agent string, opt stewardSwitchOptions) (res *stewardSwitchResult, posted bool, err error) {
	canonical, err := validateStewardSwitchAgent(agent)
	if err != nil {
		return nil, false, err
	}
	res = &stewardSwitchResult{SchemaVersion: stewardSessionSchema, Agent: canonical}

	live, stale, err := switchLiveStewardSession()
	if err != nil {
		return nil, false, err
	}
	if stale && live != nil {
		_ = clearStewardSession()
		live = nil
	}
	if live != nil {
		res.Previous = live.Agent
		if strings.EqualFold(strings.TrimSpace(live.Agent), canonical) {
			res.Already = true
			return res, false, nil
		}
		timeout := opt.Timeout
		if timeout <= 0 {
			timeout = 6 * time.Minute
		}
		// IN PLACE. The running supervisor asks the incumbent for its note,
		// starts the successor and keeps the seat. Stopping and starting
		// instead released the seat, and a start needs a fresh attended claim,
		// so a switch asked for from chat could never finish (sprint 776
		// real-agent test).
		req := &stewardControlRequest{Action: stewardControlSwitch, Agent: canonical, ReplyRoom: opt.ReplyRoom}
		if err := switchPostControl(req); err != nil {
			return nil, false, fmt.Errorf("steward switch: could not reach the running steward: %w", err)
		}
		fmt.Fprintf(errW, "steward switch: asked the running steward to hand over to %s; waiting for %s's handoff note\n", canonical, live.Agent)
		ctl, err := switchWaitControl(req.ID, live.SupervisorPID, stewardControlPickup, timeout+time.Minute)
		if errors.Is(err, errStewardControlIgnored) {
			return nil, false, fmt.Errorf("steward switch: the running steward (pid %d) did not take the request; it predates in-place switching. "+
				"Restart it once (`bashy steward stop`, then `bashy steward start`); steward.agent is already saved as %s", live.SupervisorPID, canonical)
		}
		if err != nil {
			return nil, false, fmt.Errorf("steward switch: %w", err)
		}
		// The supervisor has posted the outcome to the rooms itself.
		res.RoomPosted = true
		res.NoteWritten, res.NoteID, res.NoteBy = ctl.NoteWritten, ctl.NoteID, ctl.NoteBy
		if !ctl.OK {
			return nil, true, fmt.Errorf("steward switch: %s", ctl.Error)
		}
		res.Agent = ctl.Agent
		return res, true, nil
	}

	startOut := out
	if opt.AsJSON {
		startOut = io.Discard
	}
	startOpt := stewardStartOptions{
		AgentName:   canonical,
		StaleAfter:  stewardHandoffStale,
		StopTimeout: 5 * time.Minute,
		NudgeWait:   10 * time.Minute,
		Sidecar:     true,
		Mediator:    true,
	}
	if err := switchStartStewardSession(ctx, startOut, errW, startOpt); err != nil {
		return nil, false, fmt.Errorf("steward switch: %s could not be started: %w", canonical, err)
	}

	text := fmt.Sprintf("steward switched: (none running) → %s", canonical)
	if err := switchPostToStewardRoom(opt.ReplyRoom, text); err != nil {
		fmt.Fprintf(errW, "steward switch: the switch could not be posted to the steward room (%v)\n", err)
	} else {
		res.RoomPosted = true
	}
	return res, true, nil
}

func newStewardSwitchCmd() *cobra.Command {
	var opt stewardSwitchOptions
	cmd := &cobra.Command{
		Use:   "switch <agent>",
		Short: "switch the steward's backing agent, keeping context via the handoff note",
		Long: `switch changes the agent holding the steward seat without losing context.

  1. VALIDATE  the agent: a fleet name, or a bare tool name (codex, muse)
               meaning that tool's best agent. Unknown names change nothing.
  2. CHECK     that the agent can be launched (the unsafe-launch guard, for
               one). A refusal leaves the current agent untouched.
  3. HAND OVER inside the running supervisor, which KEEPS THE SEAT: the
               current agent is asked for its handoff note while it is still
               running, then the new agent starts on a brief that resumes from
               it. If the new agent will not start, the old one is relaunched.
  4. POST      the outcome to the steward room, and to --reply-room (the room
               the request came from, such as the owner's private chat).
  5. SAVE      steward.agent in rooms.json, once the switch has happened.

With no steward running, switch is an ordinary start, which needs the seat.`,
		Example: `  bashy steward switch codex
  bashy steward switch codex-gpt-5.5
  bashy steward switch claude-opus5 --json`,
		Args:          cobra.ExactArgs(1),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			out, errW := cmd.OutOrStdout(), cmd.ErrOrStderr()
			res, err := switchStewardAgent(cmd.Context(), out, errW, args[0], opt)
			if err != nil {
				return err
			}
			if opt.AsJSON {
				return emitStewardJSON(out, res)
			}
			if res.Already {
				fmt.Fprintf(out, "steward: %s already holds this host; saved as steward.agent in %s\n", res.Agent, res.PersistedPath)
				return nil
			}
			prev := res.Previous
			if prev == "" {
				prev = "(none running)"
			}
			fmt.Fprintf(out, "steward switched: %s → %s\n", prev, res.Agent)
			fmt.Fprintf(out, "  saved:     steward.agent=%s in %s\n", res.Agent, res.PersistedPath)
			if res.NoteWritten {
				fmt.Fprintf(out, "  handoff:   %s (by %s)\n", res.NoteID, res.NoteBy)
			}
			fmt.Fprintf(out, "  room:      %s\n", map[bool]string{true: "switch posted to the steward room", false: "switch could not be posted (see above)"}[res.RoomPosted])
			return nil
		},
	}
	cmd.Flags().DurationVar(&opt.Timeout, "timeout", 6*time.Minute, "how long to wait for the incumbent's handoff note")
	cmd.Flags().BoolVar(&opt.AsJSON, "json", false, "emit the bashy-steward-session-v1 envelope")
	cmd.Flags().StringVar(&opt.ReplyRoom, "reply-room", "", "also post the outcome to this meet room (the room the request came from)")
	return cmd
}
