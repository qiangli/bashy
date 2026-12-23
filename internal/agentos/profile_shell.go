// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bufio"
	"encoding/json"
	"io"

	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func runProfileShell(grant *profileGrant, input io.Reader, output io.Writer) error {
	allowed := make(map[string]bool, len(grant.tools))
	for _, n := range grant.tools {
		allowed[n] = true
	}
	s := &namedSession{grant: grant, root: grant.root, cwd: "."}
	type reply struct {
		Output *string `json:"output,omitempty"`
		Error  string  `json:"error,omitempty"`
	}
	enc := json.NewEncoder(output)
	enc.SetEscapeHTML(false)
	emitErr := func() error { return enc.Encode(reply{Error: "error"}) }
	emitOut := func(v string) error { return enc.Encode(reply{Output: &v}) }

	sc := bufio.NewScanner(input)
	sc.Buffer(make([]byte, 4096), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var words []*string
		if json.Unmarshal([]byte(line), &words) != nil || len(words) == 0 || words[0] == nil || !allowed[*words[0]] {
			if err := emitErr(); err != nil {
				return err
			}
			continue
		}
		var path, text string
		ok := true
		a := make([]string, len(words))
		for i, w := range words {
			if w == nil {
				ok = false
				break
			}
			a[i] = *w
		}
		if ok {
			switch a[0] {
			case "pwd":
				ok = len(a) == 1
			case "ls":
				ok = len(a) <= 2
				if ok && len(a) == 2 {
					path = a[1]
				}
			case "cd", "cat":
				ok = len(a) == 2
				if ok {
					path = a[1]
				}
			case "write_file":
				ok = len(a) == 3
				if ok {
					path, text = a[1], a[2]
				}
			default:
				ok = false
			}
		}
		if !ok {
			if err := emitErr(); err != nil {
				return err
			}
			continue
		}
		res, _, err := s.run(a[0], path, text)
		if err != nil || res == nil || len(res.Content) == 0 {
			if err := emitErr(); err != nil {
				return err
			}
			continue
		}
		tc, ok := res.Content[0].(*sdk.TextContent)
		if !ok {
			if err := emitErr(); err != nil {
				return err
			}
			continue
		}
		if err := emitOut(tc.Text); err != nil {
			return err
		}
	}
	if sc.Err() != nil {
		return emitErr()
	}
	return nil
}
