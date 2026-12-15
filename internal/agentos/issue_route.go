package agentos

import (
	"context"
	"slices"
	"strings"

	"github.com/qiangli/yoke/pkg/ask"
	"github.com/qiangli/yoke/pkg/issue"
)

func routeFiledIssue(ctx context.Context, filed issue.Filed, report issue.Issue) error {
	// A new item, a promoted park or a recurrence after a fix (L1) is
	// news for triage; a plain repeat only raised the count.
	if !filed.Created && !filed.Reopened && !filed.Promoted {
		return nil
	}
	// The release seat handles the mechanical root. Only child bugs need
	// an agent triage request, otherwise the root leaves a second open ask.
	if report.Source == "upkeep" && report.Kind == issue.KindUpgrade {
		return nil
	}
	app, _ := ctx.Value(issueAppKey{}).(string)
	if app == "" {
		// feedback request --app files into the app's own list and names it.
		app = report.App
	}
	if app == "" && report.Source == "console" && report.Kind == "runtime" {
		// The pinned console detector qualifies its incident signature by app.
		app, _, _ = strings.Cut(report.Signature, "\x00")
	}
	title, _, _ := strings.Cut(strings.TrimSpace(report.Text), "\n")
	title = strings.Join(strings.Fields(title), " ")
	if runes := []rune(title); len(runes) > 100 {
		title = string(runes[:100]) + "…"
	}
	// A second sighting asks a new question. Reusing the original title
	// would replay the park decision as a precedent.
	if filed.Promoted {
		title = "second sighting: " + title
	} else if filed.Reopened {
		title = "recurred after fix: " + title
	}
	if app == "" {
		_, err := ask.RaiseTriage(ctx, filed.ID, title, report.Kind, "")
		return err
	}
	labels := slices.Clone(report.Labels)
	for _, label := range []string{report.Source, report.Kind, report.Tier} {
		if label != "" && !slices.Contains(labels, label) {
			labels = append(labels, label)
		}
	}
	_, err := ask.RaiseTriageApp(ctx, app, filed.ID, app+": "+title, report.Kind, "", labels)
	return err
}
