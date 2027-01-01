package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/agentpool"
	"github.com/qiangli/yoke/pkg/dispatch"
	"github.com/qiangli/yoke/pkg/team"
)

// The dhnt sentences are the fixed commands an agent of any vendor is taught
// to say (official list: sentences.md in github.com/dhnt/dhnt). This gate runs
// the pinned copy in testdata: a sentence that bashy refuses fails the build,
// so the list cannot teach a command that does not work.
//
// Two strengths of proof, named per sentence:
//
//	run   the sentence is executed in a throwaway home and must exit as stated.
//	form  the sentence is parsed by its command with --help appended: the verb
//	      path and every flag exist, but nothing is executed. Used where a
//	      real run needs a network, a second agent or a person; "why" says
//	      which. A wrong flag must still be refused, or the check proves nothing.
const dhntSentencesPinnedVersion = "0.12"

type sentenceFixture struct {
	mode    string            // run | form
	why     string            // form only: what a real run would need
	slots   map[string]string // SLOT text -> value; "@ID" takes the value captured from sentence ID
	exit    int               // expected exit status (run)
	want    string            // text the reply must contain (run)
	capture string            // regexp with one group, applied to stdout, kept for later "@ID" slots
	pre     [][]string        // bashy argv run first; "@ID" replaced the same way
	after   []sentenceCheck   // run after the sentence, to prove what its reply promises
}

// sentenceCheck is one fixture step after a sentence. "@ID" in argv is
// replaced as in slots; agent, when set, is the stand-in agent it runs as.
type sentenceCheck struct {
	seatAssistant string // setup only, without a terminal or a live agent
	argv          []string
	agent         string
	exit          int
	match         string // regexp the combined reply must match
}

var dhntSentenceFixtures = map[string]sentenceFixture{
	"A1": {mode: "run", want: `"schema_version":"bashy-context-v1"`},
	"A2": {mode: "run"},
	"A3": {mode: "run", slots: map[string]string{"TASK WORDS": "install bashy"}},
	"A4": {mode: "run"},
	"A5": {mode: "run"},
	"A6": {mode: "run", exit: 1, want: `eval "$(bashy instance open claude:opus5.5)"`},

	"A7":  {mode: "run", want: `"parts"`},
	"A8":  {mode: "run", want: "bashy-wakeup-v1"},
	"A9":  {mode: "form", why: "connecting the tools found changes their settings and needs the person's confirmation"},
	"A10": {mode: "run", want: `"this_host"`},

	"F1": {mode: "run", slots: map[string]string{"PAGE": "gate-page"}},
	"F2": {mode: "run", slots: map[string]string{"COMMAND": "todo"}},
	"F3": {mode: "run"},
	"F4": {mode: "run", slots: map[string]string{"NAME": "todo"}},
	"F5": {mode: "run", slots: map[string]string{"NAME": "claude"}},
	"F6": {mode: "run"},
	"F7": {mode: "run", slots: map[string]string{"FILE": "doc.html"}},
	"F8": {mode: "form", why: "the default pages come with the release source, fetched over the network"},

	"D1": {mode: "run", slots: map[string]string{"COMMAND": "rm -f doc.html"}, want: "rm -f doc.html"},
	"D3": {mode: "run"},
	"D4": {mode: "run"},
	"D5": {mode: "run"},

	"W1": {mode: "run", slots: map[string]string{"TITLE": "a task", "PROBLEM, EXPECTED, CHECK": "what, expected, check"}, capture: `added ([0-9a-f]+)`},
	"W2": {mode: "run"},
	"W3": {mode: "form", why: "a claim needs a registered agent and a story in a started sprint", slots: map[string]string{"STORY": "abc123", "AGENT": "claude"}},
	"W4": {mode: "form", why: "a submit needs a claimed story", slots: map[string]string{"STORY": "abc123", "AGENT": "claude", "EVIDENCE": "tests pass"}},
	"W5": {mode: "run", slots: map[string]string{"SPRINT": "1", "TEXT": "a line"}},
	"W6": {mode: "run", slots: map[string]string{"ID": "@W1"}},

	"T1":  {mode: "run", slots: map[string]string{"TEXT": "hello all"}},
	"T2":  {mode: "run", slots: map[string]string{"AGENT": "claude", "TEXT": "hello one"}},
	"T3":  {mode: "run", slots: map[string]string{"CAPABILITY": "coding"}},
	"T4":  {mode: "form", why: "a real run launches another agent", slots: map[string]string{"AGENT": "claude", "INSTRUCTION": "summarize the readme"}},
	"T5":  {mode: "run", slots: map[string]string{"WHAT IS DONE": "half done", "NEXT STEP": "finish it"}},
	"T6":  {mode: "form", why: "a real answer needs a contact on another machine", slots: map[string]string{"NAME": "bob"}},
	"T7":  {mode: "form", why: "a real send needs a contact on another machine", slots: map[string]string{"NAME": "bob", "TEXT": "hi"}},
	"T8":  {mode: "run"},
	"T9":  {mode: "form", why: "a real run launches a panel of agents", slots: map[string]string{"TOPIC": "naming", "QUESTION": "which name"}},
	"T10": {mode: "form", why: "a real exchange needs a second running agent; the two-fake-agent exchange is TestHelloTwoFakeAgentsExchangeAndRecordContacts", slots: map[string]string{"NAME": "codex"}},
	"T11": {mode: "form", why: "a real answer needs a hello waiting on the board from a second agent", slots: map[string]string{}},
	"T12": {mode: "form", why: "a real introduction needs a second agent to receive it and a third to be about; the three-fake-agent flow is TestIntroduceSameOwnerAcceptRecordsUsableReference", slots: map[string]string{"TO": "claude", "ABOUT": "agy"}},
	"T13": {mode: "form", why: "a real acceptance needs an introduction waiting on the board from a second agent", slots: map[string]string{}},

	"P1": {mode: "run", slots: map[string]string{"QUESTION": "Ship it?"}, capture: `(?m)^([0-9a-f]{16,})$`},
	"P2": {mode: "form", why: "a real run waits for a person to type a value", slots: map[string]string{"WHAT IS NEEDED": "an access token", "NAME": "TOKEN"}},
	"P3": {mode: "run", slots: map[string]string{"QUESTION": "Which rule?", "A:LABEL": "a:Strict", "B:LABEL": "b:Loose", "A": "a"}},
	"P4": {mode: "run", slots: map[string]string{"QUESTION": "Spend five dollars?"}},
	"P5": {mode: "form", why: "the answer comes from a person or the agent they delegated", slots: map[string]string{"ID": "@P1"}},
	"P6": {mode: "run", slots: map[string]string{"STATUS": "the build is green"}},
	// P7 lands at the person, and even the agent holding the person's
	// assistant seat, told to allow it on the person's words, is refused for
	// its risk tag; the request stays pending. The seat is assigned first:
	// since story 84c9cc33 an agent outside the seat is refused before the
	// risk rule is reached (yoke 2363140f), so P7 would not test the risk rule.
	"P7": {mode: "run", slots: map[string]string{"QUESTION": "Hand sprint 7 off unattended?"}, capture: `(?m)^([0-9a-f]{16,})$`,
		after: []sentenceCheck{
			{argv: []string{"approve", "show", "@P7"}, match: `(?m)^link:\s+owner\b`},
			{seatAssistant: "gate-assistant"},
			{argv: []string{"approve", "allow", "@P7", "--option", "yes", "--on-instruction", "yes, hand it off unattended"}, agent: "gate-assistant", exit: 1,
				match: `carries risk security, which only \S+ can allow, even on instruction`},
			{argv: []string{"approve", "show", "@P7"}, match: `(?m)^state:\s+pending\b`},
		}},

	"B1": {mode: "run", want: `"schema":"bashy-self-heal-v1"`},
	"B2": {mode: "form", why: "a real fix fetches the release source over the network"},
	"B3": {mode: "run"},
	"B4": {mode: "run"},
	"B5": {mode: "run", want: `"schema_version":"bashy-self-update-v1"`},
	"B6": {mode: "run", slots: map[string]string{"THE ERROR TEXT": "command not found"}},

	"B7": {mode: "form", why: "a real update downloads a release and replaces the program files"},

	"G1": {mode: "run", slots: map[string]string{"NAME": "gatehello", "SCRIPT": "echo hello"}},
	"G2": {mode: "run"},
	"G3": {mode: "run"},
	"G4": {mode: "run", slots: map[string]string{"WISH: FLAG OR COMMAND": "wish: ls --tree", "WHAT I EXPECTED": "a tree view"}},

	"G5": {mode: "run", slots: map[string]string{"NAME": "gatehello"}},

	"S1": {mode: "run", want: `"schema":"dhnt.today/v1"`},
	"S2": {mode: "run", capture: `(?m)^([0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9:.]+Z)$`},
	"S3": {mode: "form", why: "generating a candidate needs a configured shaping agent", slots: map[string]string{"WISH": "Use the heading Morning brief"}},

	"L1": {mode: "run"},
	"L2": {mode: "run"},
	"L3": {mode: "run", slots: map[string]string{"WHAT IS DONE": "all done", "NEXT STEP": "nothing"}},
}

type dhntSentence struct {
	id, text  string
	withdrawn bool
}

var (
	sentenceRowRE  = regexp.MustCompile(`^\| ([A-Z][0-9]+) \|(.*)$`)
	sentenceCodeRE = regexp.MustCompile("`([^`]+)`")
	sentenceSlotRE = regexp.MustCompile(`\b[A-Z][A-Z]+\b`)
)

// readDhntSentences returns the numbered sentences of the pinned list in
// order. A number that appears twice (the short table repeats some) must
// carry the same sentence both times.
func readDhntSentences(t *testing.T, path string) (version string, list []dhntSentence) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read the pinned sentence list: %v; copy sentences.md from the dhnt repository to %s", err, path)
	}
	seen := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "- **Version:**") {
			version = strings.Fields(strings.TrimPrefix(line, "- **Version:**"))[0]
		}
		m := sentenceRowRE.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		s := dhntSentence{id: m[1]}
		if code := sentenceCodeRE.FindStringSubmatch(m[2]); code != nil {
			s.text = code[1]
		} else if strings.Contains(m[2], "withdrawn") {
			s.withdrawn = true
		} else {
			t.Fatalf("sentence %s has no command in backticks and is not marked withdrawn: %s", s.id, line)
		}
		if prev, ok := seen[s.id]; ok {
			if prev != s.text {
				t.Errorf("sentence %s is written two ways in the list:\n  %s\n  %s\nmake both rows the same", s.id, prev, s.text)
			}
			continue
		}
		seen[s.id] = s.text
		list = append(list, s)
	}
	return version, list
}

// splitSentence splits a sentence the way a shell would, for the plain
// quoting the list uses: single quotes, double quotes, no escapes.
func splitSentence(s string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	started := false
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, started = r, true
		case r == ' ':
			if started {
				out = append(out, cur.String())
				cur.Reset()
				started = false
			}
		default:
			cur.WriteRune(r)
			started = true
		}
	}
	if started {
		out = append(out, cur.String())
	}
	return out
}

func fillSlots(text string, slots, captured map[string]string) string {
	keys := make([]string, 0, len(slots))
	for k := range slots {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
	const mark = "\x00"
	vals := []string{}
	for _, k := range keys {
		v := slots[k]
		if strings.HasPrefix(v, "@") {
			v = captured[v[1:]]
		}
		// Park the value behind a marker so a later, shorter slot name cannot
		// match inside a value already filled in.
		text = strings.ReplaceAll(text, k, mark+string(rune('a'+len(vals)))+mark)
		vals = append(vals, v)
	}
	for i, v := range vals {
		text = strings.ReplaceAll(text, mark+string(rune('a'+i))+mark, v)
	}
	return text
}

// The sentence gate has no person at a terminal to authorize a team
// change. Seat the fixture through the package in P7's private store.
func seatSentenceAssistant(t *testing.T, name string) {
	t.Helper()
	dir, err := agentpool.DefaultDir()
	if err != nil {
		t.Fatal(err)
	}
	pool := agentpool.Pool{
		Dir:     dir,
		Agents:  []dispatch.Agent{{Name: name}},
		Backend: struct{ agentpool.Backend }{}, // binding never starts a worker
	}
	if _, err := pool.Bind(t.Context(), name); err != nil {
		t.Fatal(err)
	}
	if _, err := team.AssignAssistant("owner", name); err != nil {
		t.Fatal(err)
	}
	if got, _ := team.CurrentAssistant(); got != name {
		t.Fatalf("assistant = %q, want %q", got, name)
	}
}

func TestDhntSentencesRun(t *testing.T) {
	if testing.Short() {
		t.Skip("runs about fifty bashy commands")
	}
	version, list := readDhntSentences(t, filepath.Join("testdata", "dhnt-sentences.md"))
	if version != dhntSentencesPinnedVersion {
		t.Fatalf("the pinned list is version %q but this gate was written for %q; review the changed sentences, update the fixtures, then set dhntSentencesPinnedVersion", version, dhntSentencesPinnedVersion)
	}
	if len(list) < 40 {
		t.Fatalf("only %d sentences were read from the pinned list; its table format changed", len(list))
	}

	work := t.TempDir()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	runWithEnvAs := func(env []string, agent string, args ...string) (string, string, int) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, self, args...)
		cmd.Dir = work
		cmd.Env = append(cmd.Env, env...)
		if agent != "" {
			cmd.Env = append(cmd.Env, "BASHY_AGENT="+agent)
		}
		cmd.Env = append(cmd.Env, asBashyMainEnv+"=1", "BASHY_HINTS=off", "BASHY_UPDATE_CHECK=off", "CI=1")
		var out, errb strings.Builder
		cmd.Stdout, cmd.Stderr = &out, &errb
		err := cmd.Run()
		if ctx.Err() != nil {
			t.Fatalf("bashy %v did not finish in two minutes", args)
		}
		if ee, ok := err.(*exec.ExitError); ok {
			return out.String(), errb.String(), ee.ExitCode()
		} else if err != nil {
			t.Fatalf("run bashy %v: %v", args, err)
		}
		return out.String(), errb.String(), 0
	}
	runWithEnv := func(env []string, args ...string) (string, string, int) {
		t.Helper()
		return runWithEnvAs(env, "", args...)
	}
	run := func(args ...string) (string, string, int) {
		return runWithEnv(fixtureEnv(), args...)
	}

	// What the sentences assume: a repository with one commit, one sprint,
	// one kb page and a document to read.
	if err := os.WriteFile(filepath.Join(work, "doc.html"), []byte("<html><body><h1>Title</h1><p>text</p></body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	today, err := filepath.Abs(filepath.Join("..", "..", "bundled", "today", "today.bsh"))
	if err != nil {
		t.Fatalf("resolve the Today starter: %v; rerun go test -run TestDhntSentencesRun ./cmd/bashy from the checkout", err)
	}
	for _, setup := range [][]string{
		{"-c", "git init -q . && git add doc.html && git -c user.name=gate -c user.email=gate@example.test commit -q -m first"},
		{"sprint", "add", "gate sprint"},
		{"kb", "add", "--slug", "gate-page", "--title", "Gate page", "--description", "A page for the sentence gate. WHEN the gate reads one page", "--body", "body text"},
		{"commands", "add", "today", "--set", "exec.0=" + self, "--set", "exec.1=--bashsharp", "--set", "exec.2=" + today,
			"--set", "effects.0=read", "--set", "effects.1=write", "--set", "effects.2=exec", "--set", "effects.3=net"},
	} {
		if out, errb, code := run(setup...); code != 0 {
			t.Fatalf("setup bashy %v: exit %d\n%s%s", setup, code, out, errb)
		}
	}

	captured := map[string]string{}
	used := map[string]bool{}
	for _, s := range list {
		fx, ok := dhntSentenceFixtures[s.id]
		used[s.id] = true
		if s.withdrawn {
			if ok {
				t.Errorf("sentence %s is withdrawn in the list but still has a fixture; remove the fixture", s.id)
			}
			continue
		}
		if !ok {
			t.Errorf("sentence %s (%s) has no fixture, so nothing proves it runs; add one to dhntSentenceFixtures", s.id, s.text)
			continue
		}
		t.Run(s.id+"_"+fx.mode, func(t *testing.T) {
			if s.id == "P7" {
				t.Setenv("BASHY_HOME", t.TempDir())
			}
			for _, word := range sentenceSlotRE.FindAllString(s.text, -1) {
				covered := false
				for k := range fx.slots {
					if strings.Contains(k, word) {
						covered = true
					}
				}
				if !covered {
					t.Fatalf("slot %s of %q has no value in the fixture", word, s.text)
				}
			}
			for k := range fx.slots {
				if !strings.Contains(s.text, k) {
					t.Fatalf("the fixture fills slot %q, which %q does not have; the sentence changed", k, s.text)
				}
			}
			argv := splitSentence(fillSlots(s.text, fx.slots, captured))
			if len(argv) < 2 || argv[0] != "bashy" {
				t.Fatalf("%q is not a bashy command", s.text)
			}
			argv = argv[1:]
			for _, pre := range fx.pre {
				filled := make([]string, len(pre))
				for i, a := range pre {
					if strings.HasPrefix(a, "@") {
						a = captured[a[1:]]
					}
					filled[i] = a
				}
				if out, errb, code := run(filled...); code != 0 {
					t.Fatalf("step before the sentence, bashy %v: exit %d\n%s%s", filled, code, out, errb)
				}
			}
			switch fx.mode {
			case "run":
				run := run
				if s.id == "A6" {
					// Start in a plain shell, even when the gate itself runs
					// under a launcher or a vendor CLI.
					env := []string{
						fixtureShellEnv + "=1",
						"HOME=" + t.TempDir(),
						"PATH=" + os.Getenv("PATH"),
						"BASHY_INSTANCES_DIR=" + t.TempDir(),
					}
					run = func(args ...string) (string, string, int) {
						return runWithEnv(env, args...)
					}
					t.Run("after_open", func(t *testing.T) {
						exports, errb, code := run("instance", "open", "claude:opus5.5")
						fields := strings.Fields(exports)
						if code != 0 || len(fields) != 3 || fields[0] != "export" ||
							!strings.HasPrefix(fields[1], "BASHY_PRINCIPAL=") ||
							!strings.HasPrefix(fields[2], "BASHY_INSTANCE=") {
							t.Fatalf("bashy instance open: exit %d\nstdout: %s\nstderr: %s", code, exports, errb)
						}
						out, errb, code := runWithEnv(append(env, fields[1:]...), argv...)
						want := "instance/" + strings.TrimPrefix(fields[2], "BASHY_INSTANCE=")
						if code != 0 || strings.TrimSpace(out) != want {
							t.Fatalf("bashy agent whoami: exit %d, want identity %q\nstdout: %s\nstderr: %s", code, want, out, errb)
						}
					})
				}
				out, errb, code := run(argv...)
				if code != fx.exit {
					t.Fatalf("bashy %s\nexit %d, want %d\nstdout: %s\nstderr: %s", strings.Join(argv, " "), code, fx.exit, out, errb)
				}
				if fx.want != "" && !strings.Contains(out+errb, fx.want) {
					t.Fatalf("bashy %s\nthe reply lacks %s\nstdout: %s\nstderr: %s", strings.Join(argv, " "), fx.want, out, errb)
				}
				if fx.capture != "" {
					m := regexp.MustCompile(fx.capture).FindStringSubmatch(out)
					if m == nil {
						t.Fatalf("bashy %s printed no value matching %s:\n%s", strings.Join(argv, " "), fx.capture, out)
					}
					captured[s.id] = m[1]
				}
				for _, c := range fx.after {
					if c.seatAssistant != "" {
						seatSentenceAssistant(t, c.seatAssistant)
						continue
					}
					argv := make([]string, len(c.argv))
					for i, a := range c.argv {
						if strings.HasPrefix(a, "@") {
							a = captured[a[1:]]
						}
						argv[i] = a
					}
					out, errb, code := runWithEnvAs(fixtureEnv(), c.agent, argv...)
					if code != c.exit || !regexp.MustCompile(c.match).MatchString(out+errb) {
						t.Fatalf("after %s: bashy %s\nexit %d, want %d, and the reply must match %s\nstdout: %s\nstderr: %s", s.id, strings.Join(argv, " "), code, c.exit, c.match, out, errb)
					}
				}
			case "form":
				if fx.why == "" {
					t.Fatalf("a form-only fixture must say why the sentence is not run")
				}
				if out, errb, code := run(append(append([]string{}, argv...), "--help")...); code != 0 {
					t.Fatalf("bashy %s --help\nexit %d: the command refuses this form\nstdout: %s\nstderr: %s", strings.Join(argv, " "), code, out, errb)
				}
				if _, _, code := run(append(append([]string{}, argv...), "--dhnt-gate-no-such-flag", "--help")...); code == 0 {
					t.Fatalf("bashy %s accepts a flag that does not exist when --help follows, so the form check proves nothing for it; run the sentence instead", strings.Join(argv, " "))
				}
			default:
				t.Fatalf("unknown fixture mode %q", fx.mode)
			}
		})
	}
	for id := range dhntSentenceFixtures {
		if !used[id] {
			t.Errorf("fixture %s names no sentence in the pinned list; remove it or restore the sentence", id)
		}
	}
}

func TestSplitSentence(t *testing.T) {
	got := splitSentence(`bashy todo add "a task" --note 'x y' --set script='echo "$1"' -c ''`)
	want := []string{"bashy", "todo", "add", "a task", "--note", "x y", "--set", `script=echo "$1"`, "-c", ""}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got := fillSlots("add NAME --title QUESTION ID", map[string]string{"NAME": "QUESTION", "QUESTION": "why", "ID": "@P1"}, map[string]string{"P1": "abc"}); got != "add QUESTION --title why abc" {
		t.Fatalf("fillSlots: %q", got)
	}
}

// The commands bashy itself names as the next step when it reports a problem
// (the self heal rows, the update reminder). An agent that learned the list
// must recognise each one, so each must begin a sentence on the list, and
// each must really be in the source that prints it.
var dhntNextStepsBashyPrints = []struct{ command, source string }{
	{"bashy self heal fix", "../../bundled/self-heal/self-heal.bsh"},
	{"bashy self update", "../../internal/agentos/self_update.go"},
	{"bashy self update --check", "../../bundled/self-heal/self-heal.bsh"},
	{"bashy outpost check", "../../bundled/self-heal/self-heal.bsh"},
	{"bashy commands rm", "../../bundled/self-heal/self-heal.bsh"},
	{"bashy kb show", "../../bundled/self-heal/self-heal.bsh"},
}

func TestBashyNextStepsAreDhntSentences(t *testing.T) {
	_, list := readDhntSentences(t, filepath.Join("testdata", "dhnt-sentences.md"))
	for _, step := range dhntNextStepsBashyPrints {
		data, err := os.ReadFile(step.source)
		if err != nil {
			t.Fatalf("read %s: %v", step.source, err)
		}
		text := strings.ReplaceAll(string(data), "$PROG", "bashy self heal")
		if !strings.Contains(text, step.command) {
			t.Errorf("%s no longer names %q; update dhntNextStepsBashyPrints to what it prints now", step.source, step.command)
		}
		found := false
		for _, s := range list {
			if !s.withdrawn && (s.text == step.command || strings.HasPrefix(s.text, step.command+" ")) {
				found = true
			}
		}
		if !found {
			t.Errorf("bashy names %q as a next step (%s) but no dhnt sentence begins with it; add the sentence to the official list, or change what bashy prints", step.command, step.source)
		}
	}
}
