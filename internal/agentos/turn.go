// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/qiangli/bash/pathconv"
	"github.com/qiangli/yoke/pkg/policy/coord"
)

// A Bash# script can say in its opening comment that it takes turns,
//
//	# One at a time: path:$PWD
//
// and then runs as a whole, with its checks and what it starts, while it holds
// that claim. It is @claim for the whole script: without its turn nothing runs.

var turnLine = regexp.MustCompile(`(?i)^#+\s*one at a time:\s*(.*?)\s*$`)

// scriptTurn is the claim that the script asks for, and endTurn gives it back.
var (
	scriptTurn *turn
	endTurn    func(io.Writer) error
	// scriptSource is what was judged before the wait.
	scriptSource []byte
)

var pwdWord = regexp.MustCompile(`\$PWD\b|\$\{PWD\}`)

type turn struct {
	name string
	wait time.Duration
}

// headerCount is how often the opening comment has such a line.
func headerCount(source []byte, line *regexp.Regexp) (n int) {
	for text := range strings.Lines(string(source)) {
		if text = strings.TrimSpace(text); text != "" && !strings.HasPrefix(text, "#") {
			break
		} else if line.MatchString(text) {
			n++
		}
	}
	return n
}

// heldBody reports whether a saved body opens with a line that holds the whole
// run: such a body runs in a bashy of its own.
func heldBody(body []byte) bool {
	_, writes := headerClaim(body, claimLine)
	_, turns := headerClaim(body, turnLine)
	return writes || turns
}

// parseTurn reads `NAME` or `NAME, wait 10m`. A name may use $PWD, the folder
// that the script starts in, and nothing else that would need a shell.
func parseTurn(text, dir string) (*turn, error) {
	name, rest, more := strings.Cut(text, ",")
	t := &turn{name: strings.Trim(strings.TrimSpace(name), "`'\""), wait: claimWait}
	t.name = pwdWord.ReplaceAllLiteralString(t.name, dir)
	if t.name == "path:." {
		t.name = "path:" + dir
	}
	kind, of, typed := strings.Cut(t.name, ":")
	if t.name == "" || typed && (kind == "" || of == "") {
		return nil, errors.New("no claim is named; write a name, such as path:$PWD")
	}
	if strings.ContainsAny(strings.ReplaceAll(t.name, dir, ""), "$*?[`\"' \t") {
		return nil, fmt.Errorf("%q is not one plain name, such as path:$PWD", t.name)
	}
	if more {
		word, of, _ := strings.Cut(strings.TrimSpace(rest), " ")
		d, err := time.ParseDuration(strings.TrimSpace(of))
		if strings.TrimSuffix(strings.ToLower(word), ":") != "wait" || err != nil || d < 0 {
			return nil, fmt.Errorf("after the name comes only how long to wait, such as: wait 10m; got %q", strings.TrimSpace(rest))
		}
		t.wait = d
	}
	return t, nil
}

// shownScript is the name of the script for its reader: a saved body goes by
// its own name and not by that of the file it was written to.
func shownScript(file string) string {
	if bodyName != "" {
		return bodyName
	}
	return file
}

// takeTurn waits for the turn of the script and holds it until the shell ends.
// It returns the status to end with where the script must not run.
func takeTurn(file string, judged []byte, stderr io.Writer) int {
	t := scriptTurn
	if t == nil {
		return 0
	}
	if code, refused := agentIdentityGate([]string{"claim", "path:."}, stderr); refused {
		return code
	}
	ref := coord.ParseRef(t.name)
	req := (coord.Request{
		Ref: ref, Holder: coord.Self(), Intent: "script " + shownScript(file), Story: strings.TrimSpace(os.Getenv("WEAVE_STORY")), Wait: t.wait,
	}).Prepare()
	if done, ours := req.HeldAround(); ours { // by who started this script
		endTurn = func(io.Writer) error { done(); return nil }
		return 0
	}
	env, release, err := coord.HoldFor(context.Background(), req)
	if err != nil {
		var conflict *coord.Conflict
		if errors.Is(err, coord.ErrQueueCanceled) {
			fmt.Fprintf(stderr, "bashy: %v\n", err)
		} else if errors.As(err, &conflict) {
			fmt.Fprint(stderr, conflict.Error())
		} else {
			fmt.Fprintf(stderr, "bashy: %s: One at a time: %v; NOT COMPLETE, nothing was run: exit 2. Report this; do not run its steps another way.\n", shownScript(file), err)
			return 2
		}
		fmt.Fprintf(stderr, "bashy: %s: no claim on %s within %s; NOT COMPLETE, nothing was run: exit %d. Report this; do not run its steps another way.\n", shownScript(file), t.name, t.wait, coord.ExitConflict)
		return coord.ExitConflict
	}
	key, value, _ := strings.Cut(env, "=")
	os.Setenv(key, value)
	endTurn = release
	dir, _ := os.Getwd()
	if now, _ := readScript(pathconv.ToOS(dir, pathconv.JoinAbs(dir, file))); !bytes.Equal(now, judged) {
		fmt.Fprintf(stderr, "bashy: %s: the script was changed while it waited for its turn; NOT COMPLETE, nothing was run: exit %d. Run it again.\n", shownScript(file), coord.ExitConflict)
		return coord.ExitConflict
	}
	return 0
}

// giveTurnBack ends the hold of the script, after what it left running that
// asked for the same claim.
func giveTurnBack() {
	if endTurn == nil {
		return
	}
	end := endTurn
	endTurn = nil
	if err := end(os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "bashy: claim %s: %v\n", scriptTurn.name, err)
	}
}
