# First empty yoke pack

A pack-aware bashy may ship first with no pin and no install warning.
After publication, use the manual staging and update steps below on that
build. Only a build pinned before freeze brings the first pack along.
1. Rehearse offline with cached dependencies and a clean yoke checkout.
   From tools/release set YOKE_RELEASE_SRC to its absolute path and run
   `GOWORK=off GOPROXY=off go test -count=1 -v -run '^TestYokeRelease$' .`
   on macOS, Linux and Windows. Require PASS, never SKIP. Review both heads.
2. Obtain owner approval for the yoke tag, signing, checksum repository and
   publication. Stop before each action unless explicitly covered.
3. Check out the reviewed yoke commit for v0.1.0. Record its full ID.
   From the bashy root, with a new OUT directory name, run
   `scripts/go-tool.sh release yoke-pack YOKE OUT PUBLIC SEED`.
   YOKE is the checkout. PUBLIC is the independently trusted raw Ed25519
   public key. SEED is the protected raw signing seed outside OUT.
4. Match the signed SHA256SUMS revision to the tag. Check all five targets
   against release/platforms.json and the 1024-byte manifest limit.
   Publish only OUT/hashes as github.com/dhnt/yoke-hashes at v0.1.0.
5. With a fresh Go module cache and public checksum verification enabled run
   `scripts/go-tool.sh release yoke-check YOKE OUT PUBLIC`.
   Stop on failure. Publish OUT/packs, SHA256SUMS and SHA256SUMS.sig
   with the yoke tag. Recheck downloaded files with the same command.
6. Pin the printed digest in firstPackSHA256 and update the yoke source pin.
   Review the pins. Test the actual installer and offline set on fresh homes
   on all three systems. Check status, undo, stage the platform manifest in
   yoke/incoming/v0.1.0 under the bashy home, cache the checked module, run
   `bashy yoke update v0.1.0`, use a built-in and undo again. Compare base
   hashes throughout. Keep this first bashy as a compatibility fixture.
7. Obtain separate owner approval before releasing bashy.
