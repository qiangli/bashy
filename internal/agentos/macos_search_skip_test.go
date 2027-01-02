package agentos

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/bashsharp/bashsharp/cli"
	"github.com/qiangli/bash/expand"
	"github.com/qiangli/bash/interp"
	"github.com/qiangli/bash/syntax"
)

type syntheticMacHome struct {
	home     string
	projDir  string
	binDir   string
	selfPath string
}

func newSyntheticMacHome(t *testing.T, withSpaces, lockPrivate bool, unlocked ...string) *syntheticMacHome {
	t.Helper()
	base := t.TempDir()
	user := "tester"
	if withSpaces {
		user = "test user"
	}
	home := filepath.Join(base, "Users", user)
	projDir := filepath.Join(home, "proj")
	for _, d := range []string{
		filepath.Join(projDir, "Desktop"),
		filepath.Join(home, ".bashy"),
		filepath.Join(home, ".ask"),
		filepath.Join(home, ".run"),
	} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(rel, body string) {
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("top.txt", "needle at top\n")
	write(filepath.Join("proj", "note.txt"), "needle in project\n")
	write(filepath.Join("proj", "Desktop", "keep.txt"), "needle in project Desktop\n")
	write(filepath.Join("proj", "Library"), "needle in project Library\n")
	write(filepath.Join("proj", "scan.sh"), "find \"$HOME\" -name secret.txt\n")
	write(filepath.Join("Library", "Group Containers", "secret.txt"), "needle inside Group Containers\n")

	var locked []string
	for _, name := range macosPrivateFolders {
		p := filepath.Join(home, name)
		write(filepath.Join(name, "secret.txt"), "needle inside "+name+"\n")
		keepOpen := false
		for _, u := range unlocked {
			if u == name {
				keepOpen = true
			}
		}
		if lockPrivate && !keepOpen {
			if err := os.Chmod(p, 0o000); err != nil {
				t.Fatal(err)
			}
			locked = append(locked, p)
		}
	}
	t.Cleanup(func() {
		for _, p := range locked {
			_ = os.Chmod(p, 0o700)
		}
	})

	binDir := filepath.Join(base, "bin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		t.Fatal(err)
	}
	rgPath := filepath.Join(binDir, "rg")
	const fakeRG = `#!/bin/sh
excls=""
files_only=0
pat=""
while [ $# -gt 0 ]; do
  case "$1" in
    --glob=!\*\*/?*/*) shift ;;
    --glob=!\*\*/?*) excls="$excls ${1#--glob=!**/}"; shift ;;
    --files) files_only=1; shift ;;
    -e) pat="$2"; shift 2 ;;
    --) shift; break ;;
    -*) shift ;;
    *) break ;;
  esac
done
if [ "$files_only" -eq 0 ] && [ -z "$pat" ]; then
  pat="$1"; shift
fi
if [ $# -eq 0 ] && [ "$files_only" -eq 0 ] && [ -p /dev/fd/0 ]; then
  exec /usr/bin/grep "$pat"
fi
[ $# -eq 0 ] && set -- .
set -f
prune=""
for e in $excls; do
  if [ -z "$prune" ]; then prune="-name $e"; else prune="$prune -o -name $e"; fi
done
list=$(
  for target in "$@"; do
    if [ -n "$prune" ]; then
      /usr/bin/find "$target" \( $prune \) -prune -o -type f -print || exit 1
    else
      /usr/bin/find "$target" -type f -print || exit 1
    fi
  done
) || exit 1
set +f
printf '%s\n' "$list" | while IFS= read -r f; do
  [ -z "$f" ] && continue
  if [ "$files_only" -eq 1 ]; then
    printf '%s\n' "$f"
  else
    /usr/bin/grep -H "$pat" "$f" || true
  fi
done
`
	if err := os.WriteFile(rgPath, []byte(fakeRG), 0o700); err != nil {
		t.Fatal(err)
	}
	selfPath := filepath.Join(binDir, "fake-bashy")
	const fakeSelf = "#!/bin/sh\nif [ \"$1\" = \"rg\" ]; then shift; exec \""
	if err := os.WriteFile(selfPath, []byte(fakeSelf+rgPath+"\" \"$@\"; fi\nexit 127\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return &syntheticMacHome{home: home, projDir: projDir, binDir: binDir, selfPath: selfPath}
}

func (h *syntheticMacHome) env(agent bool, extra ...string) []string {
	out := []string{
		"HOME=" + h.home,
		"USERPROFILE=" + h.home,
		"BASHY_HOME=" + filepath.Join(h.home, ".bashy"),
		"BASHY_ASK_DIR=" + filepath.Join(h.home, ".ask"),
		"XDG_RUNTIME_DIR=" + filepath.Join(h.home, ".run"),
		"BASHY_HINTS=0",
		"BASHY_ADVISOR=0",
		"BASHY_OUTPUT_REDUCE=raw",
		"PATH=" + h.binDir + ":/usr/bin:/bin",
	}
	if agent {
		out = append(out, "CLAUDECODE=1")
	}
	return append(out, extra...)
}

func runCustomMode(t *testing.T, mode, dir, script string, env []string) (string, string, int) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	posix := mode == "posix"
	cmdStr := mode != "script"
	interactive := mode == "interactive"
	opts := []interp.RunnerOption{
		interp.Interactive(interactive),
		interp.CommandString(cmdStr),
		interp.Env(expand.ListEnviron(env...)),
		interp.Dir(dir),
	}
	if posix {
		opts = append(opts, interp.Params("-o", "posix"))
	}
	opts = WireExec(opts, posix, env, strings.NewReader(""), &stdout, &stderr)
	r, err := interp.New(opts...)
	if err != nil {
		t.Fatalf("interp.New: %v", err)
	}
	name := "bashy"
	if mode == "script" {
		name = filepath.Join(dir, "scan.sh")
	}
	prog, err := syntax.NewParser().Parse(strings.NewReader(script), name)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	runErr := r.Run(context.Background(), prog)
	code := 0
	var es interp.ExitStatus
	if errors.As(runErr, &es) {
		code = int(es)
	} else if runErr != nil {
		code = 1
	}
	return stdout.String(), stderr.String(), code
}

func wantToolNotice(tool string) string {
	const all = "Desktop, Documents, Downloads, Pictures, Movies, Music, Library"
	const allHome = "~/Desktop, ~/Documents, ~/Downloads, ~/Pictures, ~/Movies, ~/Music, ~/Library"
	switch tool {
	case "find", "du":
		return "bashy: " + tool + " left out macOS private folders (" + allHome + "); name a folder explicitly (e.g. ~/Desktop) to search it"
	case "grep":
		return "bashy: grep skipped directories named " + all + " anywhere below the search roots; search a specific project folder or path directly by naming it (e.g. ~/proj or ~/Desktop)"
	case "rg", "ls":
		return "bashy: " + tool + " skipped files and directories named " + all + " anywhere below the search roots; search a specific project folder or path directly by naming it (e.g. ~/proj or ~/Desktop)"
	default:
		return ""
	}
}

func cmdTool(cmd string) string {
	for _, f := range strings.Fields(cmd) {
		if f != "command" {
			return f
		}
	}
	return ""
}

func TestMacOSSearchSkip(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS private-folder e2e runs on darwin")
	}
	lockedHome := newSyntheticMacHome(t, false, true)
	mixedHome := newSyntheticMacHome(t, false, true, "Desktop")
	openHome := newSyntheticMacHome(t, true, false)

	prevGOOS := searchSkipGOOS
	defer func() { searchSkipGOOS = prevGOOS }()

	type row struct {
		name          string
		home          *syntheticMacHome
		goos          string
		mode          string // "" (agent -c), "human", "posix", "interactive", "script", "plan-root"
		cwd           string // "home", "proj", or "/"
		cmd           string
		planTool      string
		planArgs      []string
		extraEnv      []string
		wantSkipped   bool
		wantOut       string
		wantOuts      []string
		forbidOut     string
		forbidOuts    []string
		wantErr       string
		forbidErr     string
		rerunCmd      string
		rerunWantOuts []string
	}

	cases := []row{
		// --- Left out: agent command line on macOS starting at HOME, ~, ., or / ---
		{name: "find from $HOME", home: lockedHome, cwd: "proj", cmd: `find "$HOME" -name "*.txt"`, wantSkipped: true, wantOut: "proj/note.txt"},
		{name: "find from ~", home: lockedHome, cwd: "proj", cmd: `find ~ -name "*.txt"`, wantSkipped: true, wantOut: "proj/note.txt"},
		{name: "find dot in HOME", home: lockedHome, cwd: "home", cmd: `find . -name "*.txt"`, wantSkipped: true, wantOut: "./proj/note.txt"},
		{name: "find implicit dot in HOME", home: lockedHome, cwd: "home", cmd: `find -name "*.txt"`, wantSkipped: true, wantOut: "./proj/note.txt"},
		{name: "find -- $HOME", home: lockedHome, cwd: "proj", cmd: `find -- "$HOME" -name "*.txt"`, wantSkipped: true, wantOut: "proj/note.txt"},
		{name: "grep -r from $HOME", home: lockedHome, cwd: "proj", cmd: `grep -r needle "$HOME"`, wantSkipped: true, wantOut: "proj/note.txt:needle in project"},
		{name: "grep -r implicit dot in HOME", home: lockedHome, cwd: "home", cmd: `grep -r needle`, wantSkipped: true, wantOut: "proj/note.txt:needle in project"},
		{name: "rg from $HOME via shim", home: lockedHome, cwd: "proj", cmd: `rg needle "$HOME"`, wantSkipped: true, wantOut: "proj/note.txt:needle in project"},
		{name: "rg implicit dot in HOME", home: lockedHome, cwd: "home", cmd: `rg needle`, wantSkipped: true, wantOut: "proj/note.txt:needle in project"},
		{name: "rg --files bare command", home: lockedHome, cwd: "proj", cmd: `command rg --files "$HOME"`, wantSkipped: true, wantOut: "proj/note.txt"},
		{name: "du from $HOME", home: lockedHome, cwd: "proj", cmd: `du -s "$HOME"`, wantSkipped: true, wantOut: lockedHome.home},
		{name: "du dot in HOME", home: lockedHome, cwd: "home", cmd: `du -s .`, wantSkipped: true, wantOut: "."},
		{name: "ls -laR from $HOME", home: lockedHome, cwd: "proj", cmd: `ls -laR "$HOME"`, wantSkipped: true, wantOut: "note.txt"},
		{name: "ls -R implicit dot in HOME", home: lockedHome, cwd: "home", cmd: `ls -R`, wantSkipped: true, wantOut: "note.txt"},
		{
			name: "mixed $HOME and explicit ~/Desktop leaves out other six",
			home: mixedHome, cwd: "proj", cmd: `find "$HOME" "$HOME/Desktop" -name "*.txt"`,
			wantSkipped: true, wantOut: "Desktop/secret.txt", forbidErr: "~/Desktop,",
		},
		// Root "/" start-folder rewrites (lexical check; never walks host "/")
		{name: "find from /", home: lockedHome, mode: "plan-root", cwd: "proj", planTool: "find", planArgs: []string{"/", "-name", "foo"}, wantSkipped: true, wantOut: "/Desktop"},
		{name: "find dot at /", home: lockedHome, mode: "plan-root", cwd: "/", planTool: "find", planArgs: []string{".", "-name", "foo"}, wantSkipped: true, wantOut: "/Desktop"},
		{name: "grep -r from /", home: lockedHome, mode: "plan-root", cwd: "proj", planTool: "grep", planArgs: []string{"-r", "needle", "/"}, wantSkipped: true, wantOut: "--exclude-dir=Library"},
		{name: "rg from /", home: lockedHome, mode: "plan-root", cwd: "proj", planTool: "rg", planArgs: []string{"needle", "/"}, wantSkipped: true, wantOut: "--glob=!**/Library"},
		{name: "du from /", home: lockedHome, mode: "plan-root", cwd: "proj", planTool: "du", planArgs: []string{"-s", "/"}, wantSkipped: true, wantOut: "--exclude="},
		{name: "ls -R from /", home: lockedHome, mode: "plan-root", cwd: "proj", planTool: "ls", planArgs: []string{"-R", "/"}, wantSkipped: true, wantOut: "--ignore=Library"},

		// --- Per-tool notice truth, nested Desktop + regular Library file, and named rerun ---
		{
			name: "per-tool notice and nested paths: find",
			home: lockedHome, cwd: "proj", cmd: `find "$HOME" -type f`,
			wantSkipped: true, wantErr: wantToolNotice("find"),
			wantOuts:      []string{"proj/Desktop/keep.txt", "proj/Library"},
			forbidOuts:    []string{"Desktop/secret.txt", "Library/Group Containers"},
			rerunCmd:      `find "$HOME/proj" -type f`,
			rerunWantOuts: []string{"proj/Desktop/keep.txt", "proj/Library"},
		},
		{
			name: "per-tool notice and nested paths: du",
			home: lockedHome, cwd: "proj", cmd: `du -a "$HOME"`,
			wantSkipped: true, wantErr: wantToolNotice("du"),
			wantOuts:      []string{"proj/Desktop/keep.txt", "proj/Library"},
			forbidOuts:    []string{"Desktop/secret.txt", "Library/Group Containers"},
			rerunCmd:      `du -a "$HOME/proj"`,
			rerunWantOuts: []string{"proj/Desktop/keep.txt", "proj/Library"},
		},
		{
			name: "per-tool notice and nested paths: grep -r",
			home: lockedHome, cwd: "proj", cmd: `grep -r needle "$HOME"`,
			wantSkipped: true, wantErr: wantToolNotice("grep"),
			wantOuts:      []string{"proj/note.txt:needle in project", "proj/Library:needle in project Library"},
			forbidOuts:    []string{"needle in project Desktop", "needle inside"},
			rerunCmd:      `grep -r needle "$HOME/proj"`,
			rerunWantOuts: []string{"Desktop/keep.txt:needle in project Desktop", "Library:needle in project Library"},
		},
		{
			name: "per-tool notice and nested paths: rg",
			home: lockedHome, cwd: "proj", cmd: `rg needle "$HOME"`,
			wantSkipped: true, wantErr: wantToolNotice("rg"),
			wantOuts:      []string{"proj/note.txt:needle in project"},
			forbidOuts:    []string{"needle in project Desktop", "needle in project Library", "needle inside"},
			rerunCmd:      `rg needle "$HOME/proj"`,
			rerunWantOuts: []string{"Desktop/keep.txt:needle in project Desktop", "Library:needle in project Library"},
		},
		{
			name: "per-tool notice and nested paths: ls -R",
			home: lockedHome, cwd: "home", cmd: `ls -R .`,
			wantSkipped: true, wantErr: wantToolNotice("ls"),
			wantOuts:      []string{"note.txt"},
			forbidOuts:    []string{"keep.txt", "Library", "Desktop", "secret.txt"},
			rerunCmd:      `ls -R "$HOME/proj"`,
			rerunWantOuts: []string{"keep.txt", "Library"},
		},

		// --- Stays unchanged, no notice ---
		{name: "named project find keeps proj/Desktop", home: lockedHome, cwd: "proj", cmd: `find "$HOME/proj" -type f`, wantOut: "Desktop/keep.txt"},
		{name: "named project grep -r keeps proj/Desktop", home: lockedHome, cwd: "proj", cmd: `grep -r needle "$HOME/proj"`, wantOut: "Desktop/keep.txt:needle"},
		{name: "named project rg keeps proj/Desktop", home: lockedHome, cwd: "proj", cmd: `rg needle "$HOME/proj"`, wantOut: "Desktop/keep.txt:needle"},
		{name: "named project du keeps proj/Desktop", home: lockedHome, cwd: "proj", cmd: `du -a "$HOME/proj"`, wantOut: "Desktop/keep.txt"},
		{name: "named project ls -R keeps proj/Desktop", home: lockedHome, cwd: "proj", cmd: `ls -R "$HOME/proj"`, wantOut: "keep.txt"},
		{name: "explicit ~/Desktop find", home: openHome, cwd: "proj", cmd: `find "$HOME/Desktop" -type f`, wantOut: "Desktop/secret.txt"},
		{name: "explicit quoted folder with spaces", home: openHome, cwd: "proj", cmd: `find "$HOME/Library/Group Containers" -type f`, wantOut: "Group Containers/secret.txt"},
		{name: "explicit ~/Desktop grep -r", home: openHome, cwd: "proj", cmd: `grep -r needle "$HOME/Desktop"`, wantOut: "Desktop/secret.txt:needle"},
		{name: "explicit ~/Desktop rg", home: openHome, cwd: "proj", cmd: `rg needle "$HOME/Desktop"`, wantOut: "Desktop/secret.txt:needle"},
		{name: "explicit ~/Desktop du", home: openHome, cwd: "proj", cmd: `du -a "$HOME/Desktop"`, wantOut: "Desktop/secret.txt"},
		{name: "explicit ~/Desktop ls -R", home: openHome, cwd: "proj", cmd: `ls -R "$HOME/Desktop"`, wantOut: "secret.txt"},
		{name: "non-recursive ls $HOME", home: lockedHome, cwd: "proj", cmd: `ls "$HOME"`, wantOut: "top.txt"},
		{name: "non-recursive grep file", home: lockedHome, cwd: "proj", cmd: `grep needle "$HOME/top.txt"`, wantOut: "needle at top"},
		{name: "unusual find -L", home: openHome, cwd: "proj", cmd: `find -L "$HOME" -name secret.txt`, wantOut: "Desktop/secret.txt"},
		{name: "unusual find -depth", home: openHome, cwd: "proj", cmd: `find "$HOME" -depth -name secret.txt`, wantOut: "Desktop/secret.txt"},
		{name: "unusual find -mindepth 2", home: openHome, cwd: "proj", cmd: `find "$HOME" -mindepth 2 -name secret.txt`, wantOut: "Desktop/secret.txt"},
		{name: "unusual grep -R", home: openHome, cwd: "proj", cmd: `grep -R needle "$HOME"`, wantOut: "Desktop/secret.txt:needle"},
		{name: "unusual rg -L", home: openHome, cwd: "proj", cmd: `rg -L needle "$HOME"`, wantOut: "Desktop/secret.txt:needle"},
		{name: "unusual du -L", home: openHome, cwd: "proj", cmd: `du -L -a "$HOME"`, wantOut: "Desktop/secret.txt"},
		{name: "unusual ls -RL", home: openHome, cwd: "proj", cmd: `ls -RL "$HOME"`, wantOut: "secret.txt"},
		{name: "piped stdin to rg in HOME", home: lockedHome, cwd: "home", cmd: `printf 'needle\n' | rg needle`, wantOut: "needle"},
		{name: "script file execution", home: openHome, mode: "script", cwd: "proj", cmd: `find "$HOME" -name secret.txt`, extraEnv: []string{"BASHY_AGENTIC=1"}, wantOut: "Desktop/secret.txt"},
		{name: "sourced script in -c", home: openHome, cwd: "proj", cmd: `source "$HOME/proj/scan.sh"`, wantOut: "Desktop/secret.txt"},
		{name: "human non-agent shell", home: openHome, mode: "human", cwd: "proj", cmd: `find "$HOME" -name secret.txt`, wantOut: "Desktop/secret.txt"},
		{name: "BASHY_AGENTIC=0 override", home: openHome, cwd: "proj", cmd: `find "$HOME" -name secret.txt`, extraEnv: []string{"BASHY_AGENTIC=0"}, wantOut: "Desktop/secret.txt"},
		{name: "interactive -ic shell", home: openHome, mode: "interactive", cwd: "proj", cmd: `find "$HOME" -name secret.txt`, wantOut: "Desktop/secret.txt"},
		{name: "--posix mode", home: openHome, mode: "posix", cwd: "proj", cmd: `find "$HOME" -name secret.txt`, wantOut: "Desktop/secret.txt"},
		{name: "POSIXLY_CORRECT=1", home: openHome, cwd: "proj", cmd: `find "$HOME" -name secret.txt`, extraEnv: []string{"POSIXLY_CORRECT=1"}, wantOut: "Desktop/secret.txt"},
		{name: "set -o posix", home: openHome, cwd: "proj", cmd: `set -o posix; find "$HOME" -name secret.txt`, wantOut: "Desktop/secret.txt"},
		{name: "Linux unchanged", home: openHome, goos: "linux", cwd: "proj", cmd: `find "$HOME" -name secret.txt`, wantOut: "Desktop/secret.txt"},
		{name: "Windows unchanged", home: openHome, goos: "windows", cwd: "proj", cmd: `find "$HOME" -name secret.txt`, wantOut: "Desktop/secret.txt"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			searchSkipGOOS = "darwin"
			if tc.goos != "" {
				searchSkipGOOS = tc.goos
			}
			t.Setenv("BASHY_SELF", tc.home.selfPath)
			dir := tc.home.projDir
			if tc.cwd == "home" {
				dir = tc.home.home
			} else if tc.cwd == "/" {
				dir = "/"
			}

			if tc.mode == "plan-root" {
				gotArgs, notice := rewriteMacOSSearch(tc.planTool, tc.planArgs, dir, tc.home.home, nil)
				joined := strings.Join(gotArgs, " ")
				if tc.wantSkipped {
					if want := wantToolNotice(tc.planTool); notice != want {
						t.Fatalf("want skip notice %q, got %q", want, notice)
					}
					if !strings.Contains(joined, tc.wantOut) {
						t.Fatalf("rewritten args %q missing %q", joined, tc.wantOut)
					}
				} else if notice != "" || len(gotArgs) != 0 {
					t.Fatalf("expected unchanged, got args=%v notice=%q", gotArgs, notice)
				}
				return
			}

			agent := tc.mode != "human"
			env := tc.home.env(agent, tc.extraEnv...)
			runSession := func(cmd string) (string, string, int) {
				var stdout, stderr bytes.Buffer
				devNull, err := os.Open(os.DevNull)
				if err != nil {
					t.Fatal(err)
				}
				defer devNull.Close()
				c := cli.RunSessionCommandWithConfig(
					context.Background(),
					cli.SessionIO{Command: cmd, Dir: dir, Env: env, Stdin: devNull, Stdout: &stdout, Stderr: &stderr},
					cli.SessionConfig{WireExec: WireSessionExec(false), Preamble: func() string { return PreambleFor(agent) }},
				)
				return stdout.String(), stderr.String(), c
			}
			var out, errOut string
			var code int
			switch tc.mode {
			case "", "human":
				out, errOut, code = runSession(tc.cmd)
			default:
				out, errOut, code = runCustomMode(t, tc.mode, dir, tc.cmd, env)
			}

			if code != 0 {
				t.Fatalf("exit=%d\nstdout:\n%s\nstderr:\n%s", code, out, errOut)
			}
			if tc.wantOut != "" && !strings.Contains(out, tc.wantOut) {
				t.Errorf("stdout missing %q:\n%s", tc.wantOut, out)
			}
			for _, w := range tc.wantOuts {
				if !strings.Contains(out, w) {
					t.Errorf("stdout missing %q:\n%s", w, out)
				}
			}
			if tc.forbidOut != "" && strings.Contains(out, tc.forbidOut) {
				t.Errorf("stdout unexpectedly contained %q:\n%s", tc.forbidOut, out)
			}
			for _, f := range tc.forbidOuts {
				if strings.Contains(out, f) {
					t.Errorf("stdout unexpectedly contained %q:\n%s", f, out)
				}
			}
			if tc.wantSkipped {
				trimmed := strings.TrimRight(errOut, "\n")
				if trimmed == "" || strings.Count(trimmed, "\n") != 0 {
					t.Errorf("want exactly 1 stderr notice line, got %q", errOut)
				}
				want := tc.wantErr
				if want == "" && tc.forbidErr == "" {
					want = wantToolNotice(cmdTool(tc.cmd))
				}
				if want != "" && trimmed != want {
					t.Errorf("want stderr notice %q, got %q", want, trimmed)
				} else if want == "" && (!strings.Contains(errOut, "left out macOS private folders") || !strings.Contains(errOut, "name a folder explicitly")) {
					t.Errorf("unexpected stderr notice: %q", errOut)
				}
				if tc.forbidErr != "" && strings.Contains(errOut, tc.forbidErr) {
					t.Errorf("stderr unexpectedly contained %q: %q", tc.forbidErr, errOut)
				}
			} else if errOut != "" {
				t.Errorf("want empty stderr (no notice), got %q", errOut)
			}
			if tc.rerunCmd != "" {
				rOut, rErr, rCode := runSession(tc.rerunCmd)
				if rCode != 0 || rErr != "" {
					t.Fatalf("named rerun exit=%d stderr=%q\nstdout:\n%s", rCode, rErr, rOut)
				}
				for _, w := range tc.rerunWantOuts {
					if !strings.Contains(rOut, w) {
						t.Errorf("named rerun stdout missing %q:\n%s", w, rOut)
					}
				}
			}
		})
	}
}
