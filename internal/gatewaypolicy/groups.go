// Package gatewaypolicy maps atlas effects and host overrides to outpost groups.
package gatewaypolicy

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"

	"github.com/qiangli/bashy/internal/agentos/adapterembed"
	"gopkg.in/yaml.v3"
)

type Table struct {
	names, effects map[string]string
	workspaces     []string
	home           string
}

// Load takes a snapshot of the shipped defaults and the owner's host overrides.
func Load() (*Table, error) {
	const filename = "gateway-groups.yaml"
	data, err := adapterembed.FS.ReadFile("bundled/defaults/" + filename)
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
	table.home = home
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
	var rows struct {
		Names, Effects map[string][]string
		Workspaces     []string
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&rows); err != nil {
		return err
	}
	if rows.Workspaces != nil {
		for _, root := range rows.Workspaces {
			if root != "weave" && !filepath.IsAbs(root) {
				return fmt.Errorf("workspace %q must be absolute or weave", root)
			}
		}
		t.workspaces = rows.Workspaces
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
	return t.include("allow", effects)
}

// GroupArgv applies a name override only to the verb's own effects.
// Additional effects of this invocation still pass through the effect table.
func (t *Table) GroupArgv(name string, own, effects []string) string {
	group := t.Group(name, own)
	for _, effect := range effects {
		if !slices.Contains(own, effect) {
			group = t.include(group, []string{effect})
		}
	}
	return group
}

func (t *Table) include(group string, effects []string) string {
	if group == "never" {
		return group
	}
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

// Workspace resolves the actual directory before checking owner grants.
func (t *Table) Workspace(path string) (string, error) {
	_, dir, err := t.allowedRoot(path)
	return dir, err
}

// WorkspaceRoot resolves the actual directory and returns the allowed
// workspace root it sits in, so a caller can hand the root to what it runs
// (a git read confines every repository pointer to it). The resolved
// directory itself comes back too, since every check ran on it.
func (t *Table) WorkspaceRoot(path string) (string, string, error) {
	return t.allowedRoot(path)
}

func (t *Table) allowedRoot(path string) (string, string, error) {
	denied := fmt.Errorf("gateway directory %q is outside an allowed workspace; add the workspace to workspaces in defaults/gateway-groups.yaml and pass its absolute dir", path)
	if !filepath.IsAbs(path) {
		return "", "", denied
	}
	dir, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", "", denied
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return "", "", denied
	}
	account, err := user.Current()
	if err != nil {
		return "", "", fmt.Errorf("gateway cannot identify account home; check the host account")
	}
	for _, home := range []string{account.HomeDir, os.Getenv("HOME")} {
		if home == "" {
			continue
		}
		real, err := resolveExistingHomeAncestor(home)
		if err != nil {
			return "", "", fmt.Errorf("gateway cannot resolve home directory %q: %w; check that this folder can be read, or set HOME to the right folder", home, err)
		}
		// Compare identities too: the host filesystem may fold case.
		for ancestor := real; ; ancestor = filepath.Dir(ancestor) {
			fi, err := os.Stat(ancestor)
			if err != nil {
				return "", "", fmt.Errorf("gateway cannot inspect home directory %q: %w; check that this folder can be read, or set HOME to the right folder", home, err)
			}
			if os.SameFile(info, fi) {
				return "", "", fmt.Errorf("gateway dir contains the home directory; choose an allowed workspace below it")
			}
			if ancestor == filepath.Dir(ancestor) {
				break
			}
		}
	}
	for _, root := range t.workspaces {
		weave := root == "weave"
		if weave {
			root = filepath.Join(t.home, "weave")
		}
		real, err := filepath.EvalSymlinks(root)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(real, dir)
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		if weave {
			parts := strings.Split(rel, string(filepath.Separator))
			if len(parts) < 3 || parts[1] != "workspaces" {
				continue
			}
		}
		return real, dir, nil
	}
	return "", "", denied
}

// resolveExistingHomeAncestor resolves home if it exists; when home does not
// exist (os.ErrNotExist), it walks up to the nearest existing parent directory
// so ancestor checks still refuse any directory that would contain home.
// Every error other than os.ErrNotExist fails closed.
func resolveExistingHomeAncestor(home string) (string, error) {
	cur := home
	for {
		real, err := filepath.EvalSymlinks(cur)
		if err == nil {
			return real, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		// A dangling symlink reports os.ErrNotExist from EvalSymlinks, and
		// walking up from the link would miss the target's ancestors.
		if _, lerr := os.Lstat(cur); lerr == nil {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", err
		}
		cur = parent
	}
}
