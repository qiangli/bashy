---
id: de5732d980cf
kind: bug
title: tests leave bashy-acp-shared-* directories of 2.5 GB each in the temp directory; eleven filled the dev box disk bug p1
seq: 3455
status: done
priority: p1
created: 2026-12-07T19:49:28.341423Z
assignee: claude-opus5.5
sprint: 811
sprint_id: 7db9ff2b-77d1-5b1f-adcf-ddca1eba7213
sprint_title: Test fixture disk cleanup
closed: 2026-12-09T06:59:40.274681Z
closed_by: claude-opus5.5
---

2026-12-07: the dev box disk reached 100 percent (under 300 MB free) and Go links failed with 'no space left on device' in the middle of Sprint 808. The per-user temp directory held 51 GB. Eleven directories named bashy-acp-shared-NNN of 2.5 GB each, dated 4 to 7 December, accounted for 27 GB; none was open by a process. Others: TestGate* (1.5 GB), TestSelfBootstrapStatusSealVerifyExportImportPruneRoundTrip* (about 1 GB each), TestAgenticExampleProductEntries* (1.1 GB), bashy-cmd-tests-* (1.4 GB), plus about 6000 empty directories named bashy-agentos-commands-*, yoke-meet-adopt-* and coreutils-weave-test-*. The manager deleted them after announcing on the board (39 GB free after). Not root-caused: which test creates bashy-acp-shared-* (grep the name in the test files) and why its cleanup does not run, most likely a TestMain or shared fixture that uses os.MkdirTemp without removing it, or a test killed by a timeout. Expected: a test removes what it creates, also when it fails or is stopped, and a shared fixture of this size is reused, not copied per run. Workers run the agentos tests many times a day, so this refills the disk within days.

## Source audit, 7 December 2026

| Temp prefix | Creator and lifetime |
| --- | --- |
| `bashy-acp-shared-` | `internal/agentos/acp_frontdoor_test.go`, formerly `acpSharedHome`. Each test binary created an empty HOME and cold-built adapters in it once using `sync.Once`. This produced a new Go module cache, build cache and adapter binaries per run. The helper deliberately registered no cleanup. Both process tests now get their own `t.TempDir()` home. They reuse Go's input-keyed caches and the adapter executables under the original user cache directory at `bashy/acp-test/<digest>/yoke`. The digest covers the module manifest and checksums, wrapper and Go entry sources, Go version, OS and architecture. |
| `bashy-agentos-commands-` | `internal/agentos/main_test.go`, package `TestMain`. Every test-helper re-exec reaching `m.Run` allocated another directory even when it inherited the isolation sentinel. Helpers such as `TestMailboxDirHelperProcess` call `os.Exit` directly, bypassing the removal after `m.Run`. Each helper's private directory now lives under the parent process's isolation root. The parent removes that tree on return or setup failure. |
| `bashy-cmd-tests-` | `cmd/bashy/app_boundary_test.go`, `runIsolatedTests`. `TestMain` already waited for this function's deferred cleanup before calling `os.Exit`. Timeout or forced termination can bypass the defer. It also discarded removal errors. Cleanup now retries with writable directories and reports persistent failure. |
| `TestGate*` | Both `tests/starter-gate-e2e/gate_test.go` and `tests/circle-chat-e2e/gate_test.go` define `TestGate` and allocate the scratch tree with `t.TempDir()`. The starter gate also restores directory write permission at cleanup. The prefix alone cannot identify which gate ran. It also matches longer test names, including `TestGateGitPath` and `TestGateway*`. |
| `TestSelfBootstrapStatusSealVerifyExportImportPruneRoundTrip*` | `internal/agentos/self_offline_test.go`. The test and `makeMinimalGoSDKCopy` use `t.TempDir()` for the SDK, homes, module fixtures, checkout and bundle. The seed module cache has an additional permission cleanup. |
| `TestAgenticExampleProductEntries*` | `tools/agentic-example/main_test.go`. The test calls `isolate(t)`, which uses `t.TempDir()` for the home, caches and CLI fixture. |

Go removes the three test-name-prefixed trees on ordinary test completion, including assertion failures. A whole-binary timeout or terminating signal can bypass test cleanup. The deleted trees provided no exit status or cleanup error that would establish which event occurred. SIGKILL can also interrupt either package's top-level cleanup.

`yoke-meet-adopt-*` and `coreutils-weave-test-*` originate in other repositories and are outside this fix.

## Verification

Each row was a separate `go test <package> -count=1 -v -run '^<name>$'` process. Before and after each run, the per-user temp directory was compared by entry name for all three explicit prefixes and that test's own name. The same comparison covered `/tmp/bashy-agentos-*` parent roots.

| Package | Test | Result | New matching entries |
| --- | --- | --- | --- |
| `./internal/agentos` | `TestMailboxDirFollowsBashyHomeThenIsolatedHome` (re-execs the direct-exit helper) | PASS | 0 |
| `./internal/agentos` | `TestACPHelpIsHeraldACPHelpByteForByte` | PASS | 0 |
| `./internal/agentos` | `TestACPProcessLevelInitializeSessionPrompt` | PASS | 0 |
| `./cmd/bashy` | `TestAppBoundaryEntryPoint` | PASS | 0 |

The cached acp and herald executables retained the same inode and modification time across the repeat runs. The configured `bashy gate --json` build check reported `verdict: passed`.
