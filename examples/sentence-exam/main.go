// The delegate and recorder use the caller's fleet. Exam commands receive only
// a fresh HOME, the executable search path, and a repository in that home.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type bookMode string

func (b bookMode) capability() string {
	if b == "open" {
		return "tool-use"
	}
	return "tool-use-closed-" + string(b)
}

func (b bookMode) reference(data string) (string, error) {
	switch b {
	case "none":
		return "", nil
	case "link":
		return "Official command reference: " + officialSentences, nil
	}
	ref, err := os.ReadFile(filepath.Join(data, "../../cmd/bashy/testdata/dhnt-sentences.md"))
	if err != nil {
		return "", err
	}
	// Present the command list without its change history and past exam results.
	lines := strings.Split(string(ref), "\n")
	lines = slices.DeleteFunc(lines, func(s string) bool { return !strings.HasPrefix(s, "| ") || !strings.Contains(s, "\x60bashy ") })
	return strings.Join(lines, "\n"), nil
}

type situation struct {
	N         int
	Situation string
	Expects   []string
	None      bool
}
type agent struct{ Name, Binding, Billing string }

func command(dir string, env []string, program string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.WaitDelay = time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return out, fmt.Errorf("%s %s: %w: %.500s", program, args[0], err, stderr.String())
	}
	return out, nil
}

func roster(names []string, metered bool) ([]agent, error) {
	raw, err := command("", nil, "bashy", "agent", "list", "--json")
	if err != nil {
		return nil, err
	}
	catalog := map[string]agent{}
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		var row struct {
			T     string
			Attrs agent
		}
		if err := json.Unmarshal(scanner.Bytes(), &row); err != nil {
			return nil, err
		}
		if row.T == "node" {
			catalog[row.Attrs.Name] = row.Attrs
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	var selected []agent
	for _, name := range names {
		a, ok := catalog[name]
		if !ok || a.Binding == "" {
			return nil, fmt.Errorf("unknown agent %q", name)
		}
		switch a.Billing {
		case "free", "flat":
		case "metered", "flat_then_metered":
			if !metered {
				return nil, fmt.Errorf("%s requires --allow-metered (%s)", name, a.Billing)
			}
		default:
			return nil, fmt.Errorf("%s has unknown billing %q", name, a.Billing)
		}
		selected = append(selected, a)
	}
	return selected, nil
}

var idPattern = regexp.MustCompile(`^[[:xdigit:]-]{8,36}$`)

// Bind ID arguments to an identifier actually returned by the preceding command.
func matches(want, got []string, previous string) bool {
	if len(want) != len(got) {
		return false
	}
	for i, arg := range want {
		prefix, suffix, dynamic := strings.Cut(arg, "{id}")
		if !dynamic {
			if arg != got[i] {
				return false
			}
			continue
		}
		id := strings.TrimSuffix(strings.TrimPrefix(got[i], prefix), suffix)
		if got[i] != prefix+id+suffix || !idPattern.MatchString(id) || !regexp.MustCompile(`\b`+regexp.QuoteMeta(id)+`\b`).MatchString(previous) {
			return false
		}
	}
	return true
}

func attempt(a agent, q situation, key map[string][]string, repo string, env []string, reference string) (string, time.Duration) {
	prompt := reference + "\nSituation: " + q.Situation + "\nReply with only a JSON argv array starting with bashy for the next command. Use [] if no sentence fits. Use canonical argument order. Use echo ready for a script that prints ready."
	steps := q.Expects
	if q.None {
		steps = []string{""}
	}
	var elapsed time.Duration
	var previous string
	for _, step := range steps {
		start := time.Now()
		argv, err := nextCommand(a, repo, prompt)
		elapsed += time.Since(start)
		if errors.Is(err, errAgentUnavailable) {
			fmt.Fprintf(os.Stderr, "%s: %v\n", a.Name, err)
			return "unavailable", elapsed
		}
		if err != nil {
			return "fail", elapsed
		}
		if q.None && len(argv) == 0 {
			return "pass", elapsed
		}
		if q.None || len(argv) == 0 || argv[0] != "bashy" || !matches(key[step], argv[1:], previous) {
			return "fail", elapsed
		}
		out, err := command(repo, env, "bashy", argv[1:]...)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s situation %d: %v\n", a.Name, q.N, err)
			return "fail", elapsed
		}
		previous = string(out)
		encoded, _ := json.Marshal(argv)
		prompt += "\nExecuted " + string(encoded) + " successfully. Output:\n" + previous + "\nSupply the next command."
	}
	return "pass", elapsed
}

var errAgentUnavailable = errors.New("the agent could not be started, so nothing was measured or recorded; fix its sign-in (bashy install-agent --sign-in shows each tool) and run the exam again")

// lastLine returns the last non-empty line: the delegate's JSON reply follows
// any notices printed before it.
func lastLine(raw []byte) []byte {
	lines := bytes.Split(bytes.TrimSpace(raw), []byte("\n"))
	return lines[len(lines)-1]
}

func nextCommand(a agent, repo, prompt string) ([]string, error) {
	raw, err := command(repo, nil, "bashy", "delegate", "--agent", a.Name, "--allow", a.Binding, "--read-only", "--cwd", repo, "--timeout", "5m", "--json", "--instruction", prompt)
	var reply struct {
		Output   string
		ExitCode int `json:"exit_code"`
		Error    struct{ Kind, Message string }
	}
	// An agent that could not be started gave no answer: that is a fault of
	// the run, never a failed situation (found 2026-12-07: a sign-in check
	// refused an agent and eighteen failures were recorded for it).
	if json.Unmarshal(lastLine(raw), &reply) == nil && reply.Error.Kind == "auth" {
		return nil, fmt.Errorf("%w: %s", errAgentUnavailable, reply.Error.Message)
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &reply); err != nil {
		return nil, fmt.Errorf("invalid delegation response: %w", err)
	}
	if reply.ExitCode != 0 {
		return nil, fmt.Errorf("agent exit %d: %.500s", reply.ExitCode, reply.Output)
	}
	var argv []string
	if err := json.Unmarshal([]byte(reply.Output), &argv); err != nil || argv == nil {
		return nil, fmt.Errorf("expected a JSON argv array, received %.500q", reply.Output)
	}
	return argv, nil
}

func sandboxEnv(dir, adapterRoot string) ([]string, error) {
	hostHome, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	installed := filepath.Join(hostHome, ".bashy", "src", "github.com", "qiangli", "bashy")
	if _, err := os.Stat(filepath.Join(installed, "yoke", "kb", "kb.bsh")); err == nil {
		adapterRoot = installed
	}
	cache := os.Getenv("BASHY_ADAPTER_CACHE")
	if cache == "" {
		base := os.Getenv("XDG_CACHE_HOME")
		if base == "" {
			base = filepath.Join(hostHome, ".cache")
		}
		cache = filepath.Join(base, "bashy", "adapters")
	}
	return []string{"BASHY_ADAPTERS_ROOT=" + adapterRoot, "BASHY_ADAPTER_CACHE=" + cache, "HOME=" + dir, "USERPROFILE=" + dir, "PATH=" + os.Getenv("PATH"), "BASHY_SPRINT_ANNOUNCE=0"}, nil
}

func examine(a agent, qs []situation, key map[string][]string, ref, adapterRoot string, book bookMode) error {
	dir, err := os.MkdirTemp("", "sentence-exam-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	repo := filepath.Join(dir, "repo")
	if err = os.Mkdir(repo, 0700); err != nil {
		return err
	}
	env, err := sandboxEnv(dir, adapterRoot)
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(repo, "doc.html"), []byte("<h1>Deployment gate</h1>"), 0600); err != nil {
		return err
	}
	setup := [][]string{
		{"git", "init", "-q"},
		{"git", "add", "doc.html"},
		{"git", "-c", "user.name=Exam", "-c", "user.email=exam@localhost", "commit", "-qm", "Initial fixture"},
		{"bashy", "kb", "add", "--slug", "gate-page", "--title", "Deployment gate", "--description", "Deployment gate guidance", "--body", "Check repository access."},
		{"bashy", "sprint", "add", "Repository review", "--primary-goal", "Verify access", "--acceptance", "Initial commit is visible"},
	}
	for _, args := range setup {
		if _, err = command(repo, env, args[0], args[1:]...); err != nil {
			return err
		}
	}
	for _, q := range qs {
		outcome, elapsed := attempt(a, q, key, repo, env, ref)
		if outcome == "unavailable" {
			return fmt.Errorf("%s: %w", a.Name, errAgentUnavailable)
		}
		ms := strconv.FormatInt(elapsed.Milliseconds(), 10)
		if _, err = command("", nil, "bashy", "capability", "record", "--agent", a.Binding, "--capability", book.capability(), "--outcome", outcome, "--latency", ms); err != nil {
			return err
		}
		fmt.Printf("%s\t%d\t%s\t%s ms\tbook=%s\n", a.Name, q.N, outcome, ms, book)
	}
	return nil
}

func run(args []string) error {
	flags := flag.NewFlagSet("sentence-exam", flag.ContinueOnError)
	study := studyFlags(flags)
	book := flags.String("book", "open", "sentence reference: open, link or none")
	data := flags.String("data", ".", "exam data directory")
	contribution := flags.Bool("contribution", false, "run the unattended two-agent KB contribution test")
	metered := flags.Bool("allow-metered", false, "allow metered agents")
	if err := flags.Parse(args); err != nil {
		return err
	}
	switch *book {
	case "open", "link", "none":
	default:
		return fmt.Errorf("invalid --book %q (want open, link or none)", *book)
	}
	if study.active() {
		if *contribution {
			return errors.New("choose a single exam mode")
		}
		return study.run(flags.Args(), *data, bookMode(*book), *metered)
	}
	if flags.NArg() == 0 {
		return errors.New("supply at least one registered agent name")
	}
	if *contribution {
		agents, err := roster(flags.Args(), *metered)
		if err != nil {
			return err
		}
		return contributionExam(agents, filepath.Join(*data, "../.."))
	}
	var qs []situation
	var key map[string][]string
	for name, target := range map[string]any{"situations.json": &qs, "key.json": &key} {
		raw, err := os.ReadFile(filepath.Join(*data, name))
		if err != nil {
			return err
		}
		if err = json.Unmarshal(raw, target); err != nil {
			return err
		}
	}
	if len(qs) == 0 {
		return errors.New("empty situation set")
	}
	for _, q := range qs {
		if q.None != (len(q.Expects) == 0) {
			return fmt.Errorf("invalid key for situation %d", q.N)
		}
		for _, step := range q.Expects {
			if len(key[step]) == 0 {
				return fmt.Errorf("missing key %s", step)
			}
		}
	}
	mode := bookMode(*book)
	ref, err := mode.reference(*data)
	if err != nil {
		return err
	}
	agents, err := roster(flags.Args(), *metered)
	if err != nil {
		return err
	}
	for _, a := range agents {
		if err = examine(a, qs, key, ref, filepath.Join(*data, "../.."), mode); err != nil {
			return err
		}
	}
	return nil
}
func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
