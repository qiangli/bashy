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
	pass      = "PASS"      // passes with bashy git, as with real git
	fail      = "FAIL"      // passes with real git only
	refused   = "REFUSED"   // fails, and bashy git said it does not serve the call
	afterward = "AFTER"     // fails after a refusal earlier in the same script
	noResult  = "NO-RESULT" // the script ended before this test
	skip      = "SKIP"      // no verdict: skipped, or real git fails it too
)

type tapTest struct{ num, name, state string }

type result struct{ script, num, name, state, why string }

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

// parseLog reads the verbose log: which test saw which refusal, and how often
// bashy git was called at all.
func parseLog(r io.Reader) (refusals map[string]string, calls int, err error) {
	refusals = map[string]string{}
	num := "0" // before the first test: the script's own set-up
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 16<<20)
	for sc.Scan() {
		line := sc.Text()
		if m := header.FindStringSubmatch(line); m != nil && m[1] != "" {
			num = m[1]
		} else if strings.HasPrefix(line, "### bashy-git call") {
			calls++
		} else if why, ok := strings.CutPrefix(line, "### bashy-git refused: "); ok && refusals[num] == "" {
			refusals[num] = why
		}
	}
	return refusals, calls, sc.Err()
}

// judge compares one script. The control names the tests; it is the list.
func judge(script string, control, bashy []tapTest, refusals map[string]string) []result {
	got := map[string]tapTest{}
	for _, t := range bashy {
		got[t.num+" "+t.name] = t
	}
	earlier := refusals["0"]
	var out []result
	for _, c := range control {
		r := result{script: script, num: c.num, name: c.name}
		b, ran := got[c.num+" "+c.name]
		why := refusals[c.num]
		switch {
		case c.state != pass:
			r.state, r.why = skip, "no pass with real git here"
		case !ran:
			r.state, r.why = noResult, earlier
		case b.state != fail:
			r.state = b.state
		case why != "":
			r.state, r.why = refused, why
		case earlier != "":
			r.state, r.why = afterward, earlier
		default:
			r.state = fail
		}
		if earlier == "" {
			earlier = why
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
		refusals, calls, err := parseLog(log)
		log.Close()
		if err != nil {
			return err
		}
		if calls == 0 {
			problems = append(problems, fmt.Errorf("%s: never called bashy git", script))
			continue
		}
		all = append(all, judge(script, control, bashy, refusals)...)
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
	for _, k := range []string{pass, refused, afterward, fail, noResult, skip} {
		fmt.Fprintf(&sum, "%-9s %d\n", k, total[k])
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
