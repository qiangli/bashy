package agentos

import (
	"github.com/qiangli/bash/interp"
	"github.com/qiangli/yoke/pkg/atlas"
	"github.com/qiangli/yoke/pkg/src"
)

// The util/tool axis (docs/commands-utils-tools.md, Sprint 746). A util is
// built in and is never offered as a service; a tool is everything else
// registered with bashy, the same word as in "tool as a service".
const (
	kindUtil = "util"
	kindTool = "tool"
)

// commandKind derives a command's kind from the invariant class, so there is
// no second list to keep in step: every shell builtin is a util (bashy's own,
// such as awd, included), and so is every core-class name except a GNU
// coreutils name POSIX does not require, which is an optional tool that stays
// linked. Everything else (skill, external, registered) is a tool.
func commandKind(name, class, origin string, posix bool) string {
	if interp.IsBuiltin(name) {
		return kindUtil
	}
	if class == string(src.ClassCore) && !(origin == atlas.OriginGNU && !posix) {
		return kindUtil
	}
	return kindTool
}
