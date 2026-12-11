// Command codex is one offline fixture invoked as codex, claude or agy.
package main

import (
	"encoding/json"
	"fmt"
	"github.com/qiangli/bashy/tests/hosted-starters-e2e/internal/fixtures"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func fail(v any) { fmt.Fprintln(os.Stderr, v); os.Exit(1) }
func main() {
	vendor := filepath.Base(os.Args[0])
	if vendor != "codex" && vendor != "claude" && vendor != "agy" {
		fail("unknown vendor stub")
	}
	args := strings.Join(os.Args[1:], " ")
	if vendor == "agy" && args == "models" {
		fmt.Println("gemini3.1\tFixture model")
		return
	}
	if strings.Contains(args, "auth status") {
		fmt.Println(`{"loggedIn":true,"authMethod":"oauth_token","subscriptionType":"fixture"}`)
		return
	}
	if strings.Contains(args, "login status") {
		fmt.Fprintln(os.Stderr, "Logged in using fixture account")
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
	if !strings.Contains(args, "HSE_EDIT ") {
		if st, _ := os.Stdin.Stat(); st != nil && st.Mode()&os.ModeCharDevice == 0 {
			raw, err := io.ReadAll(io.LimitReader(os.Stdin, 2<<20))
			if err != nil {
				fail(err)
			}
			args += "\n" + string(raw)
		}
	}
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
