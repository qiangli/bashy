package agentos

import (
	"errors"
	"os"
	"sync/atomic"
)

type profileGrant struct {
	name    string
	tools   []string
	root    *os.Root
	parent  *profileGrant
	revoked atomic.Bool
}

func bindProfile(name string, root *os.Root, parent *profileGrant, route string) (*profileGrant, error) {
	if name == "" || (route != "shell" && route != "mcp") {
		return nil, errors.New("bindProfile: missing name or unsupported route")
	}
	// Only the trusted launcher creates a top-level grant.
	if parent != nil {
		if err := parent.checkCurrent(); err != nil {
			return nil, err
		}
		if parent.root != root {
			return nil, errors.New("child must inherit workspace")
		}
	}
	if root == nil {
		return nil, errors.New("missing workspace")
	}
	if _, err := root.Stat("."); err != nil {
		return nil, errors.New("bindProfile: closed root handle")
	}
	tools, err := loadNamedProfile(name)
	if err != nil {
		return nil, err
	}
	if parent != nil {
		tools, err = narrowProfile(parent.tools, tools)
		if err != nil {
			return nil, err
		}
	}
	g := &profileGrant{name: name, tools: tools, root: root, parent: parent}
	if err := g.checkCurrent(); err != nil {
		return nil, err
	}
	return g, nil
}
