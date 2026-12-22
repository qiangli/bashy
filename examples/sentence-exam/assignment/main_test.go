package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/qiangli/bashy/examples/sentence-exam/internal/design"
)

func TestInventory(t *testing.T) {
	m, err := design.Generate("..", "open", 945)
	if err != nil {
		t.Fatal(err)
	}
	if m.Status != "template-unresolved" || len(m.Roster) != 11 || !slices.Equal(m.OwnerOnly, []string{"A19", "A20", "A21"}) {
		t.Fatal("roster or authority changed")
	}
	counts := map[string]int{}
	first := map[string]int{}
	seen := map[string]bool{}
	for _, b := range m.Blocks {
		key := b.Channel + b.Pair + b.Trial
		if seen[key] {
			t.Fatal("duplicate", key)
		}
		seen[key] = true
		counts[b.Channel] += len(b.Arms)
		if b.Channel == "A" {
			if !slices.Equal(b.Arms, []string{"translate"}) {
				t.Fatal(b)
			}
			continue
		}
		if len(b.Arms) != 2 || !slices.Contains(b.Arms, "nl") || !slices.Contains(b.Arms, "bashsharp") {
			t.Fatal(b)
		}
		if b.Trial[len(b.Trial)-1] == '2' && (b.Channel != "B" || b.Band != "L5") {
			t.Fatal(b)
		}
		var num int
		if _, err := fmt.Sscanf(b.Case, "R%d", &num); err != nil {
			t.Fatal(err)
		}
		first[fmt.Sprintf("%s/%s/%c/%d/%s", b.Channel, b.Pair, b.Trial[len(b.Trial)-1], (num-1)/4, b.Arms[0])]++
	}
	if len(seen) != 736 || !reflect.DeepEqual(counts, map[string]int{"A": 480, "B": 320, "C": 192}) || len(first) != 128 {
		t.Fatal(counts, len(first))
	}
	for k, n := range first {
		if n != 2 {
			t.Fatal(k, n)
		}
	}
}

func TestManifest(t *testing.T) {
	m, err := design.Generate("..", "open", 945)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "manifest.json")
	write := func() {
		raw, err := json.MarshalIndent(m, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, append(raw, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write()
	if err = run("..", "open", 945, path); err != nil {
		t.Fatal(err)
	}
	if run("..", "link", 945, path) == nil || run("..", "open", 946, path) == nil {
		t.Fatal("accepted changed mode or seed")
	}
	m.Blocks[0], m.Blocks[1] = m.Blocks[1], m.Blocks[0]
	write()
	if run("..", "open", 945, path) == nil {
		t.Fatal("accepted reordering")
	}
	if _, err := design.CheckPilot([]byte(`[{"id":"A01","want":"T1"},{"id":"A01","want":"T1"}]`)); err == nil {
		t.Fatal("accepted repeated ID")
	}
}
