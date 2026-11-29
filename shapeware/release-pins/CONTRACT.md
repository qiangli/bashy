# release-pins

## How assertions are judged

- Run each command with a fresh HOME, a disposable working directory and the
  `session` launcher on PATH. Compare standard output followed by standard
  error as plain text. The `...` marker matches the linked revision.
- `session src show NAME` runs the built Bashy's in-process source inspection.
  `session gotest PKG NAME` runs one test from the fixed implementation's
  module graph. Both work offline after the build has populated the caches.
  The Go commands run with `GOWORK=off`.

## Rules

- `src show NAME` takes one command name. It exits 0 and reports the command,
  source repository, package, command class, linked release commit and
  protected parts. The commit is the full revision from which the linked
  module was built. R-01 covers a yoke command and R-02 a coreutils applet.
  An unknown name writes one `src: unknown command` line to standard error
  with the quoted name and exits 1 (R-03).
- The full source pins agree with the revisions linked in the Go module graph
  (R-04).
- The Bashy and pinned ycode root modules both require
  `github.com/qiangli/bash`, `github.com/bashsharp/bashsharp`,
  `github.com/qiangli/coreutils`, `github.com/qiangli/yoke` and
  `github.com/qiangli/yoke/pkg/core`. For each requirement, ycode's version
  is at least Bashy's in semantic version order. Bashy's genie replacement
  targets the same ycode revision and pseudo-version timestamp as its ycode
  requirement. Compare the pinned module files from the cache (R-05).
- The launcher prints exactly `PASS NAME` and exits 0 on a passing test, or
  prints `FAIL NAME` and exits 1 on a failed or missing test.

### R-01
Inspect the release pin linked for a yoke command.
```console
$ session src show agent
command: agent
repo: yoke
package: github.com/qiangli/yoke/pkg/agentcmd
class: core
commit: ...
protected_parts: (none)
```
exit: 0

### R-02
Inspect the release pin linked for a coreutils applet.
```console
$ session src show cat
command: cat
repo: coreutils
package: github.com/qiangli/coreutils
class: core
commit: ...
protected_parts: (none)
```
exit: 0

### R-03
Refuse an unknown command.
```console
$ session src show release-pins-unknown
src: unknown command "release-pins-unknown"
```
exit: 1

### R-04
Verify the source pins against the linked module versions.
```console
$ session gotest ./internal/agentos TestSrcPinsMatchLinkedModules
PASS TestSrcPinsMatchLinkedModules
```
exit: 0

### R-05
Verify the shared sibling pins of Bashy and its pinned ycode.
```console
$ session gotest . TestSiblingPinsAgree
PASS TestSiblingPinsAgree
```
exit: 0
