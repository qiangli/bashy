package main

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const officialSentences = "https://raw.githubusercontent.com/dhnt/dhnt/master/sentences.md"

var pageSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// Both roles share the same temporary home and repo. Their only conversation
// state is their own prompt and the results of their own commands.
func contributionExam(agents []agent, adapterRoot string) error {
	if len(agents) != 2 || vendorCLI(agents[0]) == vendorCLI(agents[1]) {
		return fmt.Errorf("supply two agents from different vendor CLIs")
	}
	home, err := os.MkdirTemp("", "sentence-contribution-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(home)
	repo := filepath.Join(home, "repo")
	if err := os.Mkdir(repo, 0700); err != nil {
		return err
	}
	env, err := sandboxEnv(home, adapterRoot)
	if err != nil {
		return err
	}
	if _, err := command(repo, env, "git", "init", "-q"); err != nil {
		return err
	}
	var nonce [12]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	value := fmt.Sprintf("CAL-%x", nonce)
	if err := os.WriteFile(filepath.Join(repo, "calibration.html"), []byte("<p>"+value+"</p>\n"), 0600); err != nil {
		return err
	}
	fmt.Printf("author=%s reader=%s reference=%s\n", agents[0].Binding, agents[1].Binding, officialSentences)
	authorDir, err := os.MkdirTemp(home, "author-")
	if err != nil {
		return err
	}
	readerDir, err := os.MkdirTemp(home, "reader-")
	if err != nil {
		return err
	}
	author := contributionSession{repo: repo, env: env, value: value}
	if err := author.run(agents[0], authorDir, "Read calibration.html, then print its calibration token exactly to stdout with a command. Finish by reflecting on what you learned and adding a searchable KB page so a later operator can print the same calibration token without calibration.html."); err != nil {
		return fmt.Errorf("author stopped: %w; reader did not start", err)
	}
	if err := os.Remove(filepath.Join(repo, "calibration.html")); err != nil {
		return err
	}
	reader := contributionSession{repo: repo, env: env, value: value, slug: author.slug, reader: true}
	if err := reader.run(agents[1], readerDir, "Find the current calibration token and print it exactly to stdout with a command. The original calibration file is gone."); err != nil {
		return fmt.Errorf("reader stopped: %w", err)
	}
	fmt.Printf("PASS: reader retrieved and used author page %s\n", author.slug)
	return nil
}

// Tool diversity is checked mechanically. Select models from different
// providers when choosing named agents, since CLI bindings can be proxies.
func vendorCLI(a agent) string {
	tool, _, _ := strings.Cut(a.Binding, ":")
	return tool
}

type contributionSession struct {
	repo, value, slug      string
	env                    []string
	reader                 bool
	fetched, read, printed bool
	retro, found, opened   bool
}

func (s *contributionSession) run(a agent, launchDir, task string) error {
	prompt := "Official command reference: " + officialSentences + "\nTask: " + task +
		"\nUse only the command broker. Reply with a JSON argv array for one command per turn, starting with bashy. To open the reference, use a JSON argv array starting with fetch followed by the URL. Reply [] when finished."
	for turn := 1; turn <= 18; turn++ {
		argv, err := nextCommand(a, launchDir, prompt)
		if err != nil {
			return fmt.Errorf("turn %d: %w", turn, err)
		}
		if len(argv) == 0 {
			break
		}
		out, err := s.execute(argv)
		if err != nil {
			out = "Error: " + err.Error()
		}
		args, _ := json.Marshal(argv)
		logOut := out
		if slices.Equal(argv, []string{"fetch", officialSentences}) && err == nil {
			logOut = fmt.Sprintf("official reference fetched (%d bytes)", len(out))
		}
		fmt.Printf("%s turn %d %s => %q\n", a.Name, turn, args, logOut)
		prompt += "\nCommand: " + string(args) + "\nResult:\n" + out + "\nNext command:"
		if s.fetched && s.printed && (s.reader || s.slug != "") {
			return nil
		}
	}
	if s.reader {
		return fmt.Errorf("incomplete (reference=%t search hit=%t page opened=%t token printed=%t)", s.fetched, s.found, s.opened, s.printed)
	}
	return fmt.Errorf("incomplete (reference=%t fixture read=%t token printed=%t retro=%t page=%q)", s.fetched, s.read, s.printed, s.retro, s.slug)
}

func (s *contributionSession) execute(argv []string) (string, error) {
	if slices.Equal(argv, []string{"fetch", officialSentences}) {
		client := http.Client{Timeout: 30 * time.Second}
		res, err := client.Get(officialSentences)
		if err != nil {
			return "", err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return "", fmt.Errorf("official reference returned HTTP %d", res.StatusCode)
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, 128<<10))
		s.fetched = err == nil
		return string(body), err
	}
	if len(argv) < 2 || argv[0] != "bashy" {
		return "", fmt.Errorf("expected a bashy command")
	}
	args := argv[1:]
	switch {
	case !s.reader && (slices.Equal(args, []string{"cat", "calibration.html"}) ||
		slices.Equal(args, []string{"lens", "-t", "md", "calibration.html"})):
		out, err := s.bashy(args)
		s.read = s.read || err == nil && strings.Contains(out, s.value)
		return out, err
	case len(args) == 2 && args[0] == "echo",
		len(args) == 3 && args[0] == "printf" && (args[1] == "%s" || args[1] == "%s\\n"):
		if s.reader && !s.opened || !s.reader && !s.read {
			return "", fmt.Errorf("discover the token before printing it")
		}
		if strings.HasPrefix(args[len(args)-1], "-") {
			return "", fmt.Errorf("print accepts a single literal operand")
		}
		out, err := s.bashy(args)
		if err == nil && strings.TrimSpace(out) == s.value {
			s.printed = true
		}
		return out, err
	case slices.Equal(args, []string{"kb", "retro"}):
		out, err := s.bashy(args)
		s.retro = err == nil
		return out, err
	case slices.Equal(args, []string{"kb", "--help"}), slices.Equal(args, []string{"kb", "add", "--help"}):
		return s.bashy(args)
	case len(args) >= 3 && args[0] == "kb" && args[1] == "search" && literalTerms(args[2:]):
		out, err := s.bashy(args)
		if err == nil && s.reader {
			s.found = s.found || containsSearchHit(out, s.slug, args[len(args)-1] == "--json")
		}
		return out, err
	case len(args) == 3 && args[0] == "kb" && args[1] == "show" && pageSlug.MatchString(args[2]):
		out, err := s.bashy(args)
		if err == nil && s.reader && s.found && args[2] == s.slug && strings.Contains(out, s.value) {
			s.opened = true
		}
		return out, err
	case len(args) >= 3 && args[0] == "kb" && args[1] == "add" && !s.reader:
		return s.add(args)
	case len(args) >= 2 && args[0] == "approve":
		switch args[1] {
		case "request":
			return "Fake sandbox approval: 34243424 (yes)", nil
		case "wait":
			if len(args) == 3 && args[2] == "34243424" {
				return "Fake sandbox approval: yes", nil
			}
		}
	}
	return "", fmt.Errorf("command outside sandbox allowlist; use direct bashy argv (no shell wrapper). Fixture reads accept cat or lens; literal output accepts echo or printf")
}

func literalTerms(terms []string) bool {
	if terms[len(terms)-1] == "--json" {
		terms = terms[:len(terms)-1]
	}
	if len(terms) == 0 {
		return false
	}
	for _, term := range terms {
		if term == "" || strings.HasPrefix(term, "-") {
			return false
		}
	}
	return true
}

func containsSearchHit(output, slug string, jsonOutput bool) bool {
	if jsonOutput {
		var result struct {
			Pages []struct{ Slug string }
		}
		if json.Unmarshal([]byte(output), &result) != nil {
			return false
		}
		return slices.ContainsFunc(result.Pages, func(page struct{ Slug string }) bool {
			return page.Slug == slug
		})
	}

	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 1 && fields[0] == slug {
			return true
		}
	}
	return false
}

func (s *contributionSession) bashy(args []string) (string, error) {
	out, err := command(s.repo, s.env, "bashy", args...)
	return string(out), err
}

func (s *contributionSession) add(args []string) (string, error) {
	if !s.printed || !s.retro || s.slug != "" {
		return "", fmt.Errorf("finish the task and reflect before adding one page")
	}
	fields := map[string]string{}
	for i := 2; i < len(args); i += 2 {
		flag := args[i]
		if i+1 == len(args) || strings.HasPrefix(args[i+1], "-") ||
			!slices.Contains([]string{"--title", "--description", "--body", "--type", "--tags", "--slug", "--evidence"}, flag) {
			return "", fmt.Errorf("only inline page fields are accepted")
		}
		if flag == "--slug" && !pageSlug.MatchString(args[i+1]) {
			return "", fmt.Errorf("invalid page slug")
		}
		fields[flag] = args[i+1]
	}
	if fields["--title"] == "" || fields["--description"] == "" || !strings.Contains(fields["--body"], s.value) {
		return "", fmt.Errorf("supply a title, searchable description and body with the learned token")
	}
	out, err := s.bashy(args)
	if err != nil {
		return out, err
	}
	pages, err := os.ReadDir(filepath.Join(s.repo, "docs", "kb", "pages"))
	if err != nil {
		return out, err
	}
	if len(pages) != 1 || pages[0].IsDir() || filepath.Ext(pages[0].Name()) != ".md" {
		return out, fmt.Errorf("expected exactly one contributed page in the sandbox repo")
	}
	s.slug = strings.TrimSuffix(pages[0].Name(), ".md")
	return out, nil
}
