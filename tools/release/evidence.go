package main

// Collect or verify the security receipt for one frozen release commit.
// (Port of the former scripts/local-release-evidence.py. The receipt is the
// same JSON — key order, number and string encoding, and the canonical
// module_graphs digest — so receipts written by either verify under both.)

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// EvidenceSchema is the receipt schema.
const EvidenceSchema = "bashy-local-gate-v1"

var (
	hex64       = regexp.MustCompile(`^[0-9a-f]{64}$`)
	lockedFiles = []string{"go.mod", "go.sum", "tools/bashy-build/image.lock"}
	isoPattern  = regexp.MustCompile(`^(\d{4})-(\d{2})-(\d{2})(?:[T ](\d{2})(?::(\d{2})(?::(\d{2})(?:[.,](\d+))?)?)?(?:([+-])(\d{2}):?(\d{2})(?::?(\d{2})(?:\.(\d+))?)?)?)?$`)
)

// Canonical is json.dumps(value, sort_keys=True, separators=(',', ':')).
func Canonical(v any) ([]byte, error) {
	s, err := Dumps(v, DumpOptions{SortKeys: true, Compact: true})
	return []byte(s), err
}

func canonicalDigest(v any) (string, error) {
	b, err := Canonical(v)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// ParseTimestamp is the receipt's timestamp(): an ISO-8601 time that must
// carry a zone, normalised to UTC at microsecond precision.
func ParseTimestamp(v any) (time.Time, error) {
	s, ok := v.(string)
	if !ok {
		return time.Time{}, fmt.Errorf("timestamp is not a string: %s", pyStr(v))
	}
	m := isoPattern.FindStringSubmatch(strings.Replace(s, "Z", "+00:00", -1))
	if m == nil {
		return time.Time{}, fmt.Errorf("Invalid isoformat string: %s", pyRepr(s))
	}
	if m[8] == "" {
		return time.Time{}, errors.New("timestamp must have a timezone")
	}
	n := func(x string) int { v, _ := strconv.Atoi(x); return v }
	micro := 0
	if m[7] != "" {
		frac := (m[7] + "000000")[:6]
		micro = n(frac)
	}
	offset := n(m[9])*3600 + n(m[10])*60 + n(m[11])
	if m[8] == "-" {
		offset = -offset
	}
	t := time.Date(n(m[1]), time.Month(n(m[2])), n(m[3]), n(m[4]), n(m[5]), n(m[6]), micro*1000, time.FixedZone("", offset))
	if t.Month() != time.Month(n(m[2])) || t.Day() != n(m[3]) || n(m[4]) > 23 || n(m[5]) > 59 || n(m[6]) > 59 {
		return time.Time{}, fmt.Errorf("Invalid isoformat string: %s", pyRepr(s))
	}
	return t.UTC(), nil
}

// ISOFormat is datetime.isoformat() of an aware UTC datetime.
func ISOFormat(t time.Time) string {
	t = t.UTC().Truncate(time.Microsecond)
	s := t.Format("2006-01-02T15:04:05")
	if us := t.Nanosecond() / 1000; us != 0 {
		s += fmt.Sprintf(".%06d", us)
	}
	return s + "+00:00"
}

func vulnDBIndex() string {
	if v, ok := os.LookupEnv("GOVULNDB_INDEX"); ok {
		return v
	}
	return "https://vuln.go.dev/index/db.json"
}

// upstreamDatabaseModified is the modification time the vulnerability
// database upstream serves right now, or nil when it cannot be fetched (the
// seven-day rule then applies alone).
func upstreamDatabaseModified() *time.Time {
	if os.Getenv("BASHY_OFFLINE") == "1" {
		// A stored upstream observation is useful only within this release run.
		return snapshotObservation(closureRoot, time.Now())
	}
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Get(vulnDBIndex())
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil
	}
	v, err := Loads(body)
	if err != nil {
		return nil
	}
	o, ok := v.(Object)
	if !ok {
		return nil
	}
	m, ok := o.Get("modified")
	if !ok {
		return nil
	}
	t, err := ParseTimestamp(m)
	if err != nil {
		return nil
	}
	return &t
}

func getObject(o Object, key string) (Object, error) {
	v, ok := o.Get(key)
	if !ok {
		return Object{}, nil
	}
	return asObject(v, key)
}

// VerifyReceipt checks a receipt against the frozen source at root.
func VerifyReceipt(record Object, root, commit string, now time.Time) error {
	if schema, _ := record.Get("schema"); !pyEqual(schema, EvidenceSchema) {
		return errors.New("receipt does not name the exact source commit")
	}
	if c, _ := record.Get("commit"); !pyEqual(c, commit) || !fullCommit.MatchString(commit) {
		return errors.New("receipt does not name the exact source commit")
	}
	locks, err := getObject(record, "locks")
	if err != nil {
		return err
	}
	for _, name := range lockedFiles {
		sum, err := Digest(filepath.Join(root, name))
		if err != nil {
			return err
		}
		if v, _ := locks.Get(name); !pyEqual(v, sum) {
			return errors.New("frozen source lock differs: " + name)
		}
	}
	for _, gate := range []string{"license", "govulncheck"} {
		result, err := getObject(record, gate)
		if err != nil {
			return err
		}
		verdict, _ := result.Get("verdict")
		reports, _ := result.Get("reports")
		if !pyEqual(verdict, "pass") || !truthy(reports) {
			return errors.New(gate + " needs passing retained reports")
		}
		ro, err := asObject(reports, "reports")
		if err != nil {
			return err
		}
		for _, kv := range ro {
			s, ok := kv.Val.(string)
			if !ok {
				return errors.New("expected string or bytes-like object")
			}
			if !hex64.MatchString(s) {
				return errors.New("invalid report digest")
			}
		}
	}
	gv, err := record.Need("govulncheck")
	if err != nil {
		return err
	}
	gov, err := asObject(gv, "govulncheck")
	if err != nil {
		return err
	}
	dm, err := gov.Need("database_modified")
	if err != nil {
		return err
	}
	date, err := ParseTimestamp(dm)
	if err != nil {
		return err
	}
	if date.After(now) {
		return errors.New("vulnerability database modification time is in the future")
	}
	// Fresh means the scan used the database upstream serves NOW. Its modification
	// time is only a proxy: vuln.go.dev can go quiet for weeks (2026-11-11 was
	// still current on 2026-11-23). Accept a database at most seven days old, or
	// one proven current by the upstream index time recorded at collect time.
	if now.Sub(date) > 7*24*time.Hour {
		upstream, _ := gov.Get("database_upstream_modified")
		matches := false
		if upstream != nil {
			u, err := ParseTimestamp(upstream)
			if err != nil {
				return err
			}
			matches = u.Equal(date)
		}
		if !matches {
			return errors.New("vulnerability database must be no older than seven days or match the upstream index recorded at collect time")
		}
	}
	gen, err := record.Need("generated_at")
	if err != nil {
		return err
	}
	generated, err := ParseTimestamp(gen)
	if err != nil {
		return err
	}
	if generated.After(now.Add(5*time.Minute)) || generated.Before(date) {
		return errors.New("invalid receipt generation time")
	}
	gl, _ := record.Get("module_graphs")
	graphs, ok := gl.([]any)
	if !ok || len(graphs) < 3 {
		return errors.New("missing shipped module graphs")
	}
	want, err := canonicalDigest(graphs)
	if err != nil {
		return err
	}
	if got, _ := record.Get("module_graphs_sha256"); !pyEqual(got, want) {
		return errors.New("module graphs digest differs")
	}
	required := map[string]bool{"github.com/qiangli/bashy": true, "github.com/qiangli/outpost": true, "github.com/qiangli/yoke": true}
	scope := map[string]bool{}
	scopeOK := true
	for _, g := range graphs {
		graph, err := asObject(g, "module graph")
		if err != nil {
			return err
		}
		m, _ := graph.Get("module")
		s, isString := m.(string)
		if !isString {
			scopeOK = false
			continue
		}
		scope[s] = true
	}
	if !scopeOK || len(scope) != len(required) {
		return errors.New("shipped module graph scope differs")
	}
	for s := range scope {
		if !required[s] {
			return errors.New("shipped module graph scope differs")
		}
	}
	for _, g := range graphs {
		graph := g.(Object)
		modules, _ := graph.Get("modules")
		locks, _ := graph.Get("locks")
		if !truthy(modules) || !truthy(locks) {
			return errors.New("incomplete transitive module locks")
		}
		list, ok := modules.([]any)
		if !ok {
			return errors.New("modules is not a list")
		}
		for _, mv := range list {
			module, err := asObject(mv, "module")
			if err != nil {
				return err
			}
			if err := verifyModule(module); err != nil {
				return err
			}
		}
	}
	return nil
}

func verifyModule(module Object) error {
	get := func(k string) any { v, _ := module.Get(k); return v }
	if !truthy(get("main")) && !truthy(get("version")) && !truthy(get("replacement")) {
		return errors.New("unversioned dependency")
	}
	downloaded, present := module.Get("go_mod_downloaded")
	if !present {
		downloaded = true
	}
	d, ok := downloaded.(bool)
	if !ok {
		return errors.New("invalid go.mod download state")
	}
	if !d {
		if truthy(get("main")) {
			return errors.New("main module missing go.mod content digest")
		}
		if module.Has("go_mod_sha256") {
			return errors.New("unexpected go.mod content digest for un-downloaded module")
		}
		sum := get("go_mod_sum")
		if pruned, _ := module.Get("go_mod_pruned"); pruned == true {
			// A pruned module has no go.mod line in go.sum; go.sum may still
			// carry its zip hash from an earlier graph, which is recorded
			// verbatim in `sum` and is not a go.mod lock.
			if truthy(sum) || module.Has("go_sum_sha256") {
				return errors.New("pruned module carries go.mod lock data")
			}
		} else if s, ok := sum.(string); !ok || !strings.HasPrefix(s, "h1:") || len(s) <= len("h1:") {
			return errors.New("un-downloaded module missing h1: go.mod sum")
		}
		return nil
	}
	if module.Has("go_mod_pruned") {
		return errors.New("downloaded module marked pruned")
	}
	value, present := module.Get("go_mod_sha256")
	if !present {
		value = ""
	}
	if s, ok := value.(string); !ok || !hex64.MatchString(s) {
		return errors.New("missing transitive go.mod content digest")
	}
	return nil
}

// gitOutput runs bashy's own git (Sprint 227): the bashy-based build image
// has no git binary.
func gitOutput(root string, args ...string) (string, error) {
	return output(append(gitCommand(), args...), root, nil)
}

// CollectReceipt gathers the receipt for the frozen source at root.
func CollectReceipt(root, reportDir string, scopes []string) (Object, error) {
	commit, err := gitOutput(root, "rev-parse", "HEAD")
	if err != nil {
		return nil, err
	}
	commit = strings.TrimSpace(commit)
	dirty, err := gitOutput(root, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(dirty) != "" {
		return nil, errors.New("candidate has uncommitted tracked source changes")
	}
	graphs := []any{}
	goEnv := currentEnviron().with("GOWORK", "off")
	for _, scope := range scopes {
		scope = resolvePath(scope)
		raw, err := output([]string{"go", "list", "-mod=readonly", "-m", "-json", "all"}, scope, goEnv)
		if err != nil {
			return nil, err
		}
		graph, err := scopeGraph(scope, []byte(raw))
		if err != nil {
			return nil, err
		}
		graphs = append(graphs, graph)
	}
	sort.SliceStable(graphs, func(i, j int) bool {
		a, _ := graphs[i].(Object).Get("module")
		b, _ := graphs[j].(Object).Get("module")
		return codePointLess(pyStr(a), pyStr(b))
	})
	reports, err := filepath.Glob(filepath.Join(globEscape(filepath.Join(reportDir, "govulncheck")), "*.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(reports)
	var dates []time.Time
	for _, path := range reports {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		values, err := LoadsStream(data)
		if err != nil {
			return nil, err
		}
		var configs []any
		for _, v := range values {
			if o, ok := v.(Object); ok {
				if c, ok := o.Get("config"); ok {
					configs = append(configs, c)
				}
			}
		}
		if len(configs) != 1 {
			return nil, errors.New("missing scanner configuration: " + filepath.Base(path))
		}
		config, err := asObject(configs[0], "config")
		if err != nil {
			return nil, err
		}
		last, err := config.Need("db_last_modified")
		if err != nil {
			return nil, err
		}
		t, err := ParseTimestamp(last)
		if err != nil {
			return nil, err
		}
		dates = append(dates, t)
	}
	if len(dates) == 0 {
		return nil, errors.New("no vulnerability scanner reports")
	}
	licenseReports, err := filepath.Glob(filepath.Join(globEscape(filepath.Join(reportDir, "license")), "*"))
	if err != nil {
		return nil, err
	}
	sort.Strings(licenseReports)
	now := time.Now().UTC().Truncate(time.Microsecond)
	earliest := dates[0]
	for _, t := range dates[1:] {
		if t.Before(earliest) {
			earliest = t
		}
	}
	reportDigests := Object{}
	for _, p := range reports {
		sum, err := Digest(p)
		if err != nil {
			return nil, err
		}
		reportDigests = reportDigests.With(filepath.Base(p), sum)
	}
	govulncheck := Object{{"verdict", "pass"}, {"database_modified", ISOFormat(earliest)}, {"reports", reportDigests}}
	if upstream := upstreamDatabaseModified(); upstream != nil {
		govulncheck = govulncheck.With("database_upstream_modified", ISOFormat(*upstream))
	}
	locks := Object{}
	for _, n := range lockedFiles {
		sum, err := Digest(filepath.Join(root, n))
		if err != nil {
			return nil, err
		}
		locks = locks.With(n, sum)
	}
	licenseDigests := Object{}
	for _, p := range licenseReports {
		if isRegular(p) {
			sum, err := Digest(p)
			if err != nil {
				return nil, err
			}
			licenseDigests = licenseDigests.With(filepath.Base(p), sum)
		}
	}
	graphsDigest, err := canonicalDigest(graphs)
	if err != nil {
		return nil, err
	}
	record := Object{{"schema", EvidenceSchema}, {"commit", commit}, {"generated_at", ISOFormat(now)},
		{"locks", locks},
		{"license", Object{{"verdict", "pass"}, {"reports", licenseDigests}}},
		{"govulncheck", govulncheck},
		{"module_graphs", graphs}, {"module_graphs_sha256", graphsDigest}}
	// Round-trip through JSON so verify sees exactly what is written.
	decoded, err := Loads([]byte(MustDumps(record, DumpOptions{})))
	if err != nil {
		return nil, err
	}
	if err := VerifyReceipt(decoded.(Object), root, commit, now); err != nil {
		return nil, err
	}
	return record, nil
}

func globEscape(p string) string {
	r := strings.NewReplacer("*", `\*`, "?", `\?`, "[", `\[`)
	return r.Replace(p)
}

func scopeGraph(scope string, raw []byte) (Object, error) {
	values, err := LoadsStream(raw)
	if err != nil {
		return nil, err
	}
	modules := []any{}
	var main any
	for _, v := range values {
		m, err := asObject(v, "module")
		if err != nil {
			return nil, err
		}
		effective := m
		replace, hasReplace := m.Get("Replace")
		if hasReplace {
			if effective, err = asObject(replace, "Replace"); err != nil {
				return nil, err
			}
		}
		field := func(o Object, k string, def any) any {
			if v, ok := o.Get(k); ok {
				return v
			}
			return def
		}
		path, err := m.Need("Path")
		if err != nil {
			return nil, err
		}
		item := Object{{"path", path}, {"version", field(m, "Version", "")}, {"main", field(m, "Main", false)},
			{"sum", field(m, "Sum", "")}, {"go_mod_sum", field(m, "GoModSum", "")}}
		gomod := ""
		if g := field(effective, "GoMod", nil); truthy(g) {
			gomod = pyStr(g)
		}
		pruned := false
		if gomod != "" {
			sum, err := Digest(gomod)
			if err != nil {
				return nil, err
			}
			item = item.With("go_mod_sha256", sum)
		} else {
			item = item.With("go_mod_downloaded", false)
			if s, _ := item.Get("go_mod_sum"); !truthy(s) {
				// `go list -m all` enumerates the full graph, but under module
				// pruning a module no build needs has no go.sum line at all and
				// is never downloaded; record it as pruned instead of pretending
				// it has a lock. go verifies that such a module cannot reach a
				// build; the receipt only records that fact.
				item = item.With("go_mod_pruned", true)
				pruned = true
			}
		}
		moduleDir := ""
		if dir := field(effective, "Dir", nil); truthy(dir) {
			moduleDir = pyStr(dir)
		} else if gomod != "" {
			moduleDir = filepath.Dir(gomod)
		}
		// A pruned module may still sit extracted in a shared module cache from
		// another build; its go.sum there is not this scope's lock data.
		if !pruned && moduleDir != "" && isRegular(filepath.Join(moduleDir, "go.sum")) {
			sum, err := Digest(filepath.Join(moduleDir, "go.sum"))
			if err != nil {
				return nil, err
			}
			item = item.With("go_sum_sha256", sum)
		}
		if hasReplace {
			replacement := Object{}
			for _, k := range []string{"Path", "Version", "Sum", "GoModSum"} {
				if v, ok := effective.Get(k); ok {
					replacement = replacement.With(k, v)
				}
			}
			item = item.With("replacement", replacement)
		}
		if truthy(field(m, "Main", false)) {
			main = path
		}
		modules = append(modules, item)
	}
	locks := Object{}
	// Capture nested module locks too: replacing a parent module must not
	// silently leave the scanned command/nested module's locks unbound.
	err = filepath.WalkDir(scope, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == scope {
				return err
			}
			return nil
		}
		name := d.Name()
		if (name == "go.mod" || name == "go.sum") && path != scope && !contains(pathParts(path), ".git") && isRegular(path) {
			rel, err := filepath.Rel(scope, path)
			if err != nil {
				return err
			}
			sum, err := Digest(path)
			if err != nil {
				return err
			}
			locks = locks.With(filepath.ToSlash(rel), sum)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.SliceStable(modules, func(i, j int) bool {
		a, _ := modules[i].(Object).Get("path")
		b, _ := modules[j].(Object).Get("path")
		return codePointLess(pyStr(a), pyStr(b))
	})
	return Object{{"module", main}, {"locks", locks}, {"modules", modules}}, nil
}

// VerifyDistribution binds the receipt's dist manifest to the files in dir.
func VerifyDistribution(record Object, directory string) error {
	distribution, err := getObject(record, "distribution")
	if err != nil {
		return err
	}
	commit, err := record.Need("commit")
	if err != nil {
		return err
	}
	schema, _ := distribution.Get("schema")
	source, _ := distribution.Get("source_sha")
	if !pyEqual(schema, "bashy-dist-v1") || !pyEqual(source, commit) {
		return errors.New("distribution is not bound to the frozen source")
	}
	av, ok := distribution.Get("assets")
	if !ok {
		av = []any{}
	}
	assets, ok := av.([]any)
	if !ok {
		return errors.New("distribution assets is not a list")
	}
	names := map[string]bool{}
	for _, a := range assets {
		asset, err := asObject(a, "asset")
		if err != nil {
			return err
		}
		n, err := needString(asset, "name")
		if err != nil {
			return err
		}
		if names[n] || pyPathName(n) != n {
			return errors.New("invalid distribution asset names")
		}
		names[n] = true
	}
	if len(names) == 0 {
		return errors.New("invalid distribution asset names")
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return err
	}
	files := map[string]bool{}
	for _, e := range entries {
		if isRegular(filepath.Join(directory, e.Name())) {
			files[e.Name()] = true
		}
	}
	if len(files) != len(names) {
		return errors.New("distribution asset set differs")
	}
	for n := range names {
		if !files[n] {
			return errors.New("distribution asset set differs")
		}
	}
	for _, a := range assets {
		asset := a.(Object)
		name, _ := asset.Get("name")
		path := filepath.Join(directory, name.(string))
		sum, err := Digest(path)
		if err != nil {
			return err
		}
		fi, err := os.Stat(path)
		if err != nil {
			return err
		}
		want, err := asset.Need("sha256")
		if err != nil {
			return err
		}
		size, err := asset.Need("size")
		if err != nil {
			return err
		}
		if !pyEqual(want, sum) || !pyEqual(size, fi.Size()) {
			return errors.New("distribution digest differs: " + name.(string))
		}
	}
	return nil
}

// pyPathName is pathlib.PurePosixPath(n).name.
func pyPathName(n string) string {
	var parts []string
	for _, p := range strings.Split(n, "/") {
		if p != "" && p != "." {
			parts = append(parts, p)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return parts[len(parts)-1]
}

const evidenceUsage = "usage: release evidence [-h] [--root ROOT] [--commit COMMIT] [--reports REPORTS] [--scope SCOPE] [--dist-manifest DIST_MANIFEST] [--dist DIST] {collect,verify} receipt"

// New distribution receipts require the candidate inventory. Verification
// of existing receipts is independent of this collection step.
func bindInventory(record Object, path string) (Object, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	raw, err := Loads(data)
	if err != nil {
		return nil, err
	}
	inv, err := asObject(raw, path)
	if err != nil {
		return nil, err
	}
	commit, _ := record.Get("commit")
	candidate, _ := needString(inv, "candidate")
	scope, _ := needString(inv, "scope")
	schema, _ := needString(inv, "schema")
	counts, ok := inv.Get("counts")
	if scope != "release" || schema != "bashy.independence.v1" || candidate == "" || candidate != commit || !ok {
		return nil, fmt.Errorf("wrong independence inventory for %v", commit)
	}
	return record.With("independence", Object{{"sha256", fmt.Sprintf("%x", sha256.Sum256(data))}, {"counts", counts}}), nil
}

// mainEvidence is the `evidence` subcommand (formerly
// scripts/local-release-evidence.py).
func mainEvidence(args []string) int {
	p := newArgParser("release evidence", evidenceUsage)
	root := p.str("--root", ".")
	commit := p.str("--commit", "")
	reports := p.str("--reports", "")
	scopes := p.list("--scope")
	distManifest := p.str("--dist-manifest", "")
	dist := p.str("--dist", "")
	rest, code := p.parse(args)
	if code >= 0 {
		return code
	}
	if len(rest) < 2 {
		return p.fail("the following arguments are required: action, receipt")
	}
	if len(rest) > 2 {
		return p.fail("unrecognized arguments: " + strings.Join(rest[2:], " "))
	}
	action, receipt := rest[0], rest[1]
	if action != "collect" && action != "verify" {
		return p.fail(fmt.Sprintf("argument action: invalid choice: %s (choose from 'collect', 'verify')", pyRepr(action)))
	}
	report := func(err error) int {
		fmt.Fprintln(os.Stderr, "local release security receipt: "+err.Error())
		return 1
	}
	if action == "collect" {
		if *reports == "" || len(*scopes) == 0 {
			return p.fail("collect requires --reports and --scope")
		}
		record, err := CollectReceipt(resolvePath(*root), *reports, *scopes)
		if err != nil {
			return report(err)
		}
		if *distManifest != "" {
			data, err := os.ReadFile(*distManifest)
			if err != nil {
				return report(err)
			}
			manifest, err := Loads(data)
			if err != nil {
				return report(err)
			}
			record = record.With("distribution", manifest)
			record, err = bindInventory(record, filepath.Join(*reports, "independence.json"))
			if err != nil {
				return report(err)
			}
		}
		text, err := Dumps(record, DumpOptions{Indent: 2, SortKeys: true})
		if err != nil {
			return report(err)
		}
		if err := os.WriteFile(receipt, []byte(text+"\n"), 0o666); err != nil {
			return report(err)
		}
	} else {
		data, err := os.ReadFile(receipt)
		if err != nil {
			return report(err)
		}
		v, err := Loads(data)
		if err != nil {
			return report(err)
		}
		record, err := asObject(v, "receipt")
		if err != nil {
			return report(err)
		}
		if err := VerifyReceipt(record, *root, *commit, time.Now().UTC()); err != nil {
			return report(err)
		}
		if *dist != "" {
			if err := VerifyDistribution(record, *dist); err != nil {
				return report(err)
			}
		}
	}
	fmt.Println("local release security receipt: PASS")
	return 0
}
