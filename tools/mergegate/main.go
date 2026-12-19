// Command mergegate is the per-merge contained gate of bashy main.
//
// Every interval it fetches the gated branch through bashy's native git and,
// for each new first-parent commit, runs `bashy dag contained-gate` in a
// fresh checkout under the work root. Each gated commit gets one JSON ledger
// entry and one log; gates never overlap. With a token file configured it
// posts the verdict as the commit status "bashy/contained-gate".
//
//	bashy dag merge-gate                                # serve: poll forever
//	bashy dag merge-gate MERGE_GATE_ARGS=once           # one poll, exit 1 on a failed gate
//	bashy dag merge-gate MERGE_GATE_ARGS='run -sha SHA' # gate one commit again
//	bashy dag merge-gate MERGE_GATE_ARGS=ledger         # print the ledger
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const usage = `usage: mergegate [serve|once|run|ledger|prepare|health|schedule] [flags]

  serve    poll the branch every -interval and gate each new first-parent commit (default)
  once     one poll; exit 1 when a gate it ran did not pass
  run      gate the commit named by -sha, again if it was gated before
  schedule render the Windows gate task command from private configuration
  prepare  install a verified -bashy as the only runner executable
  health   verify the runner and last completed verdict within 24 hours
  ledger   print the ledger, oldest first

Environment: BASHY_MERGE_GATE_ROOT, BASHY_MERGE_GATE_REMOTE, BASHY_MERGE_GATE_BRANCH,
BASHY_MERGE_GATE_KEEP, BASHY_MERGE_GATE_STATUS_TOKEN_FILE (a file holding a GitHub
token; unset: commit statuses are off), BASHY_MERGE_GATE_STATUS_REPO,
BASHY_MERGE_GATE_STATUS_API, BASHY (the bashy executable).

Flags:
`

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

type siblingFlag map[string]string

func (s siblingFlag) String() string { return fmt.Sprint(map[string]string(s)) }
func (s siblingFlag) Set(value string) error {
	name, url, ok := strings.Cut(value, "=")
	if !ok || url == "" || !knownSibling(name) {
		return fmt.Errorf("want NAME=URL with NAME one of bash, outpost, yoke")
	}
	s[name] = url
	return nil
}

func knownSibling(name string) bool {
	for _, sibling := range siblings {
		if sibling.name == name {
			return true
		}
	}
	return false
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	command := "serve"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		command, args = args[0], args[1:]
	}
	home, _ := os.UserHomeDir()
	keep, _ := strconv.Atoi(envOr("BASHY_MERGE_GATE_KEEP", "50"))
	flags := flag.NewFlagSet("mergegate", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprint(stderr, usage); flags.PrintDefaults() }
	p := &Poller{SiblingURLs: map[string]string{}, Out: stderr, Now: time.Now}
	flags.StringVar(&p.Root, "root", envOr("BASHY_MERGE_GATE_ROOT", filepath.Join(home, ".bashy", "merge-gate")), "work root: repos/, runs/, logs/ and ledger/ live here")
	flags.StringVar(&p.Remote, "remote", envOr("BASHY_MERGE_GATE_REMOTE", "https://github.com/qiangli/bashy"), "bashy repository to gate")
	flags.StringVar(&p.Branch, "branch", envOr("BASHY_MERGE_GATE_BRANCH", "main"), "branch to gate")
	flags.IntVar(&p.Keep, "keep", keep, "gate logs to keep (ledger entries are never removed)")
	flags.IntVar(&p.Backlog, "backlog", 10, "most commits gated in one poll; older ungated ones are skipped")
	flags.DurationVar(&p.Timeout, "timeout", 45*time.Minute, "wall-clock limit of one gate")
	flags.Var(siblingFlag(p.SiblingURLs), "sibling", "NAME=URL of the bash, outpost or yoke repository (default: next to -remote); repeatable")
	digest := flags.String("sha256", "", "prepare/health: expected Bashy SHA-256")
	interval := flags.Duration("interval", 5*time.Minute, "serve: time between polls")
	sha := flags.String("sha", "", "run: the commit to gate")
	bashy := flags.String("bashy", envOr("BASHY", "bashy"), "bashy executable: runs git and the gate")
	target := flags.String("target", "contained-gate", "dag target that is the gate")
	tokenFile := flags.String("status-token-file", os.Getenv("BASHY_MERGE_GATE_STATUS_TOKEN_FILE"), "file holding the GitHub token for commit statuses; empty: statuses are off")
	statusRepo := flags.String("status-repo", os.Getenv("BASHY_MERGE_GATE_STATUS_REPO"), "OWNER/NAME that receives commit statuses (default: from a github.com -remote)")
	statusAPI := flags.String("status-api", envOr("BASHY_MERGE_GATE_STATUS_API", "https://api.github.com"), "GitHub REST API root")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	fail := func(format string, a ...any) int {
		fmt.Fprintf(stderr, "merge-gate: "+format+"\n", a...)
		return 2
	}
	if flags.NArg() > 0 {
		return fail("unexpected argument %q; see mergegate -h", flags.Arg(0))
	}
	if p.Keep < 1 || p.Backlog < 1 || p.Timeout <= 0 || *interval <= 0 {
		return fail("-keep, -backlog, -timeout and -interval must be positive")
	}
	root, err := filepath.Abs(p.Root)
	if err != nil {
		return fail("-root: %v", err)
	}
	p.Root = root
	if command == "schedule" {
		cmd, err := scheduleCommand(os.Getenv)
		if err != nil {
			return fail("%v", err)
		}
		fmt.Fprintln(stdout, cmd)
		return 0
	}
	if command == "prepare" || command == "health" {
		if err := prepareRunner(root, *bashy, *digest, command == "prepare"); err != nil {
			return fail("%v", err)
		}
		if command == "health" {
			if err := checkHealth(p, stdout); err != nil {
				return fail("%v", err)
			}
		}
		return 0
	}
	if command == "ledger" {
		return printLedger(p, stdout, stderr)
	}
	exe, err := exec.LookPath(*bashy)
	if err != nil {
		return fail("no bashy executable %q: %v\n  fix: put bashy on PATH, or name it with -bashy or BASHY", *bashy, err)
	}
	p.Git = CommandGit(exe, "git")
	p.Run = dagRunner(exe, *target)
	p.Remove = removeTree(exe)
	if *tokenFile == "" {
		p.logf("commit statuses are off: set BASHY_MERGE_GATE_STATUS_TOKEN_FILE to a file holding a GitHub token to post %s", StatusContext)
	} else {
		repo := *statusRepo
		if repo == "" {
			if m := githubRemote.FindStringSubmatch(p.Remote); m != nil {
				repo = m[1] + "/" + m[2]
			}
		}
		if strings.Count(repo, "/") != 1 {
			return fail("commit statuses need the repository: -remote %s is not a github.com URL\n  fix: set -status-repo OWNER/NAME (or BASHY_MERGE_GATE_STATUS_REPO)", p.Remote)
		}
		p.Status = &StatusPoster{API: *statusAPI, Repo: repo, TokenFile: *tokenFile}
		p.logf("commit statuses: %s on %s", StatusContext, repo)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	switch command {
	case "run":
		if *sha == "" {
			return fail("run needs -sha COMMIT")
		}
		entry, err := p.Gate(ctx, *sha)
		if err != nil {
			return fail("%v", err)
		}
		return verdictStatus([]Entry{entry})
	case "once":
		entries, err := p.Poll(ctx)
		if err != nil {
			return fail("%v", err)
		}
		if len(entries) == 0 {
			p.logf("nothing new on %s", p.Branch)
		}
		return verdictStatus(entries)
	case "serve":
		p.logf("serving: %s %s every %s, work root %s", p.Remote, p.Branch, *interval, p.Root)
		for {
			// A failed poll (network, a busy lock) is logged and tried again.
			if _, err := p.Poll(ctx); err != nil && ctx.Err() == nil {
				p.logf("poll: %v", err)
			}
			select {
			case <-ctx.Done():
				p.logf("stopped")
				return 0
			case <-time.After(*interval):
			}
		}
	}
	return fail("unknown command %q; see mergegate -h", command)
}

func verdictStatus(entries []Entry) int {
	for _, entry := range entries {
		if entry.Verdict != Pass {
			return 1
		}
	}
	return 0
}

func printLedger(p *Poller, stdout, stderr io.Writer) int {
	entries, err := p.Ledger()
	if err != nil {
		fmt.Fprintf(stderr, "merge-gate: %v\n", err)
		return 2
	}
	for _, entry := range entries {
		took := "-"
		if entry.Finished != nil {
			took = entry.Finished.Sub(entry.Started).Round(time.Second).String()
		}
		fmt.Fprintf(stdout, "%s  %s  %-7s  %-8s  %-16s  %s\n", entry.Started.Format(time.RFC3339), short(entry.SHA), entry.Verdict, took, entry.FailingStep, entry.Subject)
	}
	return 0
}

// dagRunner runs `bashy dag TARGET` in the candidate checkout: the
// candidate's own dag.md is the gate. bashy dag exits non-zero when any
// step fails, so its status is the verdict.
func dagRunner(bashy, target string) Runner {
	return func(ctx context.Context, dir string, env []string, log io.Writer) error {
		cmd := exec.CommandContext(ctx, bashy, "dag", "--no-journal", target)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), env...)
		cmd.Stdout, cmd.Stderr = log, log
		ownGroup(cmd)
		cmd.WaitDelay = 30 * time.Second
		return cmd.Run()
	}
}

// removeTree deletes a run tree. The image run hands the tree to the image's
// unprivileged user; under rootless podman those files belong to a subordinate
// uid this user cannot remove, so the engine's own user namespace does it.
func removeTree(bashy string) func(string) error {
	return func(dir string) error {
		first := os.RemoveAll(dir)
		if first == nil {
			return nil
		}
		out, err := exec.Command(bashy, "podman", "unshare", "rm", "-rf", dir).CombinedOutput()
		if err == nil {
			if _, statErr := os.Stat(dir); errors.Is(statErr, os.ErrNotExist) {
				return nil
			}
		}
		return fmt.Errorf("cannot remove %s: %v; bashy podman unshare rm -rf: %v %s\n  fix: remove it as root (sudo rm -rf %s); the gate needs the space and a fresh tree",
			dir, first, err, strings.TrimSpace(string(out)), dir)
	}
}
