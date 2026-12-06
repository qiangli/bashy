package agentos

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/qiangli/yoke/pkg/contacts"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/meet"
)

// The pinned meet API's HistoryRecords is an inbox view (it omits outbound
// posts). Read the complete existing store with its public types instead.
func roomCardLocalRooms(ctx context.Context, circle, profile string) ([]any, error) {
	base, err := meet.BaseDir()
	if err != nil {
		return nil, fmt.Errorf("meet directory unavailable; run bashy meet list: %w", err)
	}
	entries, err := os.ReadDir(base)
	if os.IsNotExist(err) {
		return []any{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("meet sessions unreadable; run bashy meet list: %w", err)
	}
	rooms := []any{}
	host, _, _ := fleet.PairedOutpost()
	var store string
	resolved := false
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(base, entry.Name(), "state.json"))
		if err != nil {
			continue
		}
		var st meet.State
		if json.Unmarshal(raw, &st) != nil || st.ID != entry.Name() || !st.Shared {
			continue
		}
		matches := st.OwnedStorageCircle == circle
		if st.ContactChat != nil {
			matches = st.ContactChat.Circle == circle || st.ContactChat.Circle == profile+"/"+circle
		}
		if !matches && st.OwnedStorageCircle == "" && st.ContactChat == nil && st.Storage != "" {
			if !resolved {
				store, err = contacts.CircleStorage(ctx, circle)
				resolved = true
			}
			matches = err == nil && store != "" && st.Storage == store
		}
		if !matches {
			continue
		}
		roster := meet.SharedRoster(&st, host)
		if st.ContactChat != nil {
			roster = []string{st.ContactChat.Self, st.ContactChat.Peer}
		}
		updated := st.Created
		if info, err := os.Stat(filepath.Join(base, entry.Name(), "transcript.jsonl")); err == nil {
			updated = info.ModTime()
		}
		rooms = append(rooms, map[string]any{"room": st.ID, "topic": st.Topic, "roster": roster, "updated_at": updated})
	}
	return rooms, nil
}

func roomCardLocalHistory(room string, in roomCardInput) (map[string]any, error) {
	base, err := meet.BaseDir()
	if err != nil {
		return nil, fmt.Errorf("meet directory unavailable; run bashy meet list: %w", err)
	}
	f, err := os.Open(filepath.Join(base, room, "transcript.jsonl"))
	posts := []any{}
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("room transcript unreadable; run bashy meet show %s: %w", room, err)
	}
	if err == nil {
		defer f.Close()
		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 65536), 4<<20)
		host, _, _ := fleet.PairedOutpost()
		for seq := 0; scanner.Scan(); seq++ {
			var e meet.Event
			if json.Unmarshal(scanner.Bytes(), &e) != nil {
				return nil, fmt.Errorf("invalid room transcript record; run bashy meet show %s", room)
			}
			id := fmt.Sprintf("local-%s-%d", room, seq)
			if e.Origin != nil && strings.HasPrefix(e.Origin.Source, "session:") {
				id = strings.TrimPrefix(e.Origin.Source, "session:")
			}
			from := meet.QualifySharedSeat(e.Speaker, host)
			if e.FromSeat != "" {
				from = e.FromSeat
			}
			posts = append(posts, map[string]any{"id": id, "room": room, "from": from, "body": e.Text, "at": e.TS, "kind": e.Kind})
		}
		if err := scanner.Err(); err != nil {
			return nil, fmt.Errorf("room transcript read failed; run bashy meet show %s: %w", room, err)
		}
	}
	// Remote intake may append an older post after a newer one.
	slices.SortStableFunc(posts, func(a, b any) int {
		return a.(map[string]any)["at"].(time.Time).Compare(b.(map[string]any)["at"].(time.Time))
	})
	// Use stable source IDs as page boundaries.
	end := len(posts)
	if in.Before != "" {
		end = slices.IndexFunc(posts, func(p any) bool { return p.(map[string]any)["id"] == in.Before })
		if end < 0 {
			return nil, fmt.Errorf("history boundary no longer exists; call room_card_read(circle, room) without before")
		}
	}
	start := max(0, end-in.Limit)
	next := ""
	if start > 0 {
		next = posts[start].(map[string]any)["id"].(string)
	}
	return map[string]any{"posts": posts[start:end], "next": next}, nil
}
