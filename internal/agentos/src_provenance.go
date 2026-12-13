package agentos

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/qiangli/yoke/pkg/src"
)

// srcRepoProvenance is one fetched repo's provenance: the State tier
// vocabulary plus the two pins it was derived from. It mirrors
// src.RepoState with the repo name attached, so doctor rows and the fleet
// registry record carry the same fields.
type srcRepoProvenance struct {
	Repo  string `json:"repo"`
	State string `json:"state"`
	Base  string `json:"base"`
	Local string `json:"local"`
}

// fetchedSrcRepos discovers checkout roots without walking their contents or
// the bookkeeping trees. Keep the relative path so forks with the same
// basename are reported independently.
func fetchedSrcRepos(home string) []string {
	root := src.SrcDir(home)
	var out []string
	_ = filepath.WalkDir(root, func(dir string, entry fs.DirEntry, err error) error {
		if err != nil || dir == root || !entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, dir)
		if err != nil || strings.HasPrefix(entry.Name(), ".") {
			return filepath.SkipDir
		}
		rel = filepath.ToSlash(rel)
		depth := strings.Count(rel, "/")
		if depth == 0 || depth == 2 || strings.HasPrefix(rel, "local/") {
			if isDirPath(filepath.Join(dir, ".git")) {
				out = append(out, rel)
				return filepath.SkipDir
			}
			if depth != 0 {
				return filepath.SkipDir
			}
		}
		return nil
	})
	return out
}

// srcProvenance reports every fetched repo's State. It always computes the
// state through src.State (pristine versus local diff): a repo whose state
// cannot be determined is reported as unknown, never as pristine.
func srcProvenance(home string) []srcRepoProvenance {
	var out []srcRepoProvenance
	seen := map[string]bool{}
	for _, repo := range fetchedSrcRepos(home) {
		dir, err := src.CheckoutDestination(home, repo)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			out = append(out, srcRepoProvenance{Repo: repo, State: "unknown"})
			continue
		}
		if seen[dir] {
			continue
		}
		seen[dir] = true
		st, err := src.State(home, repo)
		if err != nil {
			out = append(out, srcRepoProvenance{Repo: repo, State: "unknown"})
			continue
		}
		out = append(out, srcRepoProvenance{Repo: repo, State: st.State, Base: st.Base, Local: st.Local})
	}
	return out
}

// aggregateSrcState folds per-repo tiers into one host verdict:
// modified-protected wins over modified wins over pristine. Unknown only
// wins when nothing stronger was observed — it never masks a divergence,
// and pristine is reported only when every fetched repo checked pristine.
func aggregateSrcState(rows []srcRepoProvenance) string {
	state := src.StatePristine
	sawUnknown := false
	for _, r := range rows {
		switch r.State {
		case src.StateModifiedProtected:
			return src.StateModifiedProtected
		case src.StateModified:
			state = src.StateModified
		case src.StatePristine:
		default:
			sawUnknown = true
		}
	}
	if state == src.StatePristine && sawUnknown {
		return "unknown"
	}
	return state
}

// shortSHA12 abbreviates a commit SHA for human output. Full SHAs stay in
// JSON; human lines carry no hostnames, user ids, or cloudbox internals.
func shortSHA12(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}
