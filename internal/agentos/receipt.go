// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/qiangli/bash/syntax"
)

// A checked script that ends in silence leaves its reader to look at every
// input and output again, which is the work its checks were written to save.
// So a script file whose checks were made and passed ends with one line
// that names them, and with them every check of the file that was not made. It
// goes by what ran, not by what the text says. The line says nothing of the exit
// status, which this code does not know.

// passedChecks collects the @require and @ensure checks of this process.
type passedChecks struct {
	mu       sync.Mutex
	names    []string
	declared []declaredCheck // the check lines of the script file
	passed   map[string]bool
	made     map[string]bool // by checkKey: false if it was given up once
	jobs     map[*checkedJob]bool
	open     int // reached, and not decided yet
	failed   bool
}

type declaredCheck struct {
	key, name string
	line      uint
}

func (p *passedChecks) ranSnapshot(rec *ranRecord) {
	p.mu.Lock()
	defer p.mu.Unlock()
	rec.Passed, rec.Missed = nil, nil
	rec.CheckFailed = p.failed
	rec.Background = len(p.jobs) > 0
	for _, c := range p.declared {
		if !p.made[c.key] {
			rec.Missed = append(rec.Missed, c.line)
		}
		if p.passed[c.key] {
			rec.Passed = append(rec.Passed, c.line)
		}
	}
}

var scriptChecks passedChecks

type ranChecksKey struct{}

func checksFor(ctx context.Context) *passedChecks {
	if p, ok := ctx.Value(ranChecksKey{}).(*passedChecks); ok {
		return p
	}
	return &scriptChecks
}

// checkKey tells one decorator from all others that stand in files.
func checkKey(file string, d *syntax.BashPPDecorator) string {
	return file + checkPlace(d)
}

func checkPlace(d *syntax.BashPPDecorator) string {
	return fmt.Sprintf(":%d:%d %s %s", d.Pos().Line(), d.Pos().Col(), d.Name.Value, checkText(d))
}

func isCheck(d *syntax.BashPPDecorator) bool {
	return d.Name.Value == "ensure" || d.Name.Value == "require"
}

func checkText(d *syntax.BashPPDecorator) string {
	var b strings.Builder
	if d.Check != nil {
		syntax.NewPrinter(syntax.SingleLine(true)).Print(&b, d.Check)
		return strings.TrimSuffix(strings.TrimPrefix(b.String(), "("), ")")
	}
	for i, arg := range d.Args {
		if i > 0 {
			b.WriteString("; ")
		}
		var word strings.Builder
		syntax.NewPrinter().Print(&word, arg)
		text := word.String()
		if n := len(text); n > 1 && text[0] == text[n-1] && strings.ContainsAny(text[:1], `'"`) {
			text = text[1 : n-1]
		}
		b.WriteString(text)
	}
	return b.String()
}

// declare notes the check lines of the script file before it runs.
func (p *passedChecks) declare(file string, f *syntax.File) {
	p.mu.Lock()
	defer p.mu.Unlock()
	syntax.Walk(f, func(n syntax.Node) bool {
		d, ok := n.(*syntax.BashPPDecorator)
		if ok && isCheck(d) {
			p.declared = append(p.declared, declaredCheck{checkKey(file, d), fmt.Sprintf("%s, line %d", shownCheck(checkText(d)), d.Pos().Line()), d.Pos().Line()})
		}
		return true
	})
}

func (p *passedChecks) passAt(file string, d *syntax.BashPPDecorator, checks []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if d != nil && !d.Evaluated {
		if p.passed == nil {
			p.passed = make(map[string]bool)
		}
		p.passed[checkKey(file, d)] = true
	}
	for _, c := range checks {
		if !slices.Contains(p.names, c) {
			p.names = append(p.names, c)
		}
	}
}

// begin says that a decorator was reached; the returned function that its check
// was made, or given up because the command failed.
func (p *passedChecks) begin(ctx context.Context, file string, d *syntax.BashPPDecorator) (end func(made bool)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.open++
	return func(made bool) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.open--
		if d == nil || d.Evaluated {
			return // it stands in no file
		}
		key := checkKey(file, d)
		if p.made == nil {
			p.made = map[string]bool{}
		}
		before, again := p.made[key]
		p.made[key] = made && (before || !again)
		job, _ := ctx.Value(checkedJobKey{}).(*checkedJob)
		for ; job != nil; job = job.parent {
			delete(job.once, strings.TrimPrefix(key, file))
		}
	}
}

// undecided reports whether a check may be missing: what it belongs to still runs
// in the background when the script ends.
func (p *passedChecks) undecided() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.open > 0 {
		return true
	}
	for job := range p.jobs {
		if job.more || len(job.once) > 0 {
			return true
		}
	}
	return false
}

// checkedJob is a background job that may make checks.
//
// What a job calls is read from its text. That a check is outstanding is said
// only of what the text shows; of every other job that still runs, the closing
// line says no more than that it does.
type checkedJob struct {
	parent *checkedJob
	once   map[string]bool // decorators that come up once in it, and did not yet
	more   bool            // others, in a loop or a function: nobody can count them
}

type checkedJobKey struct{}

// background counts a job from before its start, so that a script that ends
// first does not pass over the checks in it.
func (p *passedChecks) background(ctx context.Context, stmt *syntax.Stmt, function func(string) (syntax.Node, []*syntax.BashPPDecorator)) (context.Context, func()) {
	parent, _ := ctx.Value(checkedJobKey{}).(*checkedJob)
	job := &checkedJob{parent: parent, once: map[string]bool{}}
	called := map[string]bool{}
	var read func(n syntax.Node, once bool)
	read = func(top syntax.Node, once bool) {
		syntax.Walk(top, func(n syntax.Node) bool {
			switch n := n.(type) {
			case *syntax.WhileClause, *syntax.ForClause, *syntax.FuncDecl, *syntax.BashPPFuncDecl:
				if once {
					read(n, false)
					return false
				}
			case *syntax.BashPPDecorator:
				if isCheck(n) && once {
					job.once[checkPlace(n)] = true
				} else if isCheck(n) {
					job.more = true
				}
			case *syntax.CallExpr:
				if len(n.Args) == 0 {
					break
				}
				name, static := plainWord(n.Args[0])
				if !static {
					break
				}
				if called[name] {
					break
				}
				called[name] = true
				if body, decorators := function(name); body != nil {
					job.more = job.more || slices.ContainsFunc(decorators, isCheck)
					read(body, false)
				}
			}
			return true
		})
	}
	read(stmt, true)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.jobs == nil {
		p.jobs = map[*checkedJob]bool{}
	}
	p.jobs[job] = true
	return context.WithValue(ctx, checkedJobKey{}, job), func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		delete(p.jobs, job)
	}
}

// jobsRun reports whether a background job still runs.
func (p *passedChecks) jobsRun() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.jobs) > 0
}

// fail bars the receipt for good: a script may go on after a failed check, and
// nobody can tell from here whether a later pass makes up for it.
func (p *passedChecks) fail() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.failed = true
}

// receipt is the line for a script that was refused nothing, or "" when there
// is nothing to say.
func (p *passedChecks) receipt() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var said []string
	if !p.failed && len(p.names) > 0 {
		var names []string
		for _, n := range p.names {
			names = append(names, shownCheck(n))
		}
		said = append(said, "checks passed ("+firstOf(names, 6)+")")
	}
	var missed []string
	for _, c := range p.declared {
		if !p.made[c.key] {
			missed = append(missed, c.name)
		}
	}
	if len(missed) > 0 {
		said = append(said, "checks NOT made ("+strings.Join(missed, "; ")+")")
	}
	if len(said) == 0 {
		return ""
	}
	if len(p.jobs) > 0 {
		said = append(said, "a background job still runs, and whether it holds is not known")
	}
	if !p.failed {
		said = append(said, "no limit refused a step")
	}
	return "bashy: " + strings.Join(said, "; ") + "\n"
}

// shownCheck shows a check as it was made, cut where it is long.
func shownCheck(n string) string {
	if strings.ContainsAny(n, "\n\r\t") {
		n = strconv.Quote(n)
	}
	if r := []rune(n); len(r) > 60 {
		n = string(r[:57]) + "..."
	}
	return n
}

func firstOf(names []string, show int) string {
	more := ""
	if n := len(names) - show; n > 0 {
		names, more = names[:show], fmt.Sprintf(" and %d more", n)
	}
	return strings.Join(names, "; ") + more
}

// ScriptReceipt writes the receipt of a finished script file. A command line
// (-c), a script read from standard input and a prompt have none.
func ScriptReceipt(w io.Writer) {
	if !flag.Parsed() || flagGiven("c") || flagOn("s") || flag.NArg() == 0 || os.Getenv("BASHY_RECEIPT") == "off" {
		return
	}
	if scriptLimitStops.n.Load() == 0 {
		if text := scriptChecks.receipt() + writesOnlyReceipt(); text != "" {
			io.WriteString(w, "\n"+text) // the script may have left a line open
		}
	}
}

func printBashSharpHelp(w io.Writer) {
	fmt.Fprint(w, `Bash# is bash plus lines that start with @, written directly above a function or a command.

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
@require(CHECK)  CHECK must succeed before the function; else it does not run, exit 3.
@ensure(CHECK)   CHECK must succeed after it; else exit 3. CHECK is any command
    or function, as you would write it on a line: @require(test -s in && ready). Above a command they hold the whole line below, with its && and
    ||, and a failure of either ends the script there. As the last lines of the
    file or of a block, checks are made at that place. The script ends with a
    line that names the checks that passed and those that were not made.
@claim("path:$PWD", wait: "5m")  Hold this claim while it runs: of all agents on
    this machine that claim the same name, one at a time. Without its turn it does
    not run, exit 9. Checks below it are made before the claim is given back.

To let the whole script wait its turn, one comment line at its top:

  # One at a time: path:$PWD              (or: path:$PWD, wait 10m)

Of all agents on this machine that name the same, one runs at a time, from the
first line to the last check. Without its turn nothing runs, exit 9.

A limit for the whole script, also a plain bash one, is one comment line at its top:

  # Writes only: report.txt, out          (files and folders, or: nothing)
  # Writes only: report.txt, .git         (.git: it also makes a git commit)

It is compared with the script before anything runs, holds for every step and for
the shell scripts that it starts, and ends in exit 126 if something was refused.
Temporary files from mktemp are allowed. Programs that are not bashy's own and may
write (python, make) are refused. To set it from outside:

  bashy --writes-only report.txt FILE

Inside a @guard, run another shell script with ". FILE", so that the limit covers it.

  bashy --bashsharp FILE        run a script (a .bsh file needs no option)
  bashy inspect ran FILE [--json]   report the local run of this exact script text
  bashy skill add --ran SKILL       require exit 0 and all declared checks made
  BASHY_RECEIPT=off                 skip recording local runs
  bashy inspect decorators      all of them: @retry, @timeout, @contain, @confirm, ...
`)
}
