package agentos

import (
	"testing"

	"github.com/qiangli/bashy/internal/agentos/adapterembed"
	"github.com/qiangli/yoke/pkg/atlas"
)

func TestYokeInventory(t *testing.T) {
	check := func(name string) {
		switch yokeReason[name] {
		case "1", "2", "3", "leaves later":
		default:
			t.Errorf("missing reason for %s", name)
		}
	}
	for name, adapter := range adaptedVerbs {
		if adapter[0] == "yoke" {
			check(name)
			check(adapter[1])
		}
	}
	entries, err := adapterembed.FS.ReadDir("yoke")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() {
			check(e.Name())
		}
	}
	for _, name := range atlasCommandNames() {
		if e, ok := atlas.Lookup(name); ok && e.Origin == atlas.OriginBashy {
			check(name)
		}
	}
	for _, names := range [][]string{alwaysShimVerbs, directFrontDoorVerbs, hiddenFrontDoorVerbs, curatedHiddenVerbs} {
		for _, name := range names {
			check(name)
		}
	}
}
