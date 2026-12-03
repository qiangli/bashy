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
// without losing context. It persists the choice in rooms.json (steward.agent)
// so a restart comes back on the new agent, stops the incumbent through the
// ordinary handoff path (stopStewardSession, which asks for and verifies a
// handoff note), starts the successor via startStewardSession (whose bootstrap
// brief surveys that note), and posts the switch to the steward room.

const stewardRoomsSchema = "bashy-meet-permanent-rooms-v1"

type stewardSwitchOptions struct {
	Timeout time.Duration
	AsJSON  bool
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
func postStewardSwitchToRoom(text string) error {
	_, err := meet.Post("steward", "steward", text)
	return err
}

func switchStewardAgent(ctx context.Context, out, errW io.Writer, agent string, opt stewardSwitchOptions) (*stewardSwitchResult, error) {
	canonical, err := validateStewardSwitchAgent(agent)
	if err != nil {
		return nil, err
	}
	path, err := saveStewardSwitchAgent(canonical)
	if err != nil {
		return nil, err
	}
	res := &stewardSwitchResult{SchemaVersion: stewardSessionSchema, Agent: canonical, PersistedPath: path}

	live, stale, err := switchLiveStewardSession()
	if err != nil {
		return nil, err
	}
	if stale && live != nil {
		_ = clearStewardSession()
		live = nil
	}
	var outcome *stewardStopOutcome
	if live != nil {
		res.Previous = live.Agent
		if strings.EqualFold(strings.TrimSpace(live.Agent), canonical) {
			res.Already = true
			return res, nil
		}
		timeout := opt.Timeout
		if timeout <= 0 {
			timeout = 6 * time.Minute
		}
		// stopStewardSession asks the incumbent for its handoff note and
		// verifies one landed; the successor's brief surveys that note.
		outcome, err = switchStopStewardSession(errW, live, timeout, false)
		if err != nil {
			return nil, fmt.Errorf("steward switch: the incumbent could not be stopped (the saved agent in rooms.json will take effect on the next start): %w", err)
		}
		res.NoteWritten, res.NoteID, res.NoteBy = outcome.NoteWritten, outcome.NoteID, outcome.NoteBy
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
		return nil, fmt.Errorf("steward switch: the successor could not be started (the saved agent in rooms.json will take effect on the next start): %w", err)
	}

	prev := res.Previous
	if prev == "" {
		prev = "(none running)"
	}
	text := fmt.Sprintf("steward switched: %s → %s", prev, canonical)
	if outcome != nil && outcome.NoteWritten {
		text += fmt.Sprintf(" — handoff note %s (by %s)", outcome.NoteID, outcome.NoteBy)
		if d := strings.TrimSpace(outcome.NoteDetail); d != "" {
			text += ": " + d
		}
	}
	if err := switchPostToStewardRoom(text); err != nil {
		fmt.Fprintf(errW, "steward switch: the switch could not be posted to the steward room (%v)\n", err)
	} else {
		res.RoomPosted = true
	}
	return res, nil
}

func newStewardSwitchCmd() *cobra.Command {
	var opt stewardSwitchOptions
	cmd := &cobra.Command{
		Use:   "switch <agent>",
		Short: "switch the steward's backing agent, keeping context via the handoff note",
		Long: `switch changes the agent holding the steward seat without losing context.

  1. VALIDATE  the named agent with the fleet catalog (Catalog.Binding); an
               unknown agent is refused before anything changes.
  2. SAVE      it as steward.agent in rooms.json, so a restart comes back on
               the new agent.
  3. HAND OVER the incumbent is stopped through the ordinary stop path, which
               asks it for a handoff note and verifies one landed.
  4. START     the successor through the ordinary start path; its bootstrap
               brief resumes from that note.
  5. POST      the switch (with the handoff note id) to the steward room.`,
		Example: `  bashy steward switch codex-gpt-5.5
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
	return cmd
}
