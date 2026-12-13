package agentos

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	outgit "github.com/qiangli/yoke/git"
)

type gitTagDates struct {
	creator, tagger, committer time.Time
}

func listGitTags(pattern string, keys []string) ([]string, error) {
	repo, err := outgit.OpenRepository(".")
	if err != nil {
		return nil, fmt.Errorf("tag: open repository: %w; run from within a Git repository", err)
	}
	refs, err := repo.Tags()
	if err != nil {
		return nil, fmt.Errorf("tag: read tag refs: %w; check repository integrity with git fsck", err)
	}
	defer refs.Close()

	var tags []string
	if err := refs.ForEach(func(ref *plumbing.Reference) error {
		name := ref.Name().Short()
		if pattern != "" {
			if match, _ := filepath.Match(pattern, name); !match {
				return nil
			}
		}
		tags = append(tags, name)
		return nil
	}); err != nil {
		return nil, fmt.Errorf("tag: read tag refs: %w; check repository integrity with git fsck", err)
	}
	slices.Sort(tags)
	if err := sortGitTags(repo, tags, keys); err != nil {
		return nil, err
	}
	return tags, nil
}

func sortGitTags(repo *gogit.Repository, tags, keys []string) error {
	if len(keys) == 0 {
		return nil
	}

	type sortKey struct {
		name    string
		reverse bool
	}
	order := make([]sortKey, 0, len(keys))
	var needDates bool
	for _, key := range keys {
		name, reverse := strings.CutPrefix(key, "-")
		switch name {
		case "refname", "version:refname", "v:refname":
		case "taggerdate", "creatordate", "committerdate":
			needDates = true
		default:
			return fmt.Errorf("tag: unsupported sort key %q; supported: refname, version:refname (v:refname), creatordate, taggerdate, committerdate, each optionally prefixed with -", key)
		}
		order = append(order, sortKey{name, reverse})
	}

	dates := make(map[string]gitTagDates)
	if needDates {
		for _, name := range tags {
			value, err := readGitTagDates(repo, name)
			if err != nil {
				return fmt.Errorf("tag %q: read date fields: %w; check repository integrity with git fsck", name, err)
			}
			dates[name] = value
		}
	}
	// Keep refname order when all explicit keys tie.
	slices.SortStableFunc(tags, func(a, b string) int {
		for i := len(order) - 1; i >= 0; i-- {
			key := order[i]
			if result := compareGitTags(a, b, dates, key.name); result != 0 {
				if key.reverse {
					return -result
				}
				return result
			}
		}
		return 0
	})
	return nil
}

func compareGitTags(a, b string, dates map[string]gitTagDates, key string) int {
	switch key {
	case "version:refname", "v:refname":
		return compareGitTagVersions(a, b)
	case "creatordate":
		return dates[a].creator.Compare(dates[b].creator)
	case "taggerdate":
		return dates[a].tagger.Compare(dates[b].tagger)
	case "committerdate":
		return dates[a].committer.Compare(dates[b].committer)
	default: // refname
		return strings.Compare(a, b)
	}
}

func readGitTagDates(repo *gogit.Repository, name string) (gitTagDates, error) {
	var dates gitTagDates
	ref, err := repo.Reference(plumbing.NewTagReferenceName(name), true)
	if err != nil {
		return dates, err
	}
	obj, err := repo.Object(plumbing.AnyObject, ref.Hash())
	if err != nil {
		return dates, err
	}
	switch obj := obj.(type) {
	case *object.Tag:
		// Git reads unstarred date fields from the tag object itself.
		dates.tagger = obj.Tagger.When
		dates.creator = dates.tagger
	case *object.Commit:
		dates.committer = obj.Committer.When
		dates.creator = dates.committer
	}
	return dates, nil
}

func compareGitTagVersions(a, b string) int {
	isDigit := func(c byte) bool { return '0' <= c && c <= '9' }
	// Find the first differing byte and track the start of its digit run.
	i, runStart := 0, 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		if !isDigit(a[i]) {
			runStart = i + 1
		}
		i++
	}
	aDigit := i < len(a) && isDigit(a[i])
	bDigit := i < len(b) && isDigit(b[i])
	if runStart < i && a[runStart] == '0' {
		// Git compares zero-prefixed runs lexically, with additional
		// leading zeros sorting first (including runs made only of zeros).
		if strings.Trim(a[runStart:i], "0") == "" && aDigit != bDigit {
			if aDigit {
				return -1
			}
			return 1
		}
	} else if aDigit && bDigit && a[runStart] != '0' && b[runStart] != '0' {
		// Compare lengths before digits to avoid integer overflow.
		aEnd, bEnd := i, i
		for aEnd < len(a) && isDigit(a[aEnd]) {
			aEnd++
		}
		for bEnd < len(b) && isDigit(b[bEnd]) {
			bEnd++
		}
		if result := cmp.Compare(aEnd, bEnd); result != 0 {
			return result
		}
	}
	return strings.Compare(a[i:], b[i:])
}
