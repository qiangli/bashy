//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// @claim lets one script at a time do its work, in any process of the host, and
// gives the claim back however the script ends.
func TestClaimDecorator(t *testing.T) {
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	start := func(name, script string, args ...string) (*exec.Cmd, *strings.Builder) {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, []byte(script), 0o600); err != nil {
			t.Fatal(err)
		}
		cmd, errs := exec.Command(bin, append([]string{file}, args...)...), &strings.Builder{}
		cmd.Dir, cmd.Stderr = dir, errs
		cmd.Env = append(fixtureEnv(), asBashyMainEnv+"=1", "BASHY_HINTS=off", "BASHY_COORD_DIR="+filepath.Join(dir, "claims"))
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		return cmd, errs
	}
	run := func(name, script string) (int, string) {
		cmd, errs := start(name, script)
		_ = cmd.Wait()
		return cmd.ProcessState.ExitCode(), errs.String()
	}
	exists := func(name string) bool { _, err := os.Stat(filepath.Join(dir, name)); return err == nil }
	claim := "@claim(\"name:" + filepath.Base(dir) + strings.ReplaceAll(t.Name(), "/", "") + "\", wait: \"200ms\")\n"

	turns := "# Writes only: log\n" + strings.Replace(claim, "200ms", "30s", 1) + "@ensure(\"test -s log\")\n{ echo \"$1\" >> log; sleep 0.3; echo \"$1\" >> log; }\n"
	a, errsA := start("a.bsh", turns, "a")
	b, errsB := start("b.bsh", turns, "b")
	if a.Wait() != nil || b.Wait() != nil {
		t.Fatalf("%s\n%s", errsA, errsB)
	}
	if log, _ := os.ReadFile(filepath.Join(dir, "log")); string(log) != "a\na\nb\nb\n" && string(log) != "b\nb\na\na\n" {
		t.Errorf("not one after the other: %q", log)
	}

	holder, _ := start("hold.bsh", claim+"{ touch held; sleep 30; }\n")
	for deadline := time.Now().Add(20 * time.Second); !exists("held"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the claim was not taken")
		}
	}
	if code, errs := run("late.bsh", claim+"touch no\ntouch later\n"); code != 9 || exists("no") || exists("later") || !strings.Contains(errs, "not run: no claim on") {
		t.Errorf("without its turn: exit %d\n%s", code, errs)
	}
	_ = holder.Process.Kill()
	_ = holder.Wait()

	for _, body := range []string{"exit 4", "(exit 5)", "@guard(\"read\")\ntouch no", "exec /bin/sh -c :"} {
		run("ends.bsh", claim+body+"\n")
		if code, errs := run("next.bsh", claim+claim+"true\n"); code != 0 {
			t.Errorf("after %q: exit %d\n%s", body, code, errs)
		}
	}
	turn := "# One at a time: name:" + filepath.Base(dir) + "turn"
	whole := "# Writes only: turns\n" + turn + "\necho \"$1\" >> turns; sleep 0.3; echo \"$1\" >> turns\n@ensure(\"test -s turns\")\n"
	a, errsA = start("ta.bsh", whole, "a")
	b, errsB = start("tb.bsh", whole, "b")
	if a.Wait() != nil || b.Wait() != nil {
		t.Fatalf("%s\n%s", errsA, errsB)
	}
	if log, _ := os.ReadFile(filepath.Join(dir, "turns")); string(log) != "a\na\nb\nb\n" && string(log) != "b\nb\na\na\n" {
		t.Errorf("scripts that take turns: %q", log)
	}
	holder, _ = start("whole.bsh", turn+"\ntouch whole\nsleep 30\n")
	for deadline := time.Now().Add(20 * time.Second); !exists("whole"); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the turn was not taken")
		}
	}
	if code, errs := run("without.bsh", turn+", wait 200ms\ntouch without\n"); code != 9 || exists("without") || !strings.Contains(errs, "nothing was run") {
		t.Errorf("a script without its turn: exit %d\n%s", code, errs)
	}
	_ = holder.Process.Kill()
	_ = holder.Wait()
	inside := turn + ", wait 5s\n" + "@claim(\"name:" + filepath.Base(dir) + "turn\", wait: \"200ms\")\ntouch inside\nexit 4\n"
	if code, errs := run("inside.bsh", inside); code != 4 || !exists("inside") {
		t.Errorf("a claim inside the turn of its script: exit %d\n%s", code, errs)
	}
	for _, wrong := range []string{"", "path:", "$x", "path:$PWDX", "story:12", "a b", "x, 5m", "x, wait soon"} {
		if code, errs := run("wrong.bsh", "# One at a time: "+wrong+"\ntouch wrong\n"); code != 2 || exists("wrong") {
			t.Errorf("One at a time: %s: exit %d\n%s", wrong, code, errs)
		}
	}
	for _, wrong := range []string{"@claim(\"\")", "@claim(\"x\", wait: \"soon\")", "@claim(\"x\", \"y\")"} {
		if code, _ := run("wrong.bsh", wrong+"\ntouch no\n"); code == 0 || exists("no") {
			t.Errorf("%s: exit %d", wrong, code)
		}
	}
}

// A second process must wait even when its spelling differs from the holder's.
func TestPathClaimAliases(t *testing.T) {
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp("/tmp", "bashy-path-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	link := dir + "/alias"
	if err := os.MkdirAll(real+"/Folder/sub", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real+"/Folder/sub", link); err != nil {
		t.Fatal(err)
	}
	command := func(args ...string) *exec.Cmd {
		cmd := exec.Command(bin, args...)
		cmd.Dir = real
		cmd.Env = append(fixtureEnv(), asBashyMainEnv+"=1", "BASHY_HINTS=off", "BASHY_COORD_DIR="+real+"/claims")
		return cmd
	}
	write := func(name, body string) {
		if err := os.WriteFile(real+"/"+name, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("Folder", real+"/current"); err != nil {
		t.Fatal(err)
	}
	write("hold.bsh", "# One at a time: path:$PWD/current\nln -sfn next current || exit 1\ntouch held\nsleep 30\n")
	holder := command("hold.bsh")
	holder.Stderr = os.Stderr
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Process.Kill(); _ = holder.Wait() }()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(real + "/held"); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("holder never started")
		}
	}
	blocked := func(label string, args ...string) {
		cmd := command(args...)
		out, err := cmd.CombinedOutput()
		if err == nil || cmd.ProcessState.ExitCode() != 9 {
			t.Errorf("%s: want conflict, got %v %s", label, err, out)
		}
	}
	if dest, err := os.Readlink(real + "/current"); err != nil || dest != "next" {
		t.Fatalf("link replacement: %q, %v", dest, err)
	}
	blocked("original spelling", "claim", "path:"+real+"/current", "--", "echo", "ran")
	if dir != real {
		blocked("tmp", "claim", "path:"+dir+"/Folder", "--", "echo", "ran")
	}
	blocked("symlink", "claim", "path:"+link+"/future/file", "--", "echo", "ran")
	write("turn.bsh", "# One at a time: path:"+link+"/../, wait 100ms\necho ran\n")
	blocked("turn", "turn.bsh")
	write("decor.bsh", "@claim(\"path:alias/../future\", wait: \"100ms\")\necho ran\n")
	blocked("decorator", "decor.bsh")
	if _, err := os.Stat(real + "/folder"); err == nil {
		blocked("case", "claim", "path:"+real+"/folder", "--", "echo", "ran")
	}
}

func TestMovingRelativeClaim(t *testing.T) {
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range []string{"command", "turn", "decorator"} {
		for _, phase := range []string{"held", "queued"} {
			t.Run(entry+"/"+phase, func(t *testing.T) {
				dir := t.TempDir()
				link := filepath.Join(dir, "cur")
				if err := os.Symlink("first", link); err != nil {
					t.Fatal(err)
				}
				command := func(id string, args ...string) *exec.Cmd {
					cmd := exec.CommandContext(t.Context(), bin, args...)
					cmd.Dir = dir
					cmd.Env = append(fixtureEnv(), asBashyMainEnv+"=1", "BASHY_HINTS=off", "BASHY_EPISODE="+id, "BASHY_COORD_DIR="+dir+"/claims")
					return cmd
				}
				const hold = "touch ready; while test -f ready; do sleep 0.05; done"
				start := func(cmd *exec.Cmd, marker string) {
					t.Helper()
					cmd.Stderr = os.Stderr
					if err := cmd.Start(); err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() {
						if marker == "ready" {
							_ = os.Remove(dir + "/ready")
						} else {
							_ = cmd.Process.Kill()
						}
						_ = cmd.Wait()
					})
					for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
						if data, err := os.ReadFile(dir + "/" + marker); err == nil && (marker == "ready" || strings.Contains(string(data), "cur")) {
							break
						}
						if time.Now().After(deadline) {
							t.Fatalf("missing %s", marker)
						}
					}
				}
				marker := "ready"
				if phase == "queued" {
					start(command("blocker", "claim", "path:first", "--", "/bin/sh", "-c", hold), marker)
					marker = "claims/waiters.queue"
				}
				claim := func(id, wait, body string) *exec.Cmd {
					var script string
					switch entry {
					case "command":
						return command(id, "claim", "path:cur", "--wait", wait, "--", "/bin/sh", "-c", body)
					case "turn":
						script = "# One at a time: path:cur, wait " + wait + "\n" + body + "\n"
					case "decorator":
						script = "@claim(\"path:cur\", wait: \"" + wait + "\")\nf() { " + body + "; }\nf\n"
					}
					file := id + ".bsh"
					if err := os.WriteFile(dir+"/"+file, []byte(script), 0600); err != nil {
						t.Fatal(err)
					}
					return command(id, file)
				}
				start(claim("first", "20s", hold), marker)
				if err := os.Remove(link); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink("second", link); err != nil {
					t.Fatal(err)
				}
				late := claim("late", "200ms", "echo overlapped")
				if out, err := late.CombinedOutput(); err == nil || late.ProcessState.ExitCode() != 9 {
					t.Fatalf("want refusal, got %v %s", err, out)
				}
			})
		}
	}
}

func TestDecoratorUsesShellDirectory(t *testing.T) {
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, form := range []string{"direct", "subshell", "function"} {
		t.Run(form, func(t *testing.T) {
			root := t.TempDir()
			for _, name := range []string{"a", "b"} {
				if err := os.MkdirAll(filepath.Join(root, name, "sub"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			coordDir := filepath.Join(t.TempDir(), "claims")
			run := func(id, folder string, hold bool) *exec.Cmd {
				body := "@claim(\"path:sub\", wait: \"200ms\")\ntouch " + id + "\n"
				if hold {
					body = "@claim(\"path:sub\", wait: \"200ms\")\n{ touch " + id + "; sleep 30; }\n"
				}
				switch form {
				case "subshell":
					body = "(cd " + folder + "; " + body + ")\n"
				case "function":
					body = "f() { " + body + " }\ncd " + folder + "\nf\n"
				default:
					body = "cd " + folder + "\n" + body
				}
				file := filepath.Join(root, id+".bsh")
				if err := os.WriteFile(file, []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
				cmd := exec.Command(bin, file)
				cmd.Dir = root
				cmd.Env = append(fixtureEnv(), asBashyMainEnv+"=1", "BASHY_HINTS=off", "BASHY_EPISODE="+id, "BASHY_COORD_DIR="+coordDir)
				return cmd
			}
			holder := run("held", "a", true)
			holder.Stderr = os.Stderr
			if err := holder.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = holder.Process.Kill(); _ = holder.Wait() }()
			for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
				if _, err := os.Stat(filepath.Join(root, "a", "held")); err == nil {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("holder did not reach body")
				}
			}
			late := run("late", "a", false)
			if out, err := late.CombinedOutput(); err == nil || late.ProcessState.ExitCode() != 9 {
				t.Errorf("same directory admitted: %v %s", err, out)
			}
			other := run("other", "b", false)
			if out, err := other.CombinedOutput(); err != nil {
				t.Errorf("other directory refused: %v %s", err, out)
			}
		})
	}
}

func TestDecoratorSummary(t *testing.T) {
	out, diag, code := runBashyEntry(t, t.TempDir(), nil, "--bashsharp", "--help")
	for _, form := range []string{"@require(test ", "@ensure(test ", "@claim(", "# One at a time:"} {
		if code != 0 || !strings.Contains(out+diag, form) {
			t.Errorf("help status %d, missing %q", code, form)
		}
	}
}
