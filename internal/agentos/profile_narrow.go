package agentos

import (
	"errors"
	"fmt"
)

// narrowProfile returns the child profile a trusted delegating supervisor may
// grant from its own parent profile. Names are assumed already validated by
// the registry. A nil parent or child is a missing profile. A non-nil empty
// child is an explicit deny-all and yields a non-nil empty result. Duplicate
// names in either input, or any child name absent from parent (expansion),
// are errors; on error the result is nil. The result is a fresh copy of the
// child names in their original order and shares no storage with the inputs.
func narrowProfile(parent, child []string) ([]string, error) {
	if parent == nil {
		return nil, errors.New("agentos: parent profile is missing")
	}
	if child == nil {
		return nil, errors.New("agentos: child profile is missing")
	}

	allowed := make(map[string]struct{}, len(parent))
	for _, name := range parent {
		if _, dup := allowed[name]; dup {
			return nil, fmt.Errorf("agentos: duplicate name %q in parent profile", name)
		}
		allowed[name] = struct{}{}
	}

	if len(child) == 0 {
		return make([]string, 0), nil
	}

	seen := make(map[string]struct{}, len(child))
	for _, name := range child {
		if _, dup := seen[name]; dup {
			return nil, fmt.Errorf("agentos: duplicate name %q in child profile", name)
		}
		if _, ok := allowed[name]; !ok {
			return nil, fmt.Errorf("agentos: name %q expands parent profile", name)
		}
		seen[name] = struct{}{}
	}

	out := make([]string, len(child))
	copy(out, child)
	return out, nil
}
