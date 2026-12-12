package main

import (
	"fmt"
	"strings"
)

func fixture(body string) string {
	// No dependency on mktemp -d: a broken mktemp must only fail its own probe.
	return `scratch=/tmp/bashy-preflight-fixture-$$
mkdir "$scratch"
trap 'rm -rf "$scratch"' EXIT
cd "$scratch"
` + body
}

const gitFixture = `/bashy git init
printf 'fixture\n' > file
/bashy git add file
/bashy git config user.name Preflight
/bashy git config user.email preflight@example.invalid
/bashy git commit -m fixture
`

const zigCache = `export ZIG_GLOBAL_CACHE_DIR="$scratch/zig-global" ZIG_LOCAL_CACHE_DIR="$scratch/zig-local"
`

func fixtureProbes() []probe {
	return []probe{
		{label: "Containerfile filesystem operations", body: fixture(`mkdir -p home opt
install -m 0755 /bashy opt/bashy
ln -s opt/bashy bashy-link
chmod 0755 opt/bashy
chown -R "$(id -u):$(id -g)" home
mv opt/bashy opt/renamed
test -x opt/renamed
rm -rf home`)},
		{label: "checksum verification", body: fixture(`printf '%s\n' fixture > member
sha256sum member > SHA256SUMS
sha256sum -c - < SHA256SUMS`)},
		{label: "release git commands", body: fixture(gitFixture + `test -z "$(/bashy git -C "$PWD" status --porcelain)"
test "$(/bashy git rev-parse --is-inside-work-tree)" = true
test -n "$(/bashy git rev-parse --short=7 HEAD)"
test -n "$(/bashy git rev-parse --abbrev-ref HEAD)"
test -n "$(/bashy git show -s --format=%cI HEAD)"
test -n "$(/bashy git log -1 --format=%H)"
test -n "$(date -d "$(/bashy git log -1 --format=%cI)" +%s)"`)},
	}
}

// The inventory supplies the command's argument words. Replace inputs and
// destinations with fixtures while leaving option words for the real parser.
func argumentProbes(calls []invocation, venue string) []probe {
	var probes []probe
	seen := map[string]bool{}
	for _, call := range calls {
		if call.venue != venue {
			continue
		}
		name, routes, args := call.command()
		var body, label string
		switch name {
		case "mktemp":
			var flags []string
			for _, arg := range args {
				if optionWord(arg) != "" {
					flags = append(flags, arg)
				}
			}
			if len(flags) == 0 {
				continue
			}
			label = "mktemp " + strings.Join(flags, " ")
			body = "result=$(" + shellArgs(append([]string{"mktemp"}, flags...)...) + " fixture.XXXXXX)\ntest -d \"$result\""
		case "tar":
			label, body = tarFixture(args)
		case "install":
			for _, arg := range args {
				flag := optionWord(arg)
				var operands string
				switch flag {
				case "-d", "--directory":
					operands = " fixture-dir\ntest -d fixture-dir"
				case "-o", "--owner":
					operands = ` "$(id -u)" /bashy installed
test -x installed`
				case "-g", "--group":
					operands = ` "$(id -g)" /bashy installed
test -x installed`
				default:
					continue
				}
				key := name + " " + flag
				if !seen[key] {
					seen[key] = true
					probes = append(probes, probe{label: call.where + ": " + key, body: fixture("install " + quote(flag) + operands)})
				}
			}
		case "cc", "c++":
			var command []string
			for index := 0; index < len(args); index++ {
				arg := args[index]
				if optionWord(arg) == "" {
					continue
				}
				command = append(command, arg)
				switch arg {
				case "-x", "-target":
					if index+1 < len(args) {
						index++
						command = append(command, args[index])
					}
				case "-o":
					index++
					command = append(command, "launcher")
				}
			}
			label = name + " " + strings.Join(command, " ")
			body = zigCache + shellArgs(append([]string{name}, command...)...)
			if len(command) != 1 || command[0] != "--version" {
				body = `printf '%s\n' 'int main(void) { return 0; }' > main.c
` + body + " main.c\n./launcher"
			}
		case "chmod", "chown", "cmp", "cut", "date", "grep", "head", "ln",
			"mkdir", "mv", "rm", "sed", "uname":
			label, body = coreutilsParserProbe(name, args)
		case "git":
			if len(routes) == 0 || venue != "image" {
				continue
			}
			switch routes[0] {
			case "checkout":
				for _, arg := range args {
					if arg == "-B" || arg == "--force-branch" {
						label = "git checkout " + arg
						body = gitFixture + "/bashy git checkout " + quote(arg) + " pinned HEAD\ntest \"$(/bashy git rev-parse --abbrev-ref HEAD)\" = pinned"
					}
				}
			case "submodule":
				label = "git " + strings.Join(args, " ")
				body = gitFixture + "/bashy git " + shellArgs(args...)
			}
		}
		if body != "" && !seen[label] {
			seen[label] = true
			probes = append(probes, probe{label: call.where + ": " + label, body: fixture(body)})
		}
	}
	return probes
}

// These applets use coreutils/tool.Parse, which parses the supplied arguments
// before honoring --help. Check its exit status and discard the help text.
// Commands with custom parsers or options whose semantics matter use fixtures.
func coreutilsParserProbe(name string, args []string) (string, string) {
	var flags []string
	for index, arg := range args {
		if arg == "--" {
			args = args[:index]
			break
		}
		if optionWord(arg) != "" {
			flags = append(flags, arg)
		}
	}
	if len(flags) == 0 {
		return "", ""
	}
	command := []string{name}
	if name == "head" && len(args[0]) > 1 && args[0][0] == '-' && args[0][1] >= '0' && args[0][1] <= '9' {
		// head rewrites the legacy count only in the first argument.
		command = append(command, args[0])
		args = args[1:]
	}
	command = append(append(command, "--help"), args...)
	return name + " " + strings.Join(flags, " "), shellArgs(command...) + " >/dev/null"
}

func tarFixture(args []string) (string, string) {
	var flags, command []string
	xz := false
	extract := false
	for index := 0; index < len(args); index++ {
		arg := args[index]
		flag := optionWord(arg)
		if flag == "" {
			continue
		}
		flags = append(flags, flag)
		command = append(command, arg)
		switch flag {
		case "-C", "--directory":
			command[len(command)-1] = flag
			command = append(command, "unpack")
			if arg == flag {
				index++
			}
		case "-f", "--file":
			command[len(command)-1] = flag
			command = append(command, "fixture.tar")
			if arg == flag {
				index++
			}
		default:
			// These release recipes put the archive operand after the entire
			// cluster. Pass the cluster unchanged to bashy tar.
			if strings.HasPrefix(flag, "-") && !strings.HasPrefix(flag, "--") {
				xz = xz || strings.Contains(flag[1:], "J")
				extract = extract || strings.Contains(flag[1:], "x")
				if strings.HasSuffix(flag, "f") {
					index++
					command = append(command, "fixture.tar")
				}
			}
		}
	}
	if len(command) == 0 {
		return "", ""
	}
	create := "-czf"
	if xz {
		create = "-cJf"
	}
	body := fmt.Sprintf("mkdir unpack\nprintf 'fixture\\n' > member\ntar %s fixture.tar member\n%s", create, shellArgs(append([]string{"tar"}, command...)...))
	if extract {
		body += "\ntest \"$(cat unpack/member)\" = fixture"
	}
	return "tar " + strings.Join(flags, " "), body
}
