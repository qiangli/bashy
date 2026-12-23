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
	if g.revoked.Load() {
		return fmt.Errorf("profile %q grant revoked", g.name)
	}

	seen := make(map[*profileGrant]struct{})
	for cur := g; cur != nil; cur = cur.parent {
		if _, exists := seen[cur]; exists {
			g.revoked.Store(true)
			return fmt.Errorf("profile grant ancestor cycle detected at %q", cur.name)
		}
		seen[cur] = struct{}{}

		if cur.revoked.Load() {
			g.revoked.Store(true)
			return fmt.Errorf("profile %q grant revoked", cur.name)
		}

		current, err := loadNamedProfile(cur.name)
		if err != nil {
			cur.revoked.Store(true)
			g.revoked.Store(true)
			return fmt.Errorf("profile %q unavailable: %w", cur.name, err)
		}
		if cur.tools == nil || !slices.Equal(current, cur.tools) {
			cur.revoked.Store(true)
			g.revoked.Store(true)
			return fmt.Errorf("profile %q changed", cur.name)
		}
		if cur.parent != nil {
			if _, err := narrowProfile(cur.parent.tools, current); err != nil {
				cur.revoked.Store(true)
				g.revoked.Store(true)
				return fmt.Errorf("profile %q expands parent %q: %w", cur.name, cur.parent.name, err)
			}
		}
	}

	return nil
}
