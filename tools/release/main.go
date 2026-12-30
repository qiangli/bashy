// Command release is the Go release glue: the local dist builder/packager,
// the local security receipt, and the release-asset checks that used to be
// Python (scripts/dist.py, scripts/dist_package.py,
// scripts/local-release-evidence.py and the heredocs in the release scripts).
//
// Run it through scripts/go-tool.sh, which caches the build:
//
//	scripts/go-tool.sh release dist [--repo DIR] [--inputs FILE] [--dist DIR] [--plan] ...
//	scripts/go-tool.sh release evidence collect|verify RECEIPT [options]
//	scripts/go-tool.sh release verify-archives DISTDIR
//	scripts/go-tool.sh release notary-status NOTARY_RESULT.json
//	scripts/go-tool.sh release host-manifest PATH SOURCE_SHA ARCH SHA256
//	scripts/go-tool.sh release draft-check DRAFT.json COMMIT
package main

import (
	"fmt"
	"os"
	"strings"
)

const usage = `usage: release COMMAND [ARGS...]

commands:
  yoke-pack         build and sign the empty pack from yoke HEAD
  yoke-check        verify it against the published checksum module
  closure           preload or verify release tools and database
  dist              build/package the local release candidate (was scripts/dist.py)
  evidence          collect or verify the local security receipt (was scripts/local-release-evidence.py)
  windows-qa-binary write bashy.exe from a candidate ZIP to stdout for native QA
  verify-archives   check product members of every release archive in DISTDIR
  notary-status     require an Accepted Apple notarization result
  host-manifest     write the engine-enabled Linux host asset manifest
  limits            check release binary size (+2%) and native startup time
  evidence-note     store the reviewed receipt as a Git note and print the notes commit
  push-atomic       push SHA:REF pairs to origin in one Git transaction
  draft-check       verify the reviewed draft release and extract its notes
`

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	switch args[0] {
	case "yoke-pack", "yoke-check":
		if err := yokeRelease(args); err != nil {
			return fail(args[0], err)
		}
		return 0
	case "evidence-note", "push-atomic":
		if err := releaseRefs(args); err != nil {
			return fail(args[0], err)
		}
		return 0
	case "closure":
		if err := distClosure(args[1:]); err != nil {
			return fail("closure", err)
		}
		return 0
	case "dist":
		return mainDist(args[1:])
	case "evidence":
		return mainEvidence(args[1:])
	case "windows-qa-binary":
		if len(args) != 2 {
			fmt.Fprintln(os.Stderr, "usage: release windows-qa-binary ZIP")
			return 2
		}
		if err := windowsQABinary(args[1], os.Stdout); err != nil {
			return fail(args[0], err)
		}
		return 0
	case "verify-archives":
		return mainVerifyArchives(args[1:])
	case "notary-status":
		return mainNotaryStatus(args[1:])
	case "host-manifest":
		return mainHostManifest(args[1:])
	case "limits":
		return mainLimits(args[1:])
	case "draft-check":
		return mainDraftCheck(args[1:])
	case "-h", "--help", "help":
		fmt.Print(usage)
		return 0
	}
	fmt.Fprintf(os.Stderr, "release: unknown command %q\n%s", args[0], usage)
	return 2
}

// fail reports err the way an uncaught Python exception ended the old
// scripts: a message on stderr and exit status 1.
func fail(prefix string, err error) int {
	fmt.Fprintf(os.Stderr, "%s: %s\n", prefix, err)
	return 1
}

// argParser is the small argparse subset the release commands use:
// --name VALUE, --name=VALUE, boolean flags, repeatable options, positionals
// and --.
type argParser struct {
	prog, usage string
	values      map[string]*string
	lists       map[string]*[]string
	flags       map[string]*bool
}

func newArgParser(prog, usage string) *argParser {
	return &argParser{prog: prog, usage: usage, values: map[string]*string{}, lists: map[string]*[]string{}, flags: map[string]*bool{}}
}

func (p *argParser) str(name, def string) *string {
	v := def
	p.values[name] = &v
	return &v
}

func (p *argParser) list(name string) *[]string {
	v := []string{}
	p.lists[name] = &v
	return &v
}

func (p *argParser) flag(name string) *bool {
	v := false
	p.flags[name] = &v
	return &v
}

// fail is argparse's parser.error: usage plus message, exit status 2.
func (p *argParser) fail(msg string) int {
	fmt.Fprintf(os.Stderr, "%s\n%s: error: %s\n", p.usage, p.prog, msg)
	return 2
}

// parse returns the positionals, and an exit code >= 0 when parsing ended
// the command (help or an error).
func (p *argParser) parse(args []string) ([]string, int) {
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			rest = append(rest, args[i+1:]...)
			break
		}
		if a == "-h" || a == "--help" {
			fmt.Println(p.usage)
			return nil, 0
		}
		if !strings.HasPrefix(a, "--") || a == "-" {
			rest = append(rest, a)
			continue
		}
		name, value, hasValue := strings.Cut(a, "=")
		if f, ok := p.flags[name]; ok {
			if hasValue {
				return nil, p.fail(fmt.Sprintf("argument %s: ignored explicit argument %s", name, pyRepr(value)))
			}
			*f = true
			continue
		}
		v, isValue := p.values[name]
		l, isList := p.lists[name]
		if !isValue && !isList {
			return nil, p.fail("unrecognized arguments: " + a)
		}
		if !hasValue {
			if i+1 >= len(args) || (strings.HasPrefix(args[i+1], "-") && args[i+1] != "-") {
				return nil, p.fail(fmt.Sprintf("argument %s: expected one argument", name))
			}
			i++
			value = args[i]
		}
		if isValue {
			*v = value
		} else {
			*l = append(*l, value)
		}
	}
	return rest, -1
}
