# Room card history — Sprint 795 / 63edc3dd, part 2

Root cause: list/read query expiring buffer posts; the UI derives recipients
from displayed posts. Use local meet state/transcripts on outposts, and the
contract rooms/history routes when no outpost exists. Keep wait for updates,
page history newest last, deduplicate by post ID, and resolve recipients
from the roster. Preserve person-tool visibility and identity refusals.

Write failing local-store and fake-hub tests, implement the adapter and UI,
then run only the requested RoomCard|Gateway gate with isolated homes and
existing Go caches. Commit on the current branch with story trailers.

The pinned meet package has no exported complete session/transcript readers;
its inbox history API filters outbound/directed records. Read the existing
store using meet.BaseDir, meet.State and meet.Event, without changing yoke.
Hosted claims still lack a profile-bound buffer credential. Test routing with
an injected identity and retain the production refusal pending that decision.
