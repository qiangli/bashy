package agentos

import (
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/qiangli/yoke/pkg/secrets"
	"github.com/qiangli/yoke/pkg/weave"
)

const gatewayLeaseTokenRefusalMsg = "gateway: sprint lease token files stay at the machine and cannot be read through the gateway.\n"

type sprintLeaseStoreSnapshot struct {
	storeDir   string
	realStore  string
	storeInfo  os.FileInfo
	tokenInfos []os.FileInfo
}

func sprintLeaseStoreDir() string {
	if dir, err := weave.SprintStoreDir(); err == nil && strings.TrimSpace(dir) != "" {
		return filepath.Clean(dir)
	}
	return filepath.Join(effectiveBashyHome(os.Getenv("BASHY_HOME")), "sprint")
}

func isSprintLeaseTokenFilename(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".token") || strings.HasPrefix(lower, ".lease-token-")
}

func loadSprintLeaseStoreSnapshot() sprintLeaseStoreSnapshot {
	dir := sprintLeaseStoreDir()
	snap := sprintLeaseStoreSnapshot{
		storeDir:  dir,
		realStore: resolvePathFollowSymlinks(dir),
	}
	if info, err := os.Stat(dir); err == nil {
		snap.storeInfo = info
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return snap
	}
	for _, entry := range entries {
		if !isSprintLeaseTokenFilename(entry.Name()) {
			continue
		}
		if info, err := os.Stat(filepath.Join(dir, entry.Name())); err == nil {
			snap.tokenInfos = append(snap.tokenInfos, info)
		}
	}
	return snap
}

// registerSprintLeaseTokens loads active lease token values from the sprint
// store into r so gateway answers never expose them while unrelated 64-hex
// digests stay readable.
func registerSprintLeaseTokens(r *secrets.Redactor) {
	dir := sprintLeaseStoreDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !isSprintLeaseTokenFilename(entry.Name()) {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(f, 512))
		f.Close()
		if readErr != nil {
			continue
		}
		tok := strings.TrimSpace(string(data))
		if tok == "" {
			continue
		}
		_ = r.Register("sprint-lease-token", tok)
		if upper := strings.ToUpper(tok); upper != tok {
			_ = r.Register("sprint-lease-token", upper)
		}
	}
}

// gatewayLeaseTokenRefusal reports a refusal message when a gateway command
// would open a sprint lease token file by any path spelling or traverse the
// sprint store with a recursive file reader.
func gatewayLeaseTokenRefusal(dir string, argv []string) string {
	if len(argv) == 0 {
		return ""
	}
	workDir := strings.TrimSpace(dir)
	if workDir == "" {
		workDir, _ = os.Getwd()
	}
	snap := loadSprintLeaseStoreSnapshot()
	searchDirs := []string{workDir}

	candidates := make([]string, 0, len(argv)*2)
	for _, arg := range argv[1:] {
		candidates = append(candidates, extractPathCandidates(arg)...)
	}
	// Collect any directory operands (for example tar -C DIR or git -C DIR)
	// so relative file arguments resolved against them are checked too.
	for _, cand := range candidates {
		for _, p := range resolveCandidatePaths(workDir, cand) {
			if info, err := os.Stat(p); err == nil && info.IsDir() {
				searchDirs = appendUniqueString(searchDirs, p)
			}
		}
	}

	for _, cand := range candidates {
		for _, base := range searchDirs {
			for _, p := range resolveCandidatePaths(base, cand) {
				if snap.isTokenFile(p) {
					return gatewayLeaseTokenRefusalMsg
				}
			}
		}
	}

	if gatewayCommandTraversesDirs(argv) {
		var targets []string
		hasExplicitTarget := false
		for _, cand := range candidates {
			if cand == "" || strings.HasPrefix(cand, "-") {
				continue
			}
			for _, base := range searchDirs {
				for _, p := range resolveCandidatePaths(base, cand) {
					if info, err := os.Stat(p); err == nil && info.IsDir() {
						hasExplicitTarget = true
						targets = appendUniqueString(targets, p)
					}
				}
			}
		}
		if !hasExplicitTarget && workDir != "" {
			targets = appendUniqueString(targets, workDir)
		}
		for _, target := range targets {
			if snap.dirReachesStore(target) {
				return gatewayLeaseTokenRefusalMsg
			}
		}
	}
	return ""
}

func (s sprintLeaseStoreSnapshot) isTokenFile(path string) bool {
	if path == "" {
		return false
	}
	if info, err := os.Stat(path); err == nil {
		for _, tokInfo := range s.tokenInfos {
			if os.SameFile(info, tokInfo) {
				return true
			}
		}
	}
	real := resolvePathFollowSymlinks(path)
	if real == "" {
		return false
	}
	if isSprintLeaseTokenFilename(filepath.Base(real)) && s.sameStoreDir(filepath.Dir(real)) {
		return true
	}
	return false
}

func (s sprintLeaseStoreSnapshot) sameStoreDir(dir string) bool {
	if dir == "" {
		return false
	}
	if s.storeInfo != nil {
		if info, err := os.Stat(dir); err == nil && os.SameFile(info, s.storeInfo) {
			return true
		}
	}
	realDir := resolvePathFollowSymlinks(dir)
	return realDir != "" && s.realStore != "" && filepath.Clean(realDir) == filepath.Clean(s.realStore)
}

func (s sprintLeaseStoreSnapshot) dirReachesStore(dir string) bool {
	if dir == "" {
		return false
	}
	realDir := resolvePathFollowSymlinks(dir)
	if s.sameStoreDir(dir) || s.sameStoreDir(realDir) {
		return true
	}
	// If dir is an ancestor of the sprint store, recursive traversal descends
	// into the store and opens its token files.
	if s.realStore != "" && realDir != "" {
		if rel, err := filepath.Rel(realDir, s.realStore); err == nil && filepath.IsLocal(rel) {
			return true
		}
	}
	if s.storeInfo != nil {
		cur := s.realStore
		for cur != "" {
			if info, err := os.Stat(cur); err == nil {
				if targetInfo, terr := os.Stat(dir); terr == nil && os.SameFile(info, targetInfo) {
					return true
				}
			}
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}
	if len(s.tokenInfos) > 0 || s.storeInfo != nil {
		if s.shallowContainsTokenOrStore(dir, 3, 512) {
			return true
		}
	}
	return false
}

func (s sprintLeaseStoreSnapshot) shallowContainsTokenOrStore(root string, maxDepth, maxEntries int) bool {
	type frame struct {
		path  string
		depth int
	}
	queue := []frame{{path: root, depth: 0}}
	seen := 0
	for len(queue) > 0 && seen < maxEntries {
		cur := queue[0]
		queue = queue[1:]
		entries, err := os.ReadDir(cur.path)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			seen++
			if seen > maxEntries {
				return false
			}
			child := filepath.Join(cur.path, entry.Name())
			if s.isTokenFile(child) {
				return true
			}
			if info, err := os.Stat(child); err == nil && info.IsDir() {
				if s.sameStoreDir(child) {
					return true
				}
				if cur.depth+1 < maxDepth && entry.Type()&os.ModeSymlink == 0 {
					queue = append(queue, frame{path: child, depth: cur.depth + 1})
				}
			}
		}
	}
	return false
}

// resolvePathFollowSymlinks resolves symlinks even when the final component
// does not exist or is a dangling symlink.
func resolvePathFollowSymlinks(path string) string {
	if path == "" {
		return ""
	}
	clean := filepath.Clean(path)
	if real, err := filepath.EvalSymlinks(clean); err == nil {
		return filepath.Clean(real)
	}
	// Walk up to the nearest existing ancestor, resolving any dangling symlink
	// along the way up to a small hop limit.
	cur := clean
	for hops := 0; hops < 16; hops++ {
		if target, err := os.Readlink(cur); err == nil {
			if !filepath.IsAbs(target) {
				target = filepath.Join(filepath.Dir(cur), target)
			}
			cur = filepath.Clean(target)
			if real, rerr := filepath.EvalSymlinks(cur); rerr == nil {
				return filepath.Clean(real)
			}
			continue
		}
		break
	}
	var tail []string
	walk := cur
	for {
		if real, err := filepath.EvalSymlinks(walk); err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				real = filepath.Join(real, tail[i])
			}
			return filepath.Clean(real)
		}
		parent := filepath.Dir(walk)
		if parent == walk {
			return clean
		}
		tail = append(tail, filepath.Base(walk))
		walk = parent
	}
}

func extractPathCandidates(arg string) []string {
	if arg == "" {
		return nil
	}
	out := []string{arg}
	if _, val, ok := strings.Cut(arg, "="); ok && val != "" {
		out = appendUniqueString(out, val)
	}
	if strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") && len(arg) > 2 {
		out = appendUniqueString(out, arg[2:])
		for i := 2; i < len(arg); i++ {
			if !isASCIILetter(arg[i-1]) {
				break
			}
			out = appendUniqueString(out, arg[i:])
		}
	}
	if strings.ContainsAny(arg, " \t\n\"'<>") {
		for _, tok := range strings.FieldsFunc(arg, func(r rune) bool {
			return r == ' ' || r == '\t' || r == '\n' || r == '"' || r == '\'' || r == '<' || r == '>' || r == ';'
		}) {
			if tok != "" {
				out = appendUniqueString(out, tok)
			}
		}
	}
	return out
}

func resolveCandidatePaths(baseDir, cand string) []string {
	if cand == "" {
		return nil
	}
	var out []string
	if filepath.IsAbs(cand) {
		out = append(out, cand)
	} else {
		if strings.HasPrefix(cand, "~/") {
			if home := os.Getenv("HOME"); home != "" {
				out = appendUniqueString(out, filepath.Join(home, cand[2:]))
			}
			if home, err := os.UserHomeDir(); err == nil && home != "" {
				out = appendUniqueString(out, filepath.Join(home, cand[2:]))
			}
		}
		if baseDir != "" {
			out = appendUniqueString(out, filepath.Join(baseDir, cand))
		}
	}
	return out
}

func gatewayCommandTraversesDirs(argv []string) bool {
	if len(argv) == 0 {
		return false
	}
	name := argv[0]
	switch name {
	case "find", "tar", "rg", "ag", "ack", "lens", "tree", "du":
		return true
	case "grep", "egrep", "fgrep":
		for _, arg := range argv[1:] {
			if arg == "--" {
				break
			}
			if arg == "--recursive" || arg == "--dereference-recursive" || arg == "--directories=recurse" || arg == "-drecurse" {
				return true
			}
			if strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") && strings.ContainsAny(arg[1:], "rR") {
				return true
			}
		}
		return false
	case "diff", "cp", "mv":
		for _, arg := range argv[1:] {
			if arg == "--" {
				break
			}
			if arg == "--recursive" || arg == "--archive" {
				return true
			}
			if strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") && strings.ContainsAny(arg[1:], "rRa") {
				return true
			}
		}
		return false
	}
	return false
}

func appendUniqueString(list []string, s string) []string {
	for _, existing := range list {
		if existing == s {
			return list
		}
	}
	return append(list, s)
}
