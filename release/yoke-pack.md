# First empty yoke pack

A pack-aware bashy can ship unpinned and silent, then use step 7 manually.
Only a build pinned before freeze brings the first pack along.
1. From tools/release set YOKE_RELEASE_SRC to the clean checkout's absolute path.
   With cached dependencies run on macOS, Linux and Windows and require PASS, never SKIP.
   `GOWORK=off GOPROXY=off go test -count=1 -v -run '^TestYokeRelease$' .`
2. Get explicit owner approval for both tags, the new public checksum repository,
   signing key, signing and publication. Explain that none can be quietly undone.
3. Generate the raw Ed25519 seed only on the release computer. Keep SEED there
   outside all repositories and OUT, readable only by the release operator.
   Commit only the raw public key in bashy (release/yoke-pack.pub). If lost or exposed, stop,
   announce retirement, obtain approval to rotate and review the new public key.
4. Tag the reviewed yoke commit `yoke-pack/v0.1.0` to avoid a root module tag.
   In disposable sibling clones check `bashy mod drift` and `bashy mod sync --only yoke`
   for correct pins. From bashy with YOKE at that tag and OUT absent run
   `scripts/go-tool.sh release yoke-pack YOKE OUT PUBLIC SEED`.
5. Match SHA256SUMS to the tagged commit and all five release/platforms.json
   targets. Limit each manifest to 1024 bytes. Publish only OUT/hashes as
   github.com/dhnt/yoke-hashes tagged v0.1.0. With a fresh Go module cache
   and public checksum verification run `scripts/go-tool.sh release yoke-check YOKE OUT PUBLIC`.
   Stop on failure. Publish OUT/packs, SHA256SUMS and SHA256SUMS.sig with
   the pack tag. Recheck downloaded files with the same command.
6. Pin the printed digest in firstPackSHA256 and update the yoke source pin.
   Review both. Test fresh online and offline installs on all three systems.
7. Check status and undo any initial pack. Stage the platform manifest under
   the bashy home in yoke/incoming/v0.1.0 and cache the exact checked module.
   Run `bashy yoke update v0.1.0`, use a built-in and undo. Compare base hashes.
   Keep the first compatible bashy as a fixture. Get separate approval to release bashy.
