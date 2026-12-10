// Copyright (c) 2025 qiangli
// See LICENSE for licensing information

// The space-time advisor's MEMORY: the "time" axis. The advisor accumulates
// what worked under which ambient conditions so it can turn a bare failure into
// a confident, history-grounded hint — the thing that makes bashy "know better"
// than a stateless agent looping in the dark.
//
// Two layers, both self-contained (no dependency on the deferred Batch-1 audit
// journal):
//
//   - A per-session failure counter, for doomed-loop detection (case 5): when an
//     agent retries the identical command and it keeps failing the same way, the
//     advisor escalates ("change the approach, not the parameters").
//   - A best-effort persisted host-success ledger keyed by a NETWORK FINGERPRINT
//     (a hash of the local subnets). It records that host X was reachable while
//     the machine was on network A. When X later fails to resolve while the
//     machine is on network B, the advisor can say "you reached X before from a
//     different network — you're likely off its network now," which is far more
//     actionable than a guess. The fingerprint is a RELATIVE signal (same
//     network as before?), so no absolute home/remote classification is needed.
//
// All persistence is best-effort: any IO error is swallowed, never surfacing to
// the shell. Disable persistence with BASHY_ADVISOR_NOMEM=1 (the in-memory layer
// still works); override the path with BASHY_ADVISOR_STATE.
package agentos

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/qiangli/coreutils/pkg/lockfile"
	"github.com/qiangli/yoke/pkg/policy/coord"
)

const (
	advisorMemSchema = "bashy-advisor-mem-v1"
	loopThreshold    = 3   // failures of the identical command before escalation
	loopWindowSecs   = 300 // failures more than this far apart aren't one loop
	maxHostRecords   = 256 // cap the persisted ledger (LRU by last success)
)

// failMark tracks a loop key's consecutive-failure count and WHEN the last
// failure happened. Without the timestamp, a long-lived interactive shell would
// mistake the same argv failing a handful of times over an hour — in genuinely
// different contexts — for one tight retry loop, and emit a spurious
// "change your approach" hint. A doomed loop is failures in quick succession.
type failMark struct {
	n    int
	last int64 // unix seconds of the last failure
}

// hostRecord is one host's reachability memory.
type hostRecord struct {
	NetFP       string `json:"netfp"`        // network fingerprint at last success
	LastSuccess int64  `json:"last_success"` // unix seconds
	Successes   int    `json:"successes"`
}

// memoryFile is the on-disk shape.
type memoryFile struct {
	Schema string                `json:"schema_version"`
	Hosts  map[string]hostRecord `json:"hosts"`
}

// memory holds the advisor's accumulated knowledge. All methods are safe for
// concurrent use (subshells/pipelines run ExecHandler in parallel goroutines).
type memory struct {
	mu     sync.Mutex
	path   string // "" disables persistence
	nowFn  func() int64
	hosts  map[string]hostRecord
	fails  map[string]failMark // session-only: loop key -> recent-failure mark
	hinted map[string]bool     // session-only: proactive-hint keys already shown
}

// newMemory builds the memory and loads any persisted ledger (best-effort).
func newMemory() *memory {
	m := &memory{
		path:   defaultMemoryPath(),
		nowFn:  func() int64 { return time.Now().Unix() },
		hosts:  map[string]hostRecord{},
		fails:  map[string]failMark{},
		hinted: map[string]bool{},
	}
	m.load()
	return m
}

// firstHint reports whether key has not been hinted this session, marking it so
// subsequent calls return false. This is the once-per-(tool,session) rate-limit
// that keeps proactive nudges from becoming ignorable noise.
func (m *memory) firstHint(key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.hinted[key] {
		return false
	}
	m.hinted[key] = true
	return sessionFirstHint(hintSession(), key)
}

// defaultMemoryPath returns the persisted-ledger path, or "" to disable
// persistence (BASHY_ADVISOR_NOMEM set, or no usable cache dir).
func defaultMemoryPath() string {
	switch strings.ToLower(os.Getenv("BASHY_ADVISOR_NOMEM")) {
	case "1", "true", "yes", "on":
		return ""
	}
	if p := os.Getenv("BASHY_ADVISOR_STATE"); p != "" {
		return p
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "bashy", "advisor", "hosts.json")
}

// load reads the persisted ledger into memory; any error leaves it empty.
func (m *memory) load() {
	maps.Copy(m.hosts, readMemoryFile(m.path))
}

// readMemoryFile parses the ledger at path; returns nil on any problem.
func readMemoryFile(path string) map[string]hostRecord {
	if path == "" {
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var f memoryFile
	if json.Unmarshal(b, &f) != nil {
		return nil
	}
	return f.Hosts
}

// recordFail bumps the session failure counter for key and returns the new
// count (the Nth consecutive identical failure). If the previous failure of the
// same key is older than loopWindowSecs, the count restarts: failures that far
// apart are separate uses of the command, not one retry loop.
func (m *memory) recordFail(key string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.nowFn()
	fm := m.fails[key]
	if fm.n > 0 && now-fm.last > loopWindowSecs {
		fm.n = 0
	}
	fm.n++
	fm.last = now
	m.fails[key] = fm
	return fm.n
}

// clearFail resets a key's failure counter after it succeeds.
func (m *memory) clearFail(key string) {
	m.mu.Lock()
	delete(m.fails, key)
	m.mu.Unlock()
}

// priorSuccess returns the stored reachability record for host, if any.
func (m *memory) priorSuccess(host string) (hostRecord, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.hosts[host]
	return r, ok
}

// recordSuccess notes that host was reachable under fingerprint netfp. It
// persists (best-effort) only when the record is new or the fingerprint
// changed, to keep disk writes infrequent.
func (m *memory) recordSuccess(host, netfp string) {
	if host == "" {
		return
	}
	m.mu.Lock()
	r := m.hosts[host]
	changed := r.Successes == 0 || r.NetFP != netfp
	r.NetFP = netfp
	r.LastSuccess = m.nowFn()
	r.Successes++
	m.hosts[host] = r
	m.mu.Unlock()
	if changed {
		m.persist()
	}
}

// persist writes the ledger atomically (temp + rename), merged with whatever is
// already on disk (so concurrent bashy processes don't clobber each other) and
// capped to the most-recently-successful maxHostRecords hosts. Best-effort.
func (m *memory) persist() {
	if m.path == "" {
		return
	}
	m.mu.Lock()
	merged := make(map[string]hostRecord, len(m.hosts))
	maps.Copy(merged, m.hosts)
	m.mu.Unlock()

	for h, r := range readMemoryFile(m.path) {
		if cur, ok := merged[h]; !ok || r.LastSuccess > cur.LastSuccess {
			merged[h] = r
		}
	}
	capHostRecords(merged, maxHostRecords)

	b, err := json.Marshal(memoryFile{Schema: advisorMemSchema, Hosts: merged})
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(m.path), 0o700); err != nil {
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(m.path), ".hosts-*.json")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return
	}
	_ = os.Rename(tmpName, m.path)
}

// capHostRecords trims hosts in place to the n most-recently-successful entries.
func capHostRecords(hosts map[string]hostRecord, n int) {
	if len(hosts) <= n {
		return
	}
	type kv struct {
		host string
		when int64
	}
	all := make([]kv, 0, len(hosts))
	for h, r := range hosts {
		all = append(all, kv{h, r.LastSuccess})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].when > all[j].when })
	for _, e := range all[n:] {
		delete(hosts, e.host)
	}
}

// loopKey identifies "the same command" for doomed-loop detection: the full
// post-expansion argv. Re-running it identically yields the same key.
func loopKey(args []string) string {
	return strings.Join(args, "\x00")
}

// inboxHintArrivals stores session claims and the last probed fingerprint.
// The legacy fingerprints also support callers without a stable session ID.
type inboxHintArrivals struct {
	Probed   map[string]uint64          `json:"probed,omitempty"`
	Hinted   map[string]uint64          `json:"hinted,omitempty"`
	Sessions map[string]map[string]bool `json:"sessions,omitempty"`
}

// inboxHintsStatePath returns the persisted-arrivals path, or "" to disable
// persistence (BASHY_ADVISOR_NOMEM set, or no usable cache dir). Override with
// BASHY_HINTS_STATE. A disabled path keeps per-process suppression only.
func inboxHintsStatePath() string {
	switch strings.ToLower(os.Getenv("BASHY_ADVISOR_NOMEM")) {
	case "1", "true", "yes", "on":
		return ""
	}
	if p := os.Getenv("BASHY_HINTS_STATE"); p != "" {
		return p
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "bashy", "inbox-hints.json")
}

// loadInboxHintArrivals reads the persisted arrival state; any problem yields
// an empty (fail-open) state.
func loadInboxHintArrivals() inboxHintArrivals {
	st := inboxHintArrivals{Probed: map[string]uint64{}, Hinted: map[string]uint64{}}
	path := inboxHintsStatePath()
	if path == "" {
		return st
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return st
	}
	var f struct {
		Schema string            `json:"schema_version"`
		State  inboxHintArrivals `json:"state"`
	}
	if json.Unmarshal(b, &f) != nil {
		return st
	}
	if f.State.Probed != nil {
		st.Probed = f.State.Probed
	}
	if f.State.Hinted != nil {
		st.Hinted = f.State.Hinted
	}
	st.Sessions = f.State.Sessions
	return st
}

// save persists the arrival state atomically (temp + rename), best-effort.
func (st inboxHintArrivals) save() {
	path := inboxHintsStatePath()
	if path == "" {
		return
	}
	if st.Probed == nil {
		st.Probed = map[string]uint64{}
	}
	if st.Hinted == nil {
		st.Hinted = map[string]uint64{}
	}
	b, err := json.Marshal(struct {
		Schema string            `json:"schema_version"`
		State  inboxHintArrivals `json:"state"`
	}{Schema: "bashy-inbox-hints-v1", State: st})
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".inbox-hints-*.json")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return
	}
	defer os.Remove(tmpName)
	_ = os.Rename(tmpName, path)
}

// hintSession uses IDs that survive a harness starting a new process for
// every call. A tool marker by itself is shared by unrelated sessions.
func hintSession() string {
	for _, entry := range []struct{ env, prefix string }{
		{"CLAUDE_CODE_SESSION_ID", "native:"},
		{"CODEX_THREAD_ID", "native:"},
		{coord.EpisodeEnv, "episode:"},
	} {
		if id := strings.TrimSpace(os.Getenv(entry.env)); id != "" {
			return entry.prefix + id
		}
	}
	return ""
}

// updateHints serializes the read-modify-write across all hint writers.
// A short lock timeout keeps optional advice from holding up the shell.
var hintsStateMu sync.Mutex

func updateHints(update func(*inboxHintArrivals) bool) {
	hintsStateMu.Lock()
	defer hintsStateMu.Unlock()
	if path := inboxHintsStatePath(); path != "" {
		if os.MkdirAll(filepath.Dir(path), 0o700) == nil {
			lock, err := lockfile.AcquireWithin(path+".lock", 150*time.Millisecond, lockfile.Holder{Intent: "update hint state"})
			if errors.Is(err, lockfile.ErrHeld) {
				return // a contending optional hint can wait for the next call
			}
			if err == nil {
				defer lock.Release()
				st := loadInboxHintArrivals()
				if update(&st) {
					st.save()
				}
				return
			}
		}
	}
	// Keep best-effort hints when the cache is disabled or unavailable.
	update(&inboxHintArrivals{})
}

func (st *inboxHintArrivals) markHint(session, key string) bool {
	if st.Sessions[session][key] {
		return false
	}
	if st.Sessions == nil {
		st.Sessions = make(map[string]map[string]bool)
	}
	if st.Sessions[session] == nil {
		st.Sessions[session] = make(map[string]bool)
	}
	st.Sessions[session][key] = true
	return true
}

func sessionFirstHint(session, key string) bool {
	if session == "" {
		return true
	}
	first := false
	updateHints(func(st *inboxHintArrivals) bool {
		first = st.markHint(session, key)
		return first
	})
	return first
}

// benignExitStatus maps a command to the exit status it uses for an ordinary
// NEGATIVE answer — no match / false / files differ / not found — as opposed to
// a real error (usually a higher status). Such an exit is not a failure and
// must never feed doomed-loop detection: a script that runs `grep -c` in a loop
// and legitimately finds nothing is not an agent stuck retrying.
var benignExitStatus = map[string]int{
	"grep": 1, "egrep": 1, "fgrep": 1, "rg": 1, "zgrep": 1, "ugrep": 1,
	"test": 1, "[": 1,
	"cmp": 1, "diff": 1,
	"pgrep": 1, "pidof": 1,
}

// isBenignExit reports whether status is the command's ordinary negative-answer
// exit (see benignExitStatus), which should not be treated as a failure.
func isBenignExit(args []string, status int) bool {
	if len(args) == 0 {
		return false
	}
	s, ok := benignExitStatus[baseName(args[0])]
	return ok && status == s
}

// applyLoop escalates a hint when the identical command has failed loopThreshold
// or more times. With a base hint it forces retryable=false and prefixes the
// attempt count; without one it emits a standalone doomed-loop hint. Below the
// threshold it returns base unchanged.
func applyLoop(base *hint, cmd string, n int) *hint {
	if n < loopThreshold {
		return base
	}
	if base == nil {
		return &hint{
			dimension: "loop",
			retryable: false,
			text:      cmd + " has now failed repeatedly with the same result.",
			suggest:   "the environment is not changing between attempts — change the approach, not the parameters.",
		}
	}
	base.retryable = false
	if base.suggest != "" {
		base.suggest = "this has failed repeatedly for the same reason — " + base.suggest
	}
	return base
}

// virtualIfacePrefixes are interface-name prefixes for virtual/overlay devices
// (containers, VPNs, bridges) whose subnets come and go independently of which
// physical network the machine is on. Including them would make the fingerprint
// flap (e.g. a docker bridge toggling) and produce false "moved network" hints,
// so they are excluded.
var virtualIfacePrefixes = []string{
	"docker", "br-", "veth", "virbr", "vmnet", "vboxnet", "tun", "tap", "utun",
	"wg", "tailscale", "zt", "ham", "cni", "flannel", "calico", "kube",
}

// networkFingerprint hashes the machine's current physical-network subnets into
// a short, stable identifier. The same Wi-Fi/LAN yields the same fingerprint;
// moving to another network changes it. Loopback, link-local, down, and virtual
// (container/VPN/bridge) interfaces are excluded so the signal tracks the real
// network, not transient overlays. Empty on error (history then degrades
// gracefully to the live-probe hint).
func networkFingerprint() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	var nets []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if isVirtualIface(iface.Name) {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipn.IP
			if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
				continue
			}
			// Mask to the network so per-host bits don't perturb the print.
			network := net.IPNet{IP: ip.Mask(ipn.Mask), Mask: ipn.Mask}
			nets = append(nets, network.String())
		}
	}
	if len(nets) == 0 {
		return ""
	}
	sort.Strings(nets)
	sum := sha256.Sum256([]byte(strings.Join(nets, ",")))
	return hex.EncodeToString(sum[:8])
}

func isVirtualIface(name string) bool {
	lower := strings.ToLower(name)
	for _, p := range virtualIfacePrefixes {
		if strings.HasPrefix(lower, p) {
			return true
		}
	}
	return false
}
