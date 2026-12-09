// Package gatewaypolicy maps atlas effects and host overrides to outpost groups.
package gatewaypolicy

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/qiangli/bashy/internal/agentos/adapterembed"
	"gopkg.in/yaml.v3"
)

type Table struct {
	names, effects map[string]string
}

// Load takes a snapshot of the shipped defaults and the owner's host overrides.
func Load() (*Table, error) {
	const filename = "gateway-groups.yaml"
	data, err := adapterembed.FS.ReadFile("examples/defaults/" + filename)
	if err != nil {
		return nil, err
	}
	table := &Table{names: make(map[string]string), effects: make(map[string]string)}
	if err := table.apply(data); err != nil {
		return nil, err
	}
	home := os.Getenv("BASHY_HOME")
	if home == "" {
		userHome, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		home = filepath.Join(userHome, ".bashy")
	}
	data, err = os.ReadFile(filepath.Join(home, "defaults", filename))
	if errors.Is(err, os.ErrNotExist) {
		return table, nil
	}
	if err != nil {
		return nil, err
	}
	return table, table.apply(data)
}

func (t *Table) apply(data []byte) error {
	var rows struct{ Names, Effects map[string][]string }
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&rows); err != nil {
		return err
	}
	if err := applyGroups(t.names, rows.Names); err != nil {
		return err
	}
	return applyGroups(t.effects, rows.Effects)
}

func applyGroups(dest map[string]string, rows map[string][]string) error {
	seen := make(map[string]bool)
	for group, items := range rows {
		switch group {
		case "allow", "audit", "approve", "never":
		default:
			return fmt.Errorf("unknown gateway group %q", group)
		}
		for _, item := range items {
			if seen[item] {
				return fmt.Errorf("duplicate gateway group for %s", item)
			}
			dest[item], seen[item] = group, true
		}
	}
	return nil
}

// Override returns the host's effective per-name rule, if any.
func (t *Table) Override(name string) string { return t.names[name] }

// Group applies name overrides before comparing the command's narrowed effects.
func (t *Table) Group(name string, effects []string) string {
	if group := t.Override(name); group != "" {
		return group
	}
	if len(effects) == 0 {
		return "never"
	}
	group := "allow"
	for _, effect := range effects {
		switch t.effects[effect] {
		case "allow":
		case "audit":
			if group == "allow" {
				group = "audit"
			}
		case "approve":
			group = "approve"
		default:
			return "never"
		}
	}
	return group
}
