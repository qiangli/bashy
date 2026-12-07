---
id: de5732d980cf
kind: bug
title: tests leave bashy-acp-shared-* directories of 2.5 GB each in the temp directory; eleven filled the dev box disk bug p1
seq: 3455
status: todo
priority: p1
created: 2026-12-07T19:49:28.341423Z
---

2026-12-07: the dev box disk reached 100 percent (under 300 MB free) and Go links failed with 'no space left on device' in the middle of Sprint 808. The per-user temp directory held 51 GB. Eleven directories named bashy-acp-shared-NNN of 2.5 GB each, dated 4 to 7 December, accounted for 27 GB; none was open by a process. Others: TestGate* (1.5 GB), TestSelfBootstrapStatusSealVerifyExportImportPruneRoundTrip* (about 1 GB each), TestAgenticExampleProductEntries* (1.1 GB), bashy-cmd-tests-* (1.4 GB), plus about 6000 empty directories named bashy-agentos-commands-*, yoke-meet-adopt-* and coreutils-weave-test-*. The manager deleted them after announcing on the board (39 GB free after). Not root-caused: which test creates bashy-acp-shared-* (grep the name in the test files) and why its cleanup does not run, most likely a TestMain or shared fixture that uses os.MkdirTemp without removing it, or a test killed by a timeout. Expected: a test removes what it creates, also when it fails or is stopped, and a shared fixture of this size is reused, not copied per run. Workers run the agentos tests many times a day, so this refills the disk within days.
