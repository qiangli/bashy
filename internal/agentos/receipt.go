// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
)

// A checked script that ends in silence leaves its reader to look at every
// input and output again, which is the work its checks were written to save.
// So a script file whose @ensure checks all passed ends with one line that
// names them. The line says nothing of the exit status, which this code does
// not know.

// passedChecks collects the @ensure checks of this process.
type passedChecks struct {
	mu     sync.Mutex
	names  []string
	failed bool
}

var scriptChecks passedChecks

func (p *passedChecks) pass(checks []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range checks {
		if !slices.Contains(p.names, c) {
			p.names = append(p.names, c)
		}
	}
}

// fail bars the receipt for good: a script may go on after a failed check, and
// nobody can tell from here whether a later pass makes up for it.
func (p *passedChecks) fail() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.failed = true
}

// receipt is the line for a script that was refused nothing, or "" when there
// is nothing to vouch for.
func (p *passedChecks) receipt() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.failed || len(p.names) == 0 {
		return ""
	}
	const show = 6
	var names []string
	for _, n := range p.names[:min(show, len(p.names))] {
		n = strings.Join(strings.Fields(n), " ")
		if r := []rune(n); len(r) > 60 {
			n = string(r[:57]) + "..."
		}
		names = append(names, n)
	}
	more := ""
	if n := len(p.names) - show; n > 0 {
		more = fmt.Sprintf(" and %d more", n)
	}
	return fmt.Sprintf("bashy: all checks passed (%s%s); no limit refused a step\n", strings.Join(names, "; "), more)
}

// ScriptReceipt writes the receipt of a finished script file. A command line
// (-c), a script read from standard input and a prompt have none.
func ScriptReceipt(w io.Writer) {
	if !flag.Parsed() || flagGiven("c") || flagOn("s") || flag.NArg() == 0 || os.Getenv("BASHY_RECEIPT") == "off" {
		return
	}
	if scriptLimitStops.n.Load() == 0 {
		io.WriteString(w, scriptChecks.receipt())
	}
}

func printBashSharpHelp(w io.Writer) {
	fmt.Fprint(w, `Bash# is bash plus lines that start with @, written directly above a function.

  before=$(cat records/* | cksum)
  kept()  { [ "$(cat records/* | cksum)" = "$before" ]; }
  whole() { [ "$(wc -l < report.txt)" -eq 4 ]; }

  @guard(effects: "read,write")
  @ensure("kept")
  @ensure("whole")
  report() {
    . tools/report.sh > report.txt
  }
  report

@guard(effects: "LIST")  The function, and what it starts, may do no more than LIST.
    read, write (make or change files), destroy (remove files), net, exec (start
    a program bashy does not know). What needs more is refused before it runs,
    and the script ends with exit 126, NOT COMPLETE.
@require("CHECK")  CHECK must succeed before the function; else it does not run, exit 3.
@ensure("CHECK")   CHECK must succeed after it; else exit 3. CHECK is any command
    or function. When all checks passed, the script ends with a line that names them.

Inside a limit, run another shell script with ". FILE", so that the limit covers it.

  bashy --bashsharp FILE        run a script (a .bsh file needs no option)
  bashy inspect decorators      all of them: @retry, @timeout, @contain, @confirm, ...
`)
}
