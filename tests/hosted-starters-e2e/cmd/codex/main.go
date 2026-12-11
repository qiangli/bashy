// Command codex is one offline fixture invoked as codex, claude or agy.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/qiangli/bashy/tests/hosted-starters-e2e/internal/fixtures"
)

func diagnostic(format string, args ...any) {
	f, err := os.OpenFile(fixtures.Diagnostics, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer f.Close()
	fmt.Fprintf(f, format+"\n", args...)
}
func fail(v any) {
	diagnostic("stub %s stderr: %v", filepath.Base(os.Args[0]), v)
	fmt.Fprintln(os.Stderr, v)
	os.Exit(1)
}

// Observe the unmodified adapter's streams without changing its argv, cwd,
// stdout envelope or exit status. Shape otherwise discards envelope output
// and stderr when the delegate returns a nonzero exit code.
func delegate() {
	f, err := os.OpenFile(fixtures.Diagnostics, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		fail(err)
	}
	defer f.Close()
	cmd := exec.Command("/tools/delegate", os.Args[1:]...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = io.MultiWriter(os.Stdout, f)
	cmd.Stderr = io.MultiWriter(os.Stderr, f)
	// Synthetic subscription credential for the offline Claude stub only.
	// Shape's environment allow-list intentionally drops parent credentials.
	cmd.Env = append(os.Environ(), "CLAUDE_CODE_OAUTH_TOKEN=hse-offline-fixture")
	if err := cmd.Run(); err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			os.Exit(e.ExitCode())
		}
		fail(err)
	}
}
func main() {
	vendor := filepath.Base(os.Args[0])
	if vendor == "delegate" {
		delegate()
		return
	}
	if vendor != "codex" && vendor != "claude" && vendor != "agy" {
		fail("unknown vendor stub")
	}
	args := strings.Join(os.Args[1:], " ")
	if vendor == "agy" && args == "models" {
		diagnostic("stub agy: models probe")
		fmt.Println("gemini-3.8-flash-high\tFixture model")
		return
	}
	if strings.Contains(args, "auth status") {
		diagnostic("stub claude: auth status probe")
		fmt.Println(`{"loggedIn":true,"authMethod":"oauth_token","subscriptionType":"fixture"}`)
		return
	}
	if strings.Contains(args, "login status") {
		diagnostic("stub codex stderr: Logged in using ChatGPT")
		fmt.Fprintln(os.Stderr, "Logged in using ChatGPT")
		return
	}
	if len(os.Args) == 4 && os.Args[1] == "--read" {
		req, err := http.NewRequest("GET", os.Args[2], nil)
		if err != nil {
			fail(err)
		}
		req.Header.Set("X-Periscope-User", os.Args[3])
		req.Header.Set("X-Forwarded-Prefix", "/app/apps")
		req.Header.Set("Accept", "application/json")
		resp, err := (&http.Client{Timeout: 50 * time.Second}).Do(req)
		if err != nil {
			fail(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			fail(fmt.Sprintf("%s read HTTP %d: %v", vendor, resp.StatusCode, err))
		}
		if resp.StatusCode != 200 || !json.Valid(body) {
			prefix := body
			if len(prefix) > 300 {
				prefix = prefix[:300]
			}
			fail(fmt.Sprintf("%s read %s: HTTP %d content-type=%q body=%q (expected JSON)", vendor, os.Args[2], resp.StatusCode, resp.Header.Get("Content-Type"), prefix))
		}
		if _, err := os.Stdout.Write(body); err != nil {
			fail(err)
		}
		return
	}
	// The recipes put the prompt last: codex exec ... PROMPT, claude
	// ... -p PROMPT, agy ... --new-project --add-dir DIR ... -p PROMPT.
	argv := os.Args[1:]
	prompt := ""
	for i, arg := range argv {
		if (arg == "--cd" || arg == "-C" || (vendor == "agy" && arg == "--add-dir")) && i+1 < len(argv) {
			if err := os.Chdir(argv[i+1]); err != nil {
				fail(err)
			}
		}
	}
	if len(argv) > 0 {
		prompt = argv[len(argv)-1]
	}
	if vendor == "codex" && !strings.Contains(" "+args+" ", " exec ") {
		fail("expected codex exec ... PROMPT; received " + args)
	}
	if vendor != "codex" && !strings.Contains(" "+args+" ", " -p ") {
		fail("expected -p PROMPT; received " + args)
	}
	if prompt == "-" {
		raw, err := io.ReadAll(io.LimitReader(os.Stdin, 2<<20))
		if err != nil {
			fail(err)
		}
		prompt = string(raw)
	}
	if strings.Contains(prompt, "Print exactly PWD=<absolute-path>") {
		cwd, err := os.Getwd()
		if err != nil {
			fail(err)
		}
		fmt.Println("PWD=" + cwd)
		return
	}
	_, request, found := strings.Cut(prompt, "<<<REQUEST\n")
	if found {
		request, _, _ = strings.Cut(request, "\nREQUEST>>>")
	} else {
		request = prompt
	}
	diagnostic("stub %s: received prompt; request=%q", vendor, request)
	if request == "HSE_PROBE "+vendor {
		fmt.Println("HSE_READY " + vendor)
		return
	}
	args = request
	for _, s := range fixtures.Starters {
		for _, role := range []string{"owner", "member"} {
			if !strings.Contains(args, "HSE_EDIT "+s.Name+" "+role+" "+vendor) {
				continue
			}
			path := filepath.Join("cmd", "server", s.File)
			raw, err := os.ReadFile(path)
			if err != nil {
				fail(err)
			}
			changed := s.Changed(role)
			replace := func(in string) string {
				if s.Original == "" {
					return in
				}
				for _, from := range []string{s.Original, s.Changed("owner"), s.Changed("member")} {
					in = strings.ReplaceAll(in, from, changed)
				}
				return in
			}
			if s.Name == "today" {
				var view map[string]any
				if err := json.Unmarshal(raw, &view); err != nil {
					fail(err)
				}
				view["heading"] = changed
				raw, err = json.MarshalIndent(view, "", "  ")
				if err != nil {
					fail(err)
				}
			} else {
				out := replace(string(raw))
				if out == string(raw) {
					fail("fixed edit did not change data")
				}
				raw = []byte(out)
			}
			if err := os.WriteFile(path, raw, 0644); err != nil {
				fail(err)
			}
			// Only module tests that pin the literal, never the owner's spec/.
			tests, err := filepath.Glob("cmd/server/*_test.go")
			if err != nil {
				fail(err)
			}
			for _, test := range tests {
				raw, err := os.ReadFile(test)
				if err != nil {
					fail(err)
				}
				out := replace(string(raw))
				if out != string(raw) {
					if err := os.WriteFile(test, []byte(out), 0644); err != nil {
						fail(err)
					}
				}
			}
			fmt.Printf("COVERED:\n- %s renamed data via %s\nNOT COVERED:\n- (none)\nWHY:\n- fixed offline wish\nEXPECT:\n- %s contains %s\nNEXT:\n- (none)\n", s.Name, vendor, s.Endpoint, changed)
			return
		}
	}
	fail("stub has no fixed edit for this brief")
}
