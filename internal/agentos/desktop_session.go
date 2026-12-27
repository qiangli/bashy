// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/qiangli/yoke/pkg/fleet"
)

// A macOS boot service runs outside every login session, so nothing it starts
// can read the person's login keychain. Claude, for one, keeps its
// subscription sign-in there and answers "Not logged in". A unit that declares
// desktop_session therefore runs in the person's desktop session (launchd's
// gui domain, which the same user may use without administrator rights) while
// a stand-in stays the monitor's child: it carries the output, the stop signal
// and the exit code across. Before the person has logged in, the unit runs
// here, and moves to the desktop session as soon as there is one.

// desktopMoved asks the on-failure restart policy for a new start.
const desktopMoved = 75

// Seams, replaced in tests.
var (
	desktopGOOS = runtime.GOOS
	desktopPoll = 2 * time.Second
	launchctl   = func(args ...string) (string, error) {
		out, err := exec.Command("/bin/launchctl", args...).CombinedOutput()
		return string(out), err
	}
)

// desktopArgv is argv, run by the stand-in when u needs the desktop session
// and this monitor is outside it.
func desktopArgv(u fleet.Service, self string, argv []string) []string {
	if !u.DesktopSession || desktopGOOS != "darwin" || self == "" {
		return argv
	}
	if name, err := launchctl("managername"); err != nil || strings.TrimSpace(name) == "Aqua" {
		return argv
	}
	return append([]string{self, "service", "in-desktop", u.Name, "--"}, argv...)
}

func newServiceInDesktopCmd() *cobra.Command {
	return &cobra.Command{
		Use: "in-desktop NAME -- COMMAND [ARG...]", Hidden: true,
		Short: "Run a unit's command in the person's desktop session (macOS; the monitor uses it)",
		Args:  cobra.MinimumNArgs(2), SilenceUsage: true, SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			sigs := make(chan os.Signal, 2)
			signal.Notify(sigs, syscall.SIGTERM, os.Interrupt)
			defer signal.Stop(sigs)
			code, err := runInDesktop(args[0], args[1:], cmd.OutOrStdout(), sigs)
			if err != nil {
				return err
			}
			if code != 0 {
				return exitCodeError(code)
			}
			return nil
		},
	}
}

func runInDesktop(name string, argv []string, out io.Writer, sigs <-chan os.Signal) (int, error) {
	domain := "gui/" + strconv.Itoa(os.Getuid())
	ready := func() bool { _, err := launchctl("print", domain); return err == nil }
	if !ready() {
		return runUntilDesktop(argv, out, sigs, ready)
	}
	dir, err := os.MkdirTemp("", "bashy-desktop-") // 0700
	if err != nil {
		return 1, err
	}
	defer os.RemoveAll(dir)
	// A pipe, never a file: the output reaches the monitor's own redacted log.
	pipe := filepath.Join(dir, "out")
	if err := makeFIFO(pipe); err != nil {
		return 1, err
	}
	hold, err := os.OpenFile(pipe, os.O_RDWR, 0) // a writer, so no open blocks
	if err != nil {
		return 1, err
	}
	r, err := os.Open(pipe)
	if err != nil {
		hold.Close()
		return 1, err
	}
	copied := make(chan struct{})
	go func() { defer close(copied); defer r.Close(); _, _ = io.Copy(out, r) }()
	defer func() {
		hold.Close() // the end of the job is now the end of its output
		select {
		case <-copied:
		case <-time.After(2 * time.Second): // a straggler keeps the pipe open
		}
	}()

	label := "io.dhnt.desktop." + name
	job := domain + "/" + label
	wd, _ := os.Getwd()
	plist := filepath.Join(dir, "job.plist")
	if err := os.WriteFile(plist, desktopPlist(label, argv, os.Environ(), wd, pipe), 0o600); err != nil {
		return 1, err
	}
	_, _ = launchctl("bootout", job) // what a killed stand-in left
	msg, err := launchctl("bootstrap", domain, plist)
	_ = os.Remove(plist) // it carries the environment
	if err != nil {
		return 1, fmt.Errorf("%s: could not start in the desktop session: %w: %s", name, err, strings.TrimSpace(msg))
	}
	defer func() { _, _ = launchctl("bootout", job) }()
	for {
		select {
		case <-sigs:
			_, _ = launchctl("bootout", job) // TERM, then KILL after ExitTimeOut
			return 0, nil
		case <-time.After(desktopPoll):
		}
		state, err := launchctl("print", job)
		if err != nil {
			return desktopMoved, nil // logged out: start again where there is a session
		}
		if !desktopRunning.MatchString(state) {
			if m := desktopExit.FindStringSubmatch(state); m != nil {
				n, _ := strconv.Atoi(m[1])
				return n, nil
			}
			return 1, nil
		}
	}
}

var (
	desktopRunning = regexp.MustCompile(`(?m)^\s*(pid = \d+|state = (running|spawn scheduled|xpcproxy))\s*$`)
	desktopExit    = regexp.MustCompile(`(?m)^\s*last exit code = (\d+)`)
)

// runUntilDesktop runs argv here until it ends or the person logs in.
func runUntilDesktop(argv []string, out io.Writer, sigs <-chan os.Signal, ready func() bool) (int, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		return 1, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	code := func(err error) int {
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() > 0 {
			return ee.ExitCode()
		}
		if err != nil {
			return 1
		}
		return 0
	}
	for {
		select {
		case err := <-done:
			return code(err), nil
		case <-sigs:
			_ = cmd.Process.Signal(syscall.SIGTERM)
			<-done
			return 0, nil
		case <-time.After(desktopPoll):
			if ready() {
				_ = cmd.Process.Signal(syscall.SIGTERM)
				select {
				case <-done:
				case <-time.After(10 * time.Second):
					_ = cmd.Process.Kill()
					<-done
				}
				return desktopMoved, nil
			}
		}
	}
}

func desktopPlist(label string, argv, env []string, dir, out string) []byte {
	var b bytes.Buffer
	str := func(tag, s string) {
		b.WriteString("<" + tag + ">")
		_ = xml.EscapeText(&b, []byte(s))
		b.WriteString("</" + tag + ">\n")
	}
	pair := func(k, v string) { str("key", k); str("string", v) }
	b.WriteString(xml.Header + "<plist version=\"1.0\"><dict>\n")
	pair("Label", label)
	pair("WorkingDirectory", dir)
	pair("StandardOutPath", out)
	pair("StandardErrorPath", out)
	pair("ProcessType", "Interactive")
	b.WriteString("<key>RunAtLoad</key><true/><key>ExitTimeOut</key><integer>10</integer>\n<key>ProgramArguments</key><array>\n")
	for _, a := range argv {
		str("string", a)
	}
	b.WriteString("</array>\n<key>EnvironmentVariables</key><dict>\n")
	env = append([]string(nil), env...)
	sort.Strings(env)
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || k == "" || k == "_" || k == "PWD" || strings.HasPrefix(k, "XPC_") {
			continue
		}
		pair(k, v)
	}
	b.WriteString("</dict></dict></plist>\n")
	return b.Bytes()
}
