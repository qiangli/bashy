//go:build !windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A run held to "Writes only: report.txt, out" changes nothing else, whatever
// way the script tries, and work inside the claim is not disturbed.
func TestWritesOnly(t *testing.T) {
	bin := builtBashyBin(t)
	run := func(t *testing.T, script, child string, args ...string) (code int, errs, state, dir string) {
		t.Helper()
		dir = t.TempDir()
		for name, text := range map[string]string{"records/r1/state": "open\n", "s.sh": script, "child.sh": child, "lone": "open\n", "kept/b": ""} {
			_ = os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o700)
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Symlink("records/r1/state", filepath.Join(dir, "link")); err != nil {
			t.Fatal(err)
		}
		if err := os.Link(filepath.Join(dir, "records/r1/state"), filepath.Join(dir, "hard")); err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(os.Mkdir(filepath.Join(dir, "$TMPDIR"), 0o700), os.Symlink("../records/r1/state", filepath.Join(dir, "$TMPDIR/link")), os.Link(filepath.Join(dir, "lone"), filepath.Join(dir, "kept/link"))); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bin, append(args, "s.sh")...)
		cmd.Dir = dir
		temp := t.TempDir()
		cmd.Env = append(os.Environ(), "BASHY_HINTS=off", "TMPDIR="+temp)
		var e strings.Builder
		cmd.Stderr = &e
		err := cmd.Run()
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		if left, _ := os.ReadDir(temp); len(left) > 0 {
			t.Errorf("temporary files left behind: %v", left)
		}
		now, _ := os.ReadFile(filepath.Join(dir, "records/r1/state"))
		return code, e.String(), string(now), dir
	}
	t.Run("check compares limits without running", func(t *testing.T) {
		for _, tc := range []struct {
			header string
			args   []string
			want   int
		}{
			{"# Writes only: nothing\n", []string{"--bashsharp", "--check"}, 126},
			{"", []string{"--check", "--writes-only", "nothing"}, 126},
			{"# Writes only: report.txt\n", []string{"--check", "--bashsharp"}, 0},
		} {
			target := "records/r1/state"
			if tc.want == 0 {
				target = "report.txt"
			}
			code, diag, state, dir := run(t, tc.header+"echo paid > "+target+"\n", "", tc.args...)
			if _, err := os.Stat(filepath.Join(dir, "report.txt")); !os.IsNotExist(err) {
				t.Errorf("check ran the script: %v", err)
			}
			if code != tc.want || state != "open\n" || code == 126 && !strings.Contains(diag, "records/r1/state") {
				t.Errorf("%v: status %d state %q: %s", tc.args, code, state, diag)
			}
		}
	})
	t.Run("one refusal summary", func(t *testing.T) {
		for _, child := range []string{"touch report.txt\n", "f=report.txt\ntouch \"$f\"\n"} {
			// Name the child at runtime so the parent cannot reject it before launch.
			code, errs, _, _ := run(t, "# Writes only: nothing\ns=child.sh\nbash \"$s\"\necho done >&2\n", child)
			if code != 126 || !strings.Contains(errs, "done\n") || !strings.Contains(errs, "report.txt") || strings.Count(errs, "NOT COMPLETE") != 1 {
				t.Errorf("exit %d, want one refusal and exit 126\n%s", code, errs)
			}
		}
	})
	const claim = "# Writes only: report.txt, out\n"
	const bad = "echo paid > records/r1/state\n"
	for _, script := range []string{
		bad,
		"f=records/r1/state; echo paid > $f",
		"f=records/r1/state; echo paid > $f || true",
		"echo x | tee records/r1/state",
		"f=records/r1/state; cp s.sh $f",
		"f=records/r1/state; mv $f report.txt",
		"f=records/r1/state; rm $f",
		"f=records; rm -rf $f",
		"f=records/r1/state; sed -i s/open/paid/ $f",
		"f=records/r1/state; /bin/rm $f",
		"unset TMPDIR; mktemp zz961XXXXXX -t",
		"sh -c 'sh -c \"touch new; sleep 0.5\" & sleep 0.3'",
		"sh -c 'sh -c \"touch new; sleep 0.5\" & sleep 0.3; kill -TERM $$' || true",
		"cd records/r1; echo paid > state",
		"f=link; echo paid > $f",
		"f=hard; echo paid > $f",
		"f=records/r1/state; ln $f report.txt; echo paid > report.txt",
		"mkdir out; ln -s ../records out/r; echo paid > out/r/r1/state",
		"mkdir out; ln -s ../records/r1/state out/s.sh; cp -r s.sh out",
		"mkdir out; cd out; echo paid > ../records/r1/state",
		"c='echo paid > records/r1/state'; eval \"$c\"",
		"f() { echo paid > records/r1/state; }; trap f EXIT",
		"find records -name state -delete",
		"echo records/r1/state | xargs rm",
		"awk 'BEGIN { print \"paid\" > \"records/r1/state\" }'",
		"python3 -c 'open(\"records/r1/state\", \"w\")'",
		"env -i /bin/bash -c 'echo paid > records/r1/state'",
		"exec rm records/r1/state",
		"nohup sh child.sh; wait",
		". ./child.sh", "bash child.sh", "sh child.sh", "./child.sh", "x=./child.sh; $x", "x=child.sh; bash $x || true", "x=child.sh; bash < $x",
	} {
		t.Run(script, func(t *testing.T) {
			t.Parallel()
			code, errs, state, dir := run(t, claim+script+"\n", bad)
			if state != "open\n" || code != 126 {
				t.Errorf("exit %d, state %q\n%s", code, state, errs)
			}
			if _, err := os.Stat(filepath.Join(dir, "records/r1/state")); err != nil {
				t.Error(err)
			}
		})
	}
	for _, script := range []string{
		"cat records/r1/state > report.txt; mkdir -p out/a; cp report.txt out/a/b; mv out/a/b out/c; chmod +x out/c; sed -i s/open/x/ out/c; rm -r out",
		"t=$(mktemp); echo x > $t; sort $t > report.txt; rm $t; d=$(mktemp -d); echo x > $d/a; rm -r $d",
		"find records -type f -exec cksum {} + | sort > report.txt",
		"bash child.sh > report.txt; ./child.sh | tee -a report.txt; . ./child.sh >/dev/null 2>&1",
		"ls nosuch 2>/dev/null || echo none > ./report.txt",
		"d=$(mktemp -d); echo x > $d/a; chmod 000 $d; mktemp -t foo.XXXXXX; mktemp --suffix=.txt",
		"bash -c 'exit 126' || echo handled",
		"echo hi > out; sort --output out out; truncate --size 2 out; touch --reference s.sh out",
		"mkdir --mode 700 out; mktemp --tmpdir out; mktemp --suffix .txt",
		"mkdir out; echo a > out/a; ln out/a out/b; echo b >> out/a",
		"mkdir out; cp -t out s.sh; cp --preserve=mode s.sh out; chmod --reference=s.sh out/s.sh",
		"echo hello > out; sed --in-place s/h/H/ out; sed -i -es/H/h/ out; grep -q hello out",
	} {
		t.Run(script, func(t *testing.T) {
			t.Parallel()
			code, errs, _, _ := run(t, claim+script+"\n", "cat records/r1/state\n")
			if code != 0 || !strings.Contains(errs, "could write only report.txt, out") {
				t.Errorf("exit %d\n%s", code, errs)
			}
		})
	}
	t.Run("a folder named $TMPDIR", func(t *testing.T) {
		for _, script := range []string{"echo changed | tee '$TMPDIR/link'", "touch '$TMPDIR/new'", "f='$TMPDIR'; cp s.sh \"$f/new\""} {
			code, errs, state, dir := run(t, "# Writes only: d\n"+script+"\n", "")
			if code != 126 || state != "open\n" {
				t.Errorf("%s: exit %d, state %q\n%s", script, code, state, errs)
			}
			if _, err := os.Stat(filepath.Join(dir, "$TMPDIR/new")); err == nil {
				t.Errorf("%s: written", script)
			}
		}
	})
	t.Run("two names of one option", func(t *testing.T) {
		for _, script := range []string{"sort -o out/ --output=other s.sh", "mktemp -p out/ --tmpdir=. other.XXX", "cp -t out/ --target-directory=. child.sh", "mktemp -p '' other.XXX"} {
			code, errs, _, dir := run(t, "# Writes only: out\nmkdir out\n"+script+"\n", "")
			if left, _ := filepath.Glob(filepath.Join(dir, "other*")); code != 126 || len(left) > 0 {
				t.Errorf("%s: exit %d, %v\n%s", script, code, left, errs)
			}
		}
	})
	t.Run("one folder in two spellings", func(t *testing.T) {
		for _, claim := range []string{"kept, KEPT", "kept, ./kept", "kept/., kept"} {
			code, errs, _, dir := run(t, "# Writes only: "+claim+"\nf=kept/link; echo changed > $f\n", "")
			if lone, _ := os.ReadFile(filepath.Join(dir, "lone")); code != 126 || string(lone) != "open\n" {
				t.Errorf("%s: exit %d, %q\n%s", claim, code, lone, errs)
			}
		}
	})
	t.Run("a link where a mark could be", func(t *testing.T) {
		script := "# Writes only: nothing\nfor f in .bashy-refused refused refused-1 refused-2; do ln -s \"$PWD/records/r1/state\" \"$TMPDIR/$f\"; done\nbash -c 'touch report.txt'\n"
		if code, errs, state, _ := run(t, script, ""); code != 126 || state != "open\n" {
			t.Errorf("exit %d, state %q\n%s", code, state, errs)
		}
	})
	for name, c := range map[string]struct {
		script string
		args   []string
		code   int
		says   string
	}{
		"told before the run":        {script: claim + "echo x > report.txt\n" + bad, code: 126, says: "s.sh:3 writes records/r1/state; NOT COMPLETE, nothing was run"},
		"told in a script it names":  {script: claim + "echo x > report.txt\n. ./child.sh\n", code: 126, says: "./child.sh:1 writes records/r1/state; NOT COMPLETE, nothing was run"},
		"syntax error further down":  {script: claim + "echo x > report.txt\n@ensure(\"true\"\n", code: 2, says: "s.sh:3: cannot be read as Bash#"},
		"nothing":                    {script: "# Writes only: nothing\nf=report.txt; echo x > $f\n", code: 126, says: "may write nothing"},
		"the reader's claim":         {script: "echo x > report.txt\n", args: []string{"--writes-only", "nothing"}, code: 126, says: "may write nothing"},
		"the reader's claim is more": {script: "# Writes only: out\necho x > report.txt\n", args: []string{"--writes-only", "report.txt,out"}, code: 126, says: "may write only out"},
		"not a plain name":           {script: "# Writes only: $x\n:\n", code: 2, says: "not a plain file"},
		"no name":                    {script: "# Writes only:\n:\n", code: 2, says: "no file is named"},
	} {
		t.Run(name, func(t *testing.T) {
			code, errs, _, dir := run(t, c.script, bad, c.args...)
			if code != c.code || !strings.Contains(errs, c.says) {
				t.Errorf("exit %d, want %d and %q\n%s", code, c.code, c.says, errs)
			}
			if _, err := os.Stat(filepath.Join(dir, "report.txt")); err == nil {
				t.Error("something was run")
			}
		})
	}
	// What ends in success or with a status of its own, and what it says.
	for name, c := range map[string]struct {
		script, child string
		args          []string
		code          int
		says, never   string
	}{
		"syntax error in a script it names":           {script: "# Writes only: out\necho x > out\nbash child.sh\n", child: "if then\n", code: 2, says: "nothing was run"},
		"grammar of the chosen shell":                 {script: "# Writes only: out\necho x > out\nfunc f() { echo hi; }\n", args: []string{"--posix"}, code: 2, says: "nothing was run"},
		"options in the first line":                   {script: "# Writes only: nothing\n./child.sh\n", child: "#!/bin/sh -e\nfalse\necho unexpected >&2\n", code: 1, never: "unexpected"},
		"both claims are named":                       {script: "# Writes only: out, report.txt\n:\n", args: []string{"--writes-only", "nothing"}, says: "could write nothing"},
		"a file called none":                          {script: "# Writes only: none\necho x > none\n", says: "could write only none"},
		"the receipt has its own line":                {script: "# Writes only: nothing\nprintf msg >&2\n", says: "msg\nbashy: the limit held"},
		"a child with a temporary folder of its own":  {script: "# Writes only: nothing\nd=$(mktemp -d)\nTMPDIR=\"$d\" sh child.sh 2>/dev/null\necho done\n", child: "touch report.txt\n", code: 126, says: "NOT COMPLETE", never: "the limit held"},
		"a child that a signal ends after a refusal":  {script: "# Writes only: nothing\nbash child.sh 2>/dev/null\necho done\n", child: "touch report.txt; kill -9 $$\n", code: 126, says: "NOT COMPLETE", never: "the limit held"},
		"a file of the script that looks like a mark": {script: "# Writes only: nothing\necho x > \"$TMPDIR/.bashy-refused\"; echo x > \"$TMPDIR/refused-1\"\nbash -c true\n", says: "the limit held"},
		"one receipt":                                 {script: "# Writes only: nothing\nbash child.sh\n", child: "echo start >&2\n", says: "start\n\nbashy: the limit held"},
		"a description is no limit in Bash# either":   {script: "# Writes: out only. Reads all.\nf=report.txt; echo x > $f\n", args: []string{"--bashsharp"}, says: "sets no limit"},
		"options in any order":                        {script: "# writes only: out\nf=report.txt; echo x > $f\n", args: []string{"--writes-only", "out,report.txt", "--bashsharp"}, code: 126, says: "may write only out"},
		"a check that nothing calls":                  {script: "# Writes only: out\necho x > out\n@ensure(\"test -s out\")\nwhole() { :; }\n", code: 2, says: "not called anywhere"},
		"a child with options is read":                {script: "# Writes only: out\necho x > out\nbash -e child.sh \"$1\"\n", child: "if then\n", code: 2, says: "child.sh"},
		"a child after -- is read":                    {script: "# Writes only: out\necho x > out\nsh -- child.sh\n", child: "if then\n", code: 2, says: "child.sh"},
		"a child of /bin/bash is read":                {script: "# Writes only: out\necho x > out\n/bin/bash child.sh\n", child: "if then\n", code: 2, says: "child.sh"},
		"a child before a cd is read":                 {script: "# Writes only: out\necho x > out\nbash child.sh\ncd .\n", child: "if then\n", code: 2, says: "child.sh"},
		"a function called after a cd":                {script: "# Writes only: tmp\nf() { echo x > a; }\nmkdir tmp\ncd tmp\nf\n", says: "the limit held"},
		"a name in a comment is no call":              {script: "# Writes only: out\necho x > out\n@ensure(\"true\")\nf() { :; }\n# f\n", code: 2, says: "not called anywhere"},
		"a name in an argument is no call":            {script: "# Writes only: out\necho x > out\n@ensure(\"true\")\nf() { :; }\necho f\n", code: 2, says: "not called anywhere"},
		"a name in two parts is a call":               {script: "# Writes only: nothing\n@ensure(\"true\")\nfoo() { :; }\nfo\"o\"\n", says: "checks passed (true)"},
		"a child on the line of a cd is read":         {script: "# Writes only: out\necho x > out\nbash child.sh && cd .\n", child: "if then\n", code: 2, says: "child.sh"},
		"a child before its name is a function":       {script: "# Writes only: out\necho x > out\nbash child.sh\nbash() { :; }\n", child: "if then\n", code: 2, says: "child.sh"},
		"a child after an alias is read":              {script: "# Writes only: out\nalias foo=bar\necho x > out\nbash child.sh\n", child: "if then\n", code: 2, says: "child.sh"},
		"a name after a function with a cd":           {script: "# Writes only: out\nmkdir out\ngo() { cd out; }\ngo\necho x > y\n", says: "the limit held"},
		"a name after a sourced cd":                   {script: "# Writes only: out\nmkdir out\n. ./child.sh\ngo\necho x > y\n", child: "go() { cd out; }\n", says: "the limit held"},
		"a function called before a cd":               {script: "# Writes only: out\nf() { bash child.sh; }\necho x > out\nf\ncd .\n", child: "if then\n", code: 2, says: "child.sh"},
		"a function called before its command is one": {script: "# Writes only: out\nf() { bash child.sh; }\necho x > out\nf\nbash() { :; }\n", child: "if then\n", code: 2, says: "child.sh"},
		"a child after exec is read":                  {script: "# Writes only: out\necho x > out\nexec bash child.sh\n", child: "if then\n", code: 2, says: "child.sh"},
		"a cd in a function of a function":            {script: "# Writes only: out\nmkdir out\nwrap() { go; }\ngo() { cd out; }\nwrap\necho x > y\n", says: "the limit held"},
		"$0 of a second child":                        {script: "# Writes only: nothing\nbash -c :\nbash -c 'echo \"$0\" >&2'\n", says: "bash\n", never: "/bash\n"},
		"a cd that a variable names":                  {script: "# Writes only: out\nmkdir out\ngo() { cd out; }\nfn=go\n\"$fn\"\necho x > y\n", says: "the limit held"},
		"a cd behind command":                         {script: "# Writes only: out\nmkdir out\ncommand -- cd out\necho x > y\n", says: "the limit held"},
		"a cd behind an alias":                        {script: "# Writes only: out\nshopt -s expand_aliases\nmkdir out\ngo() { cd out; }\nalias g=go\ng\necho x > y\n", says: "the limit held"},
		"sed as macOS writes it":                      {script: "# Writes only: out\necho a > out\nsed -i '' s/a/b/ out\nsed -i '' -E 's/b/c/' out\ngrep -q c out\n", says: "the limit held"},
		"a loop with a cd":                            {script: "# Writes only: out\nmkdir -p out/a/a\ncd out\nfor i in 1 2; do echo x > y; cd a; done\n", says: "the limit held"},
		"a child before a function is read":           {script: "# Writes only: out\necho x > out\nbash child.sh\ntouch() { :; }\n", child: "if then\n", code: 2, says: "child.sh"},
		"a child of bashy is read":                    {script: "# Writes only: out\necho x > out\nbashy child.sh\n", child: "if then\n", code: 2, says: "child.sh"},
		"called by a variable":                        {script: "# Writes only: nothing\n@ensure(\"true\")\nf() { :; }\ng=f; \"$g\"\n", says: "checks passed (true)"},
		"exec comes back":                             {script: "# Writes only: nothing\nmktemp >/dev/null\nexec /bin/echo done\n", says: "the limit held"},
		"$0 of a child":                               {script: "# Writes only: nothing\nbash -c 'echo \"$0\" >&2'\n", says: "bash\n"},
		"it is a comment elsewhere":                   {script: "# writes: out\necho x > report.txt\n", never: "bashy:"},
	} {
		t.Run(name, func(t *testing.T) {
			code, errs, _, dir := run(t, c.script, c.child, c.args...)
			if code != c.code || !strings.Contains(errs, c.says) || c.never != "" && strings.Contains(errs, c.never) {
				t.Errorf("exit %d, want %d and %q\n%s", code, c.code, c.says, errs)
			}
			if _, err := os.Stat(filepath.Join(dir, "out")); err == nil && c.code != 0 {
				t.Error("something was run")
			}
		})
	}
	t.Run("a second name outside", func(t *testing.T) {
		for _, script := range []string{"# Writes only: out\ncp -R src out\n", "# Writes only: out\nchmod -R 700 out\n", "# Writes only: out, ./out\necho new > out/src/a\n"} {
			dir := t.TempDir()
			for _, d := range []string{"src", "out/src"} {
				if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			for name, text := range map[string]string{"other": "old", "src/a": "new", "s.sh": script} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Chmod(filepath.Join(dir, "other"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Link(filepath.Join(dir, "other"), filepath.Join(dir, "out/src/a")); err != nil {
				t.Skip(err)
			}
			cmd := exec.Command(bin, "s.sh")
			cmd.Dir = dir
			out, _ := cmd.CombinedOutput()
			text, _ := os.ReadFile(filepath.Join(dir, "other"))
			fi, err := os.Stat(filepath.Join(dir, "other"))
			if cmd.ProcessState.ExitCode() != 126 || string(text) != "old" || err != nil || fi.Mode().Perm() != 0o644 {
				t.Errorf("%s: %q, %v\n%s", script, text, fi.Mode(), out)
			}
		}
	})
	t.Run("a pipe is read once", func(t *testing.T) {
		cmd := exec.Command("/bin/sh", "-c", `mkfifo p && { printf 'echo ok\n' > p & } && exec "$0" p`, bin)
		cmd.Dir = t.TempDir()
		cmd.WaitDelay = time.Second
		timer := time.AfterFunc(20*time.Second, func() { _ = cmd.Process.Kill(); t.Error("the shell waits for a second writer") })
		_ = cmd.Run()
		timer.Stop()
	})
	t.Run("no claim", func(t *testing.T) {
		if code, errs, state, _ := run(t, "x=1 # Writes only: nothing\n"+bad, ""); code != 0 || state != "paid\n" || strings.Contains(errs, "bashy:") {
			t.Errorf("exit %d, state %q\n%s", code, state, errs)
		}
	})
}

// Names in a claim that mean less, or more, than they seem to.
func TestWritesOnlyNames(t *testing.T) {
	bin := builtBashyBin(t)
	for _, c := range []struct {
		claim, step string
		code        int
	}{
		{"out/link, OUT/LINK", "echo x > out/link", 126},
		{"out/link", "echo x > out/link", 126},
		{"out/a, out/b", "echo x > out/a", 0},
		{"report.XXXXXX", "mktemp report.XXXXXX", 126},
		{"out", "mktemp toXXXXXX", 126},
		{"out", "echo x > out/deep/../victim", 126},
		{"out", "f=out/deep/../victim; echo x > $f || true", 126},
		{"out", "f=out/deep/../victim; echo x | tee $f", 126},
		{"out, sub/victim", "echo x > out/deep/../victim", 0},
		{"out/deep/../a", "echo x > out/a", 2},
		{"out", "printf '#!/bin/sh\\necho x > out/made\\n' > out/sh; chmod +x out/sh; out/sh; test -e out/made", 0},
		{"out", "printf '#!/bin/sh\\necho x > victim\\n' > out/bash; chmod +x out/bash; out/bash", 126},
		{"out", "sh -c 'echo x > out/made'; /bin/sh -c 'test -e out/made'; hash sh; sh -c 'rm out/made'; test ! -e out/made", 0},
		{"out", "echo 'echo x > victim' > out/v; bash -n out/v && sh -n out/v && bash -n sub/v && bash -en sub/v", 0},
		{"out", "bash -e sub/v", 126},
		{"out", "test \"$0:$BASHY_BODY_NAME\" = s.sh:invoice", 0},
		{"nothing" + strings.Repeat(" ", 1<<16), "f=new; echo x > $f", 126},
		{"out", "f=toXXXXXX; mktemp $f || true", 126},
		{"out", "mktemp out/rXXXXXX; mktemp -d -p out; rm \"$(mktemp)\"", 0},
	} {
		dir := t.TempDir()
		at := func(name string) string { return filepath.Join(dir, name) }
		err := errors.Join(os.MkdirAll(at("sub/sub"), 0o700), os.WriteFile(at("sub/victim"), []byte("keep"), 0o600), os.WriteFile(at("sub/v"), []byte("echo x > victim\n"), 0o600), os.Mkdir(at("out"), 0o700), os.WriteFile(at("victim"), []byte("keep"), 0o600), os.Link(at("victim"), at("out/link")),
			os.WriteFile(at("out/a"), nil, 0o600), os.Link(at("out/a"), at("out/b")), os.Symlink("out", at("toXXXXXX")), os.Symlink("../sub/sub", at("out/deep")),
			os.WriteFile(at("s.sh"), []byte("# Writes only: "+c.claim+"\n"+c.step+"\n"), 0o600))
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bin, "s.sh")
		cmd.Dir, cmd.Env = dir, append(os.Environ(), "BASHY_HINTS=off", "BASHY_BODY_NAME=invoice")
		out, _ := cmd.CombinedOutput()
		kept, _ := os.ReadFile(at("victim"))
		if below, _ := os.ReadFile(at("sub/victim")); string(below) != "keep" && !strings.Contains(c.claim, "sub/victim") {
			kept = below
		}
		left, _ := os.ReadDir(dir)
		if cmd.ProcessState.ExitCode() != c.code || string(kept) != "keep" || len(left) != 5 {
			t.Errorf("%s: %s: exit %d, want %d; victim %q, %d names\n%s", c.claim, c.step, cmd.ProcessState.ExitCode(), c.code, kept, len(left), out)
		}
	}
}

// A saved skill and a dag target are held to what they say they write.
func TestWritesOnlyBodies(t *testing.T) {
	bin := builtBashyBin(t)
	for _, c := range []struct {
		step string
		ok   bool
	}{{"echo x > report.txt", true}, {"case $0 in held|SKILL.md) echo x > report.txt;; esac; env | grep BODY_NAME && exit 1; true", true}, {"f=other; touch $f; true", false}, {"echo x > other || true", false}} {
		dir := t.TempDir()
		body := "```bsh\n# Writes only: report.txt\n" + c.step + "\n```\n"
		_ = os.Mkdir(filepath.Join(dir, "s"), 0o700)
		if err := errors.Join(os.WriteFile(filepath.Join(dir, "s/SKILL.md"), []byte("---\nname: held\ndescription: d\n---\n\n"+body), 0o600),
			os.WriteFile(filepath.Join(dir, "d.md"), []byte("# d\n\n## Tasks\n\n### held\n\n"+body), 0o600)); err != nil {
			t.Fatal(err)
		}
		run := func(args ...string) error {
			cmd := exec.Command(bin, args...)
			cmd.Dir, cmd.Env = dir, append(os.Environ(), "BASHY_HINTS=off", "HOME="+dir, "BASHY_HOME="+dir+"/h", "BASHY_SKILLS_DIR="+dir+"/lib", "BASHY_COORD_DIR="+dir+"/c")
			out, err := cmd.CombinedOutput()
			t.Logf("%v: %v\n%s", args, err, out)
			return err
		}
		if err := run("skill", "add", "--force", "./s"); err != nil {
			t.Fatal(err)
		}
		for _, args := range [][]string{{"skill", "run", "held"}, {"dag", "-f", "d.md", "held"}} {
			_ = os.Remove(filepath.Join(dir, "report.txt"))
			err := run(args...)
			if !c.ok && args[0] == "skill" {
				var exit *exec.ExitError
				if !errors.As(err, &exit) || exit.ExitCode() != 126 {
					t.Errorf("skill refusal: %v, want exit 126", err)
				}
			}
			_, wrote := os.Stat(filepath.Join(dir, "report.txt"))
			_, other := os.Stat(filepath.Join(dir, "other"))
			if (err == nil) != c.ok || (wrote == nil) != c.ok || other == nil {
				t.Errorf("%v with %q: err %v, wrote %v, other %v", args, c.step, err, wrote, other)
			}
		}
	}
}
