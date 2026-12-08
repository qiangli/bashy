package agentos

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/qiangli/yoke/pkg/issue"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/src"
	"github.com/qiangli/yoke/pkg/todo"
)

type issueAppKey struct{}

func fileAppIssue(ctx context.Context, store *issue.Store, app string, report issue.Issue) (issue.Filed, error) {
	// Qualify deduplication by app, not by reporter: the same request from
	// many people is one todo whose count shows how many asked (Sprint 812).
	// Every reporter still gets the reply through the shared reply record.
	report.Signature = strings.Join([]string{app, report.Source, report.Kind,
		strings.ToLower(strings.Join(strings.Fields(report.Text), " "))}, "\x00")
	return issue.File(context.WithValue(ctx, issueAppKey{}, app), store, report)
}

func (s *siteMCP) fileSiteIssue(ctx context.Context, caller siteCaller, ref string, in siteRequestInput) error {
	app, err := shapeAppLookup(s.app)
	if err != nil {
		return err
	}
	owner := (shape.Service{App: app}).Owner()
	if cfg, ok := readMCPOutpostConfig(); ok && s.outpost && owner == "" {
		owner = cfg.ownerEmail()
	}
	if !s.outpost && owner == "" {
		owner = caller.Principal
	}
	if owner == "" {
		return errors.New("site request: shaped app owner is not configured")
	}
	tier, reporter := "visitor", siteRequestVisitor(caller)
	if caller.Tier == siteTierMember || caller.Tier == siteTierOwner {
		tier, reporter = caller.Tier, caller.Principal
	}
	store, err := todo.UserStoreAt(src.Home(), owner)
	if err != nil {
		return err
	}
	filed, err := fileAppIssue(ctx, store, s.app, issue.Issue{
		Source: "site", Kind: in.Kind, Tier: tier, Reporter: reporter, Text: in.Question, Ref: ref,
	})
	if filed.ID == "" {
		return err
	}
	if err != nil {
		siteRequestLogf("site_request routing failed for app %q todo %s: %v", s.app, filed.ID, err)
	}
	replyRef := ref
	if !filed.Created {
		item, err := todo.ResolveRef(store, filed.ID)
		if err != nil {
			return err
		}
		_, replyRef = feedbackMetadata(item)
	}
	record, err := json.Marshal(siteIssueRecord{App: s.app, Visitor: siteRequestVisitor(caller), ReplyRef: replyRef})
	if err != nil {
		return err
	}
	return writeFileAtomic(siteIssuePath(ref, "request.json"), record)
}

type siteIssueRecord struct {
	App      string
	Visitor  string
	ReplyRef string
}

func validSiteRequestRef(ref string) bool {
	_, err := hex.DecodeString(ref)
	return len(ref) == 32 && err == nil
}

func siteIssuePath(ref, filename string) string {
	return filepath.Join(src.Home(), "site-requests", ref, filename)
}

// Yoke persists File's intake metadata above the fenced report.
func feedbackMetadata(item *issue.Issue) (tier, ref string) {
	_, rest, _ := strings.Cut(item.Body, "\n\n")
	metadata, _, _ := strings.Cut(rest, "\n\n")
	tierLine, refLine, _ := strings.Cut(metadata, "\n")
	tier, _ = strconv.Unquote(strings.TrimPrefix(tierLine, "Tier: "))
	ref, _ = strconv.Unquote(strings.TrimPrefix(refLine, "Ref: "))
	return tier, ref
}
