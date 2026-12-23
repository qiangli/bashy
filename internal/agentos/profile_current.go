package agentos

import (
	"errors"
	"fmt"
	"slices"
)

func (g *profileGrant) checkCurrent() error {
	if g == nil {
		return errors.New("nil profile grant")
	}

	seen := make(map[*profileGrant]struct{})
	for cur := g; cur != nil; cur = cur.parent {
		if _, exists := seen[cur]; exists {
			return fmt.Errorf("profile grant ancestor cycle detected at %q", cur.name)
		}
		seen[cur] = struct{}{}

		current, err := loadNamedProfile(cur.name)
		if err != nil {
			return fmt.Errorf("profile %q unavailable: %w", cur.name, err)
		}
		if cur.tools == nil || !slices.Equal(current, cur.tools) {
			return fmt.Errorf("profile %q changed", cur.name)
		}
		if cur.parent != nil {
			if _, err := narrowProfile(cur.parent.tools, current); err != nil {
				return fmt.Errorf("profile %q expands parent %q: %w", cur.name, cur.parent.name, err)
			}
		}
	}

	return nil
}
