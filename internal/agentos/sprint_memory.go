// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/qiangli/yoke/pkg/agentmem"
	"github.com/qiangli/yoke/pkg/handoff"
	"github.com/qiangli/yoke/pkg/role"
	"github.com/qiangli/yoke/pkg/weave"
	"github.com/spf13/cobra"
)

type sprintMemorySources struct {
	agentmem.HandoffSource
}

func (sprintMemorySources) SprintContinuity(uuid string) (string, error) {
	uuid = strings.TrimSpace(uuid)
	if uuid == "" {
		return "", nil
	}
	dir, err := weave.SprintStoreDir()
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(filepath.Join(dir, "queue.json"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fs.ErrNotExist
		}
		return "", err
	}
	var q struct {
		Stories []struct {
			ID         int64  `json:"id"`
			UUID       string `json:"uuid"`
			Continuity string `json:"continuity"`
		} `json:"stories"`
	}
	if err := json.Unmarshal(data, &q); err != nil {
		return "", fmt.Errorf("sprint continuity: %w", err)
	}
	for _, s := range q.Stories {
		storyUUID := strings.TrimSpace(s.UUID)
		if storyUUID == "" {
			if sc, serr := weave.ResolveSprintScope(s.ID); serr == nil {
				storyUUID = strings.TrimSpace(sc.UUID)
			}
		}
		if strings.EqualFold(storyUUID, uuid) {
			return strings.TrimSpace(s.Continuity), nil
		}
	}
	return "", fs.ErrNotExist
}

func conductorMemoryKey(sprintID int64) string {
	return fmt.Sprintf("role:conductor:%d", sprintID)
}

func resolveSprintIDForMemory(arg string) (int64, bool) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return 0, false
	}
	if id, err := strconv.ParseInt(strings.TrimPrefix(arg, "#"), 10, 64); err == nil && id > 0 {
		return id, true
	}
	if sc, err := weave.ResolveSprintScopeByHandle(arg); err == nil && sc.ID > 0 {
		return sc.ID, true
	}
	return 0, false
}

func lookupSprintCardForMemory(sprintID int64) (uuid, roomRef, continuity string, ok bool) {
	dir, err := weave.SprintStoreDir()
	if err != nil || strings.TrimSpace(dir) == "" {
		return "", "", "", false
	}
	data, err := os.ReadFile(filepath.Join(dir, "queue.json"))
	if err != nil {
		return "", "", "", false
	}
	var q struct {
		Stories []struct {
			ID         int64         `json:"id"`
			UUID       string        `json:"uuid"`
			Continuity string        `json:"continuity"`
			Contact    *role.Contact `json:"contact,omitempty"`
		} `json:"stories"`
	}
	if err := json.Unmarshal(data, &q); err != nil {
		return "", "", "", false
	}
	for _, s := range q.Stories {
		if s.ID != sprintID {
			continue
		}
		uuid = strings.TrimSpace(s.UUID)
		continuity = strings.TrimSpace(s.Continuity)
		if s.Contact != nil && (s.Contact.Kind == "" || strings.EqualFold(s.Contact.Kind, "meet")) {
			roomRef = strings.TrimSpace(s.Contact.Ref)
		}
		if uuid == "" || roomRef == "" {
			if sc, serr := weave.ResolveSprintScope(sprintID); serr == nil {
				if uuid == "" {
					uuid = strings.TrimSpace(sc.UUID)
				}
				if roomRef == "" {
					roomRef = strings.TrimSpace(sc.RoomRef)
				}
			}
		}
		return uuid, roomRef, continuity, true
	}
	return "", "", "", false
}

func syncConductorMemoryIndex(sprintID int64, latestHandoff string, forceTouch bool) error {
	if sprintID <= 0 {
		return nil
	}
	latestHandoff = strings.TrimSpace(latestHandoff)
	uuid, roomRef, _, cardExists := lookupSprintCardForMemory(sprintID)
	key, err := agentmem.ParseKey(conductorMemoryKey(sprintID))
	if err != nil {
		return err
	}
	if !cardExists && latestHandoff == "" && !forceTouch {
		if _, statErr := os.Stat(filepath.Join(agentmem.DefaultDir(), key.Slug())); os.IsNotExist(statErr) {
			return nil
		}
	}
	store, err := agentmem.Open("", key)
	if err != nil {
		return err
	}
	idx, err := store.LoadIndex()
	if err != nil {
		return err
	}
	changed := forceTouch
	if latestHandoff != "" && idx.LatestHandoff != latestHandoff {
		idx.LatestHandoff = latestHandoff
		changed = true
	}
	if uuid != "" && idx.SprintUUID != uuid {
		idx.SprintUUID = uuid
		changed = true
	}
	if roomRef != "" && !containsMemoryRoom(idx.Rooms, roomRef) {
		idx.Rooms = append(idx.Rooms, roomRef)
		changed = true
	}
	if !changed {
		return nil
	}
	idx.UpdatedAt = time.Now().UTC()
	return store.SaveIndex(idx)
}

func containsMemoryRoom(rooms []string, target string) bool {
	for _, r := range rooms {
		if r == target {
			return true
		}
	}
	return false
}

func conductorMemoryBrief(sprintID int64) string {
	if sprintID <= 0 {
		return ""
	}
	_ = syncConductorMemoryIndex(sprintID, "", false)
	key, err := agentmem.ParseKey(conductorMemoryKey(sprintID))
	if err != nil {
		return ""
	}
	if _, statErr := os.Stat(filepath.Join(agentmem.DefaultDir(), key.Slug())); os.IsNotExist(statErr) {
		return ""
	}
	store, err := agentmem.Open("", key)
	if err != nil {
		return ""
	}
	brief, err := agentmem.Brief(store, sprintMemorySources{})
	if err != nil {
		return ""
	}
	return brief
}

func prependConductorBrief(sprintID int64, text string) string {
	brief := conductorMemoryBrief(sprintID)
	if brief == "" {
		return text
	}
	if text == "" {
		return brief
	}
	return brief + text
}

func writeConductorHandoffAndIndex(sprintID int64, message string) error {
	now := time.Now().UTC()
	cwd, _ := os.Getwd()
	message = strings.TrimSpace(message)
	if message == "" {
		_, _, message, _ = lookupSprintCardForMemory(sprintID)
	}
	var roots []string
	if cwd != "" {
		roots = []string{cwd}
	}
	rec := &handoff.Record{
		SchemaVersion: handoff.SchemaVersion,
		ID:            handoff.NewID(now, fmt.Sprintf("%s#conductor:%d:%d", cwd, sprintID, now.UnixNano())),
		CreatedAt:     now,
		Role:          conductorMemoryKey(sprintID),
		Continuity:    message,
		Project:       handoff.Project{Name: fmt.Sprintf("sprint-%d", sprintID), Primary: cwd, Roots: roots},
	}
	if _, err := handoff.Save(handoff.DefaultDir(), rec); err != nil {
		return err
	}
	return syncConductorMemoryIndex(sprintID, rec.ID, true)
}

func looksLikeJSONEnvelope(b []byte) bool {
	trimmed := bytes.TrimSpace(b)
	return len(trimmed) > 0 && trimmed[0] == '{'
}

func withSprintAgentMemory() weave.SprintOption {
	return func(root *cobra.Command) {
		for _, child := range root.Commands() {
			switch child.Name() {
			case "start", "take":
				wrapSprintSeatMemoryBrief(child)
			case "checkpoint":
				wrapSprintCheckpointMemoryIndex(child)
			case "handoff":
				wrapSprintHandoffMemoryIndex(child)
			}
		}
	}
}

func wrapSprintSeatMemoryBrief(cmd *cobra.Command) {
	original := cmd.RunE
	if original == nil {
		return
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		origOut := cmd.OutOrStdout()
		var captured bytes.Buffer
		cmd.SetOut(&captured)
		err := original(cmd, args)
		cmd.SetOut(origOut)
		if err != nil {
			_, _ = origOut.Write(captured.Bytes())
			return err
		}
		if len(args) > 0 {
			if id, ok := resolveSprintIDForMemory(args[0]); ok {
				if memBrief := conductorMemoryBrief(id); memBrief != "" && !looksLikeJSONEnvelope(captured.Bytes()) {
					_, _ = io.WriteString(origOut, memBrief)
				}
			}
		}
		_, _ = origOut.Write(captured.Bytes())
		return nil
	}
}

func wrapSprintCheckpointMemoryIndex(cmd *cobra.Command) {
	original := cmd.RunE
	if original == nil {
		return
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if err := original(cmd, args); err != nil {
			return err
		}
		if len(args) > 0 {
			if id, ok := resolveSprintIDForMemory(args[0]); ok {
				_ = syncConductorMemoryIndex(id, "", true)
			}
		}
		return nil
	}
}

func wrapSprintHandoffMemoryIndex(cmd *cobra.Command) {
	original := cmd.RunE
	if original == nil {
		return
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if err := original(cmd, args); err != nil {
			return err
		}
		if len(args) > 0 {
			if id, ok := resolveSprintIDForMemory(args[0]); ok {
				msg, _ := cmd.Flags().GetString("message")
				_ = writeConductorHandoffAndIndex(id, msg)
			}
		}
		return nil
	}
}
