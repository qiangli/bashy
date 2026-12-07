// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/meet"
)

const stewardDigestWeek = 7 * 24 * time.Hour

type stewardDigestState struct {
	Since  time.Time       `json:"since"`
	Urgent map[string]bool `json:"urgent,omitempty"`
}

// checkStewardDigest runs in the seat's serial duty loop. The cursor lives in
// the same account-scoped directory as the journals and survives restarts.
func checkStewardDigest(dir, owner string, now time.Time, needs func() ([]ask.Request, error), post func(string, string) error) error {
	path := filepath.Join(dir, "digest-state.json")
	state := stewardDigestState{Since: now}
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		if err := json.Unmarshal(data, &state); err != nil {
			return err
		}
	case errors.Is(err, os.ErrNotExist):
		if err := writeStewardJSONAtomic(path, state); err != nil {
			return err
		}
	default:
		return err
	}

	pending, err := needs()
	if err != nil {
		return err
	}
	weekly := !now.Before(state.Since.Add(stewardDigestWeek))
	urgent := make(map[string]bool)
	var waiting []ask.Request
	for _, request := range pending {
		if !request.IsNeed() || !request.Pending(now) || !strings.EqualFold(request.Approval.Need.Human, owner) || !ask.NeedsHuman(request, now) {
			continue
		}
		isUrgent := request.Approval.Need.Urgency == "urgent"
		if isUrgent {
			urgent[request.ID] = true
		}
		if weekly || (isUrgent && !state.Urgent[request.ID]) {
			waiting = append(waiting, request)
		}
	}
	if !weekly && len(waiting) == 0 && maps.Equal(urgent, state.Urgent) {
		return nil
	}

	text, err := buildStewardDigest(dir, state.Since, now, weekly, waiting)
	if err != nil {
		return err
	}
	if text != "" {
		// A weekly retry keeps its identity until the cursor is advanced.
		key := "week/" + state.Since.Format(time.RFC3339Nano)
		if !weekly {
			var ids []string
			for _, request := range waiting {
				ids = append(ids, request.ID)
			}
			slices.Sort(ids)
			key = fmt.Sprintf("urgent/%x", sha256.Sum256([]byte(strings.Join(ids, "\n"))))
		}
		if err := post(key, text); err != nil {
			return err
		}
	}
	if weekly {
		state.Since = now
	}
	state.Urgent = urgent
	return writeStewardJSONAtomic(path, state)
}

func readStewardDigestJournal[T any](dir, name string, visit func(T)) error {
	file, err := os.Open(filepath.Join(dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer file.Close()
	decoder := json.NewDecoder(file)
	for {
		var row T
		if err := decoder.Decode(&row); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("read %s: %w", name, err)
		}
		visit(row)
	}
}

func buildStewardDigest(dir string, since, now time.Time, weekly bool, waiting []ask.Request) (string, error) {
	inWindow := func(at time.Time) bool { return at.After(since) && !at.After(now) }
	ran, changes := map[string]bool{}, map[string]bool{}
	if weekly {
		err := readStewardDigestJournal(dir, "duty-runs.jsonl", func(run stewardDutyRun) {
			if !inWindow(run.FinishedAt) {
				return
			}
			switch run.Name {
			case "wakeup":
				ran["Checked for tools to connect"] = true
			case "health":
				ran["Checked that Bashy and its outpost are healthy"] = true
			}
		})
		if err != nil {
			return "", err
		}
		err = readStewardDigestJournal(dir, "duty-findings.jsonl", func(event maintenanceEvent) {
			at, err := time.Parse(time.RFC3339Nano, event.At)
			if err != nil || !inWindow(at) {
				return
			}
			switch event.Outcome {
			case "connected":
				// The original journal used a fixed installer recipe. Read
				// the known tool name without copying the recipe or the finding.
				if len(event.Undo) == 4 && event.Undo[0] == "install-agent" &&
					event.Undo[2] == "--all" && event.Undo[3] == "--uninstall" {
					if _, known := agentAllSpecs[event.Undo[1]]; known {
						changes["Connected "+event.Undo[1]+" to Bashy"] = true
					}
				}
			case "changed":
				changes["The tool check found a change in the available tools or agents"] = true
			}
		})
		if err != nil {
			return "", err
		}
	}
	if len(changes) == 0 && len(waiting) == 0 {
		return "", nil
	}

	var text strings.Builder
	if weekly {
		text.WriteString("Your weekly steward update\n")
	} else {
		text.WriteString("Your steward needs your attention now\n")
	}
	for _, line := range slices.Sorted(maps.Keys(ran)) {
		fmt.Fprintf(&text, "\n- %s.", line)
	}
	for _, line := range slices.Sorted(maps.Keys(changes)) {
		fmt.Fprintf(&text, "\n- %s.", line)
	}
	for _, request := range waiting {
		fmt.Fprintf(&text, "\n- %s", stewardDigestNeed(request))
	}
	if len(waiting) != 0 {
		text.WriteString("\n\nOpen Needs on your board to review the requests.")
	}
	return text.String(), nil
}

func stewardDigestNeed(request ask.Request) string {
	need := request.Approval.Need
	// Only replay labels reconstructed from Bashy's fixed vocabulary.
	// A free-text title, risk, ref, or option could contain a credential.
	for tool := range agentAllSpecs {
		title := "Connect " + tool + " to Bashy"
		if tool == "codex" {
			title += " with its current login shell"
		}
		if need.Key == "steward:wakeup:"+tool && strings.TrimSuffix(need.Title, "?") == title {
			return title + " is waiting for your decision."
		}
	}
	if need.Key == "steward:wakeup:codex-shell" && need.Title == "A decision from the owner is needed to change the login shell for Codex" {
		return "Changing the login shell for Codex needs your decision."
	}
	label := "A request needs your attention"
	switch need.Kind {
	case ask.NeedDecision, ask.NeedApproval:
		label = "A request needs your go-ahead or refusal"
	case ask.NeedInfo:
		label = "A request needs information from you"
	case ask.NeedAction:
		label = "A request needs you to take action"
	}
	switch {
	case slices.Contains(need.Risk, "credential"):
		label = "A sign-in or credential needs your attention"
	case slices.Contains(need.Risk, "policy"):
		label = "A policy decision needs your attention"
	case slices.Contains(need.Risk, "budget"):
		label = "A spending decision needs your attention"
	}
	if id, err := hex.DecodeString(request.ID); err == nil && len(id) == 16 {
		return fmt.Sprintf("%s (request %s).", label, request.ID[:8])
	}
	return label + "."
}

func postStewardDigest(owner, key, text string) error {
	rooms, err := meet.Rooms()
	if err != nil {
		return err
	}
	for _, room := range rooms {
		if !room.Permanent || !strings.HasPrefix(room.Name, "dm-") || !strings.HasSuffix(room.Name, "-steward") {
			continue
		}
		st, _, err := meet.Room(room.ID)
		if err != nil || st == nil || st.DMRole != "steward" || !strings.EqualFold(st.Human, owner) ||
			st.Shared || st.Storage != "" || st.Circle != "" || st.ContactChat != nil ||
			len(st.Observers) != 0 || len(st.Participants) != 0 {
			continue
		}
		origin := meet.RoomRelayOrigin{Source: "steward-digest", RequestID: key}
		directed, other, _, err := meet.HistoryRecords(st.ID, st.Human, 0)
		if err != nil {
			return err
		}
		for _, record := range slices.Concat(directed, other) {
			if record.Event.Speaker == "steward" && record.Event.Relay != nil && *record.Event.Relay == origin {
				return nil
			}
		}
		// Append directly to the private chat transcript without dispatching
		// a turn, relaying the message, or choosing a model.
		return meet.AppendEvent(st.ID, meet.Event{Round: st.Round, Speaker: "steward",
			Role: string(meet.RoleParticipant), Kind: "message", Text: text, TS: time.Now(), Relay: &origin})
	}
	return errors.New("the owner's private steward chat is unavailable")
}
