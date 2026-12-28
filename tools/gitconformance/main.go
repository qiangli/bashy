// Command gitconformance reads the logs of run.sh and writes one line per
// test of git's own suite: what `bashy git` did with it.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Outcomes of one test.
const (
	pass        = "PASS"            // passes with bashy git, as with real git
	passRefused = "PASS-REFUSED"    // passes, but bashy git refused a call in it: no proof
	silent      = "SILENT"          // the last bashy call said "done" (exit 0), then the test failed
	failed      = "ERROR"           // the last bashy call ended in an error that is not a refusal
	fail        = "FAIL"            // fails, and the log does not show how
	refused     = "REFUSED"         // fails, and bashy git said it does not serve the call
	refusedDirt = "REFUSED-CHANGED" // refused, but files changed during the call
	afterSilent = "AFTER-SILENT"    // as SILENT, but a call earlier in the script was refused
	afterward   = "AFTER"           // any other failure after an earlier refusal
	noResult    = "NO-RESULT"       // the script ended before this test
	skip        = "SKIP"            // no verdict: skipped, or real git fails it too
)

type tapTest struct{ num, name, state string }

type result struct{ script, num, name, state, why string }

// seen is what the log shows about one test.
type seen struct {
	refusal, changed string // first refusal, and a file that changed during it
	call, exit       string // the last bashy git call that ended, and its exit code
	step             string // the shell command the test stopped at
	open             []string
}

// scriptLog is what the log shows about one script.
type scriptLog struct {
	tests map[string]*seen
	calls int
	other string // a git that is not the one under test
}

func (l *scriptLog) refusal(num string) string {
	if t := l.tests[num]; t != nil {
		return t.refusal
	}
	return ""
}

// silent reports whether bashy git said "done" just before the test failed.
// Exit 1 of a diff is an answer, not an error.
func (t *seen) silent() bool {
	return t.exit == "0" || t.exit == "1" && strings.HasPrefix(t.call, "diff")
}

func (t *seen) String() string {
	return fmt.Sprintf("git %s => %s; then: %s", t.call, t.exit, t.step)
}

var (
	tapLine = regexp.MustCompile(`^(ok|not ok) (\d+)(?: - )?(.*)$`)
	header  = regexp.MustCompile(`^(?:expecting success of|checking known breakage of|checking prerequisite:|skipping test:?) ?(?:\d+\.(\d+) )?`)
)

// parseTAP reads the plain output of one script.
func parseTAP(r io.Reader) (tests []tapTest, complete bool, err error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 16<<20)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "1..") {
			complete = true
			continue
		}
		m := tapLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		t := tapTest{num: m[2], name: m[3], state: pass}
		if m[1] == "not ok" {
			t.state = fail
		}
		if i := strings.LastIndex(t.name, " # "); i >= 0 {
			word := strings.ToLower(t.name[i+3:])
			if strings.HasPrefix(word, "skip") || strings.HasPrefix(word, "todo") {
				t.name, t.state = t.name[:i], skip
			}
		}
		tests = append(tests, t)
	}
	return tests, complete, sc.Err()
}

// parseLog reads the verbose log, which run.sh writes with the shell's trace.
func parseLog(r io.Reader) (*scriptLog, error) {
	l := &scriptLog{tests: map[string]*seen{}}
	cur := &seen{} // before the first test: the script's own set-up
	l.tests["0"] = cur
	step := ""
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 64<<20)
	for sc.Scan() {
		line := sc.Text()
		if m := header.FindStringSubmatch(line); m != nil && m[1] != "" {
			cur, step = &seen{}, ""
			l.tests[m[1]] = cur
		} else if call, ok := strings.CutPrefix(line, "### bashy-git call"); ok {
			l.calls++
			cur.open = append(cur.open, strings.TrimPrefix(call, ": "))
		} else if why, ok := strings.CutPrefix(line, "### bashy-git refused: "); ok {
			if cur.refusal == "" {
				cur.refusal = why
			}
		} else if path, ok := strings.CutPrefix(line, "### bashy-git refused but changed: "); ok {
			if cur.changed == "" {
				cur.changed = path
			}
		} else if code, ok := strings.CutPrefix(line, "### bashy-git exit: "); ok {
			// A call can start another one; the inner one ends first.
			if n := len(cur.open); n > 0 {
				cur.call, cur.exit = cur.open[n-1], code
				cur.open = cur.open[:n-1]
			}
		} else if path, ok := strings.CutPrefix(line, "### other git reached: "); ok {
			if l.other == "" {
				l.other = path
			}
		} else if strings.HasPrefix(line, "+ ") {
			step = strings.TrimPrefix(line, "+ ")
		} else if strings.HasPrefix(line, "error: last command exited with") && cur.step == "" {
			cur.step = step
		}
	}
	return l, sc.Err()
}

// judge compares one script. The control names the tests; it is the list.
func judge(script string, control, bashy []tapTest, l *scriptLog) []result {
	got := map[string]tapTest{}
	for _, t := range bashy {
		got[t.num+" "+t.name] = t
	}
	earlier := l.refusal("0")
	var out []result
	for _, c := range control {
		r := result{script: script, num: c.num, name: c.name}
		b, ran := got[c.num+" "+c.name]
		t := l.tests[c.num]
		if t == nil {
			t = &seen{}
		}
		switch {
		case c.state != pass:
			r.state, r.why = skip, "no pass with real git here"
		case !ran:
			r.state, r.why = noResult, earlier
		case t.changed != "":
			r.state, r.why = refusedDirt, t.changed+"; "+t.refusal
		case b.state == pass && t.refusal != "":
			r.state, r.why = passRefused, t.refusal
		case b.state != fail:
			r.state = b.state
		case t.refusal != "":
			r.state, r.why = refused, t.refusal
		case earlier != "" && t.exit != "" && t.silent():
			r.state, r.why = afterSilent, t.String()+"; earlier: "+earlier
		case earlier != "":
			r.state, r.why = afterward, earlier
		case t.exit == "":
			r.state = fail
		case t.silent():
			r.state, r.why = silent, t.String()
		default:
			r.state, r.why = failed, t.String()
		}
		if earlier == "" {
			earlier = t.refusal
		}
		out = append(out, r)
	}
	return out
}

func readSide(dir, script string) ([]tapTest, bool, error) {
	f, err := os.Open(filepath.Join(dir, "tap", script))
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	return parseTAP(f)
}

// report writes results.txt and summary.txt. A run that proves nothing is an
// error: no control result, or a script that never reached bashy git.
func report(dir string, out io.Writer) error {
	list, err := os.ReadFile(filepath.Join(dir, "scripts.txt"))
	if err != nil {
		return err
	}
	var all []result
	var problems []error
	for _, script := range strings.Fields(string(list)) {
		control, complete, err := readSide(filepath.Join(dir, "control"), script)
		if err != nil {
			return err
		}
		if !complete {
			problems = append(problems, fmt.Errorf("%s: the control did not finish; see control/tap/%s.err", script, script))
			continue
		}
		if len(control) == 0 {
			continue // the whole script is skipped here, also with real git
		}
		bashy, _, err := readSide(filepath.Join(dir, "bashy"), script)
		if err != nil {
			return err
		}
		log, err := os.Open(filepath.Join(dir, "bashy", "test-results", strings.TrimSuffix(script, ".sh")+".out"))
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: no log of the bashy run: %w", script, err))
			continue
		}
		seenLog, err := parseLog(log)
		log.Close()
		if err != nil {
			return err
		}
		if seenLog.other != "" {
			problems = append(problems, fmt.Errorf("%s: reached another git: %s", script, seenLog.other))
			continue
		}
		if seenLog.calls == 0 {
			problems = append(problems, fmt.Errorf("%s: never called bashy git", script))
			continue
		}
		if len(bashy) == 0 && seenLog.refusal("0") == "" {
			problems = append(problems, fmt.Errorf("%s: produced no TAP result and no setup refusal", script))
			continue
		}
		all = append(all, judge(script, control, bashy, seenLog)...)
	}

	total := map[string]int{}
	var lines strings.Builder
	for _, r := range all {
		total[r.state]++
		fmt.Fprintf(&lines, "%s | %s | %s | %s | %s\n", r.state, r.script, r.num, r.name, r.why)
	}
	if err := os.WriteFile(filepath.Join(dir, "results.txt"), []byte(lines.String()), 0o644); err != nil {
		return err
	}
	var sum strings.Builder
	for _, k := range []string{pass, passRefused, silent, failed, fail, refused, refusedDirt, afterSilent, afterward, noResult, skip} {
		fmt.Fprintf(&sum, "%-15s %d\n", k, total[k])
	}
	if err := os.WriteFile(filepath.Join(dir, "summary.txt"), []byte(sum.String()), 0o644); err != nil {
		return err
	}
	fmt.Fprint(out, sum.String())
	if len(all)-total[skip] == 0 {
		problems = append(problems, errors.New("no test passed with real git; the run proves nothing"))
	}
	sort.Slice(problems, func(i, j int) bool { return problems[i].Error() < problems[j].Error() })
	return errors.Join(problems...)
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: gitconformance DIR (the --out directory of run.sh)")
		os.Exit(2)
	}
	if err := report(os.Args[1], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "gitconformance:", err)
		os.Exit(1)
	}
}
