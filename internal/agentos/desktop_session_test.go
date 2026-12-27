//go:build unix

// Copyright (c) 2026 qiangli
// See LICENSE for licensing information

package agentos

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/qiangli/yoke/pkg/fleet"
)

// fakeDesktop plays launchd: a gui domain that may be absent, and one job that
// really runs, with the program, environment and output the plist names.
type fakeDesktop struct {
	mu       sync.Mutex
	manager  string
	loggedIn bool
	job      *exec.Cmd
	done     chan struct{}
	calls    []string
}

func (f *fakeDesktop) ctl(args ...string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, args[0])
	switch args[0] {
	case "managername":
		return f.manager + "\n", nil
	case "print":
		if !f.loggedIn {
			return "", errors.New("no domain")
		}
		if !strings.Contains(args[1], "io.dhnt.") {
			return "domain", nil
		}
		if f.job == nil {
			return "", errors.New("no job")
		}
		select {
		case <-f.done:
			return fmt.Sprintf("\tstate = not running\n\tlast exit code = %d\n", f.job.ProcessState.ExitCode()), nil
		default:
			return "\tstate = running\n\tpid = 1\n", nil
		}
	case "bootstrap":
		b, err := os.ReadFile(args[2])
		if err != nil {
			return "", err
		}
		words := plistWords(b)
		argv := words[index(words, "ProgramArguments")+1 : index(words, "EnvironmentVariables")]
		out, err := os.OpenFile(words[index(words, "StandardOutPath")+1], os.O_WRONLY, 0)
		if err != nil {
			return "", err
		}
		f.job, f.done = exec.Command(argv[0], argv[1:]...), make(chan struct{})
		env := words[index(words, "EnvironmentVariables")+1:]
		for i := 0; i+1 < len(env); i += 2 {
			f.job.Env = append(f.job.Env, env[i]+"="+env[i+1])
		}
		f.job.Stdout = out
		if err := f.job.Start(); err != nil {
			return "", err
		}
		out.Close()
		go func(c *exec.Cmd, d chan struct{}) { _ = c.Wait(); close(d) }(f.job, f.done)
	case "bootout":
		if f.job == nil {
			return "", errors.New("no job")
		}
		_ = f.job.Process.Signal(syscall.SIGTERM)
		<-f.done
		f.job = nil
	}
	return "", nil
}

func plistWords(b []byte) (out []string) {
	d, take := xml.NewDecoder(bytes.NewReader(b)), false
	for {
		t, err := d.Token()
		if err != nil {
			return out
		}
		switch t := t.(type) {
		case xml.StartElement:
			if take = t.Name.Local == "key" || t.Name.Local == "string"; take {
				out = append(out, "")
			}
		case xml.CharData:
			if take {
				out[len(out)-1] += string(t)
			}
		case xml.EndElement:
			take = false
		}
	}
}

func index(words []string, w string) int {
	for i, x := range words {
		if x == w {
			return i
		}
	}
	return -1
}

func useDesktop(t *testing.T, f *fakeDesktop) {
	t.Helper()
	ctl, poll, goos := launchctl, desktopPoll, desktopGOOS
	launchctl, desktopPoll, desktopGOOS = f.ctl, 20*time.Millisecond, "darwin"
	t.Cleanup(func() { launchctl, desktopPoll, desktopGOOS = ctl, poll, goos })
}

func TestDesktopSessionUnitIsWrappedOnlyOutsideTheDesktop(t *testing.T) {
	f := &fakeDesktop{manager: "System"}
	useDesktop(t, f)
	u, argv := fleet.Service{Name: "page", DesktopSession: true}, []string{"/b", "app"}
	if got := strings.Join(desktopArgv(u, "/self", argv), " "); got != "/self service in-desktop page -- /b app" {
		t.Fatal(got)
	}
	f.manager = "Aqua"
	if got := desktopArgv(u, "/self", argv); len(got) != 2 {
		t.Fatal(got)
	}
	f.manager = "System"
	if got := desktopArgv(fleet.Service{Name: "page"}, "/self", argv); len(got) != 2 {
		t.Fatal(got)
	}
	desktopGOOS = "linux"
	if got := desktopArgv(u, "/self", argv); len(got) != 2 {
		t.Fatal(got)
	}
	if page, ok := fleet.New().Service("apps"); !ok || !page.DesktopSession {
		t.Fatal("the page starts agents, so its unit must declare desktop_session")
	}
}

func TestDesktopSessionCarriesOutputEnvironmentAndExit(t *testing.T) {
	f := &fakeDesktop{manager: "System", loggedIn: true}
	useDesktop(t, f)
	t.Setenv("DESKTOP_PROBE", `a<b & "c"`)
	var out bytes.Buffer
	code, err := runInDesktop("probe", []string{"/bin/sh", "-c", `echo "got $DESKTOP_PROBE $1"; exit 7`, "sh", "two words"}, &out, make(chan os.Signal))
	if err != nil || code != 7 || out.String() != "got a<b & \"c\" two words\n" {
		t.Fatalf("code %d err %v out %q", code, err, out.String())
	}
}

func TestDesktopSessionStopEndsTheJob(t *testing.T) {
	f := &fakeDesktop{manager: "System", loggedIn: true}
	useDesktop(t, f)
	sigs := make(chan os.Signal, 1)
	time.AfterFunc(100*time.Millisecond, func() { sigs <- syscall.SIGTERM })
	if code, err := runInDesktop("probe", []string{"/bin/sleep", "60"}, &bytes.Buffer{}, sigs); err != nil || code != 0 {
		t.Fatal(code, err)
	}
	if f.job != nil {
		t.Fatal("the job outlived its stand-in")
	}
}

// At boot nobody is logged in yet: the unit runs at once and moves later.
func TestDesktopSessionMovesWhenThePersonLogsIn(t *testing.T) {
	f := &fakeDesktop{manager: "System"}
	useDesktop(t, f)
	time.AfterFunc(100*time.Millisecond, func() { f.mu.Lock(); f.loggedIn = true; f.mu.Unlock() })
	code, err := runInDesktop("probe", []string{"/bin/sleep", "60"}, &bytes.Buffer{}, make(chan os.Signal))
	if err != nil || code != desktopMoved || index(f.calls, "bootstrap") >= 0 {
		t.Fatal(code, err, f.calls)
	}
}
