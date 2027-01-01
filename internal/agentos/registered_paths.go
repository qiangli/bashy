package agentos

import (
	"runtime"
	"strings"

	"github.com/qiangli/bash/pathconv"
	"github.com/qiangli/yoke/pkg/fleet"
)

// registeredWindows is a variable so that tests can read records as Windows does.
var registeredWindows = runtime.GOOS == "windows"

// hostRegisteredMode returns r with the paths bashy itself opens or starts in
// the host's spelling. A script records them as its shell spells them
// (/c/Users/...), which Windows cannot open. The record on disk is not changed,
// and the script path keeps "/" (see slashScriptPath).
func hostRegisteredMode(r fleet.Command, windows bool) fleet.Command {
	if !windows {
		return r
	}
	host := func(p string) string {
		if !strings.HasPrefix(p, "/") {
			return p
		}
		return strings.ReplaceAll(pathconv.ToOSMode("", p, true), `\`, "/")
	}
	r.Cwd = host(r.Cwd)
	if len(r.Exec) == 0 {
		return r
	}
	r.Exec = append([]string(nil), r.Exec...)
	r.Exec[0] = host(r.Exec[0])
	if i := registeredScriptIndex(r.Exec); i >= 0 {
		r.Exec[i] = host(r.Exec[i])
	}
	return r
}
