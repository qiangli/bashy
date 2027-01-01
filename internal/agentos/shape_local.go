package agentos

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/qiangli/bashy/internal/agentos/adapterembed"
	"github.com/qiangli/yoke/pkg/capability"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/issue"
	"github.com/qiangli/yoke/pkg/principal"
	"github.com/qiangli/yoke/pkg/shape"
	"github.com/qiangli/yoke/pkg/src"
	"github.com/qiangli/yoke/pkg/todo"
	"github.com/qiangli/yoke/pkg/webconsole"
)

var shapeCallerIdentity = principal.ResolveCaller

// preferredShapingAgent resolves the machine's preferred worker the same
// way chat picks one when none is named: the fleet `roles` roster's worker
// entry first, otherwise the strongest operable fleet agent. It returns ""
// when the machine has configured no worker at all.
var preferredShapingAgent = func() string {
	cat := fleet.New()
	if v := strings.TrimSpace(cat.RosterRole(fleet.RosterRoles, "worker", "")); v != "" {
		if strings.Contains(v, ":") {
			return v
		}
		if a, ok := cat.Agent(v); ok {
			return a.MatrixKey()
		}
		return v
	}
	agents, _ := cat.Agents()
	type pick struct {
		key  string
		band int
		name string
	}
	var picks []pick
	for _, a := range agents {
		if a.Retired != nil {
			continue // the launcher refuses a retired agent
		}
		_, tool, model, err := cat.Binding(a.Name)
		if err != nil {
			continue
		}
		if ok, _ := capability.Operable(tool.Name); !ok {
			continue
		}
		picks = append(picks, pick{key: a.MatrixKey(), band: model.Band, name: a.Name})
	}
	sort.SliceStable(picks, func(i, j int) bool {
		if picks[i].band != picks[j].band {
			return picks[i].band > picks[j].band
		}
		return picks[i].name < picks[j].name
	})
	if len(picks) == 0 {
		return ""
	}
	return picks[0].key
}

var newShapingDelegate = func(agent string) shape.Delegator {
	return shape.BashyDelegate{Agent: agent}
}

var shapeAppLookup = func(name string) (shape.App, error) {
	if name == "console" {
		return webconsole.ConsoleShapeApp(src.Home()), nil
	}
	a, ok := fleet.New().App(name)
	// Unregistered bashy is the reserved record-only target; a registered
	// bashy app keeps its source-tier lifecycle.
	if !ok && shape.IsBashyTarget(name) {
		return shape.BashyApp(), nil
	}
	if !ok {
		return shape.App{}, fmt.Errorf("shape: app %q is not registered", name)
	}
	if !a.IsShaped() {
		return shape.App{}, fmt.Errorf("shape: app %q is not a shaped app", name)
	}
	source, err := src.ResolveLegacySource(src.Home(), a.Name, a.Source)
	if err != nil {
		return shape.App{}, err
	}
	app := shape.App{Name: a.Name, SourceDir: source, Shaping: a.Shaping, Upstream: a.Upstream}
	if a.Shaping != nil && a.Shaping.Kind == "cli" {
		path, revision, err := shapeCLIRelease(a.Name)
		if err != nil {
			return shape.App{}, err
		}
		app.ReleasePath, app.ReleaseRevision = path, revision
	}
	return app, nil
}

var shapeServiceOptions = shape.ProductionOptions
var shapeSubmit = func(ctx context.Context, svc shape.Service, caller shape.Caller, revision string, opts shape.SubmitOptions) (shape.Submission, error) {
	return svc.Submit(ctx, caller, revision, opts)
}
var shapeTrackingRoot = func(actor string) (string, error) {
	store, _, err := todo.ResolveStore(actor, false, false, "")
	if err != nil {
		return "", err
	}
	return store.Dir(), nil
}

func executeShapeCLI(ctx context.Context, r shapeCLIRequest) (any, error) {
	if r.Verb == "status" && r.All {
		return executeShapeStatusAll(ctx, r)
	}
	if r.Verb == "accept-db" {
		isAgent := (r.Caller == nil && shapeCallerIdentity().IsAgent()) ||
			(r.Caller != nil && (strings.EqualFold(strings.TrimSpace(r.Caller.Tier), "agent") || strings.EqualFold(strings.TrimSpace(r.Caller.Actor), "autonomy")))
		if isAgent {
			return nil, fmt.Errorf("%w: an agent cannot accept a database change by itself; the person who may approve must run `bashy shape accept-db %s %s` or accept it in the console", shape.ErrUnauthorized, r.App, r.ID)
		}
	}
	if r.Source.Kind == "genie" && (r.Remote != "" || strings.HasPrefix(r.App, shapeSrcPrefix) || shape.IsBashyTarget(r.App)) {
		return nil, fmt.Errorf("shape: genie requires a local shaped app; list apps with bashy app list")
	}
	if selector, source := strings.CutPrefix(r.App, shapeSrcPrefix); source {
		return executeShapeSource(ctx, r, selector)
	}
	if r.Test != "" {
		return nil, fmt.Errorf("shape: --test is for a managed source checkout; run bashy shape wish src/REPO REQUEST --test CMD, or drop --test for app %s", r.App)
	}
	if r.Rework != "" {
		return nil, fmt.Errorf("shape: --rework is for a managed source checkout; run bashy shape wish src/REPO --rework ID NOTE, or drop --rework for app %s", r.App)
	}
	if r.Remote != "" {
		return executeShapeRemote(ctx, r)
	}
	if r.App == "console" {
		app := webconsole.ConsoleShapeApp(src.Home())
		if err := app.Seed(); err != nil {
			return nil, err
		}
	}
	app, lookupErr := shapeAppLookup(r.App)
	if r.Owner != "" {
		app.Owner = r.Owner
	}
	hostKind := lookupErr == nil && app.Shaping != nil && app.Shaping.Kind != "" && app.Shaping.Kind != "web"
	profilePage := lookupErr == nil && app.Shaping != nil && app.Shaping.ProfilePage != nil
	if !hostKind && !profilePage {
		// Keep explicit version operations on the requested principal. Undo
		// must instead use the same owner line as wish, approve and status.
		switch r.Verb {
		case "history":
			return src.History("", r.App, r.User)
		case "restore":
			return src.RestoreSealed(ctx, "", r.App, r.ID, r.User, src.RestoreSealedOptions{})
		case "release":
			return src.Release("", r.App, r.ID, r.User, src.ReleaseOptions{Repair: r.Repair, Contract: r.Contract})
		case "offer":
			return src.Offer("", r.App, r.ID, r.User, src.OfferOptions{To: r.To, All: r.All})
		case "adopt":
			return src.Adopt("", r.App, r.ID, r.User, src.AdoptOptions{Preview: r.Preview})
		}
	}
	// A local owner call on a console-served web app (no bound owner) uses the
	// line the site MCP files on and the console serves: the host owner line
	// (webconsole.HostOwnerPrincipal). Otherwise the owner's CLI reads the
	// email-keyed queue while the site files member candidates under the host
	// owner line, and `shape status` comes back empty. A self-served app keeps
	// the owner's own line on both sides.
	if lookupErr == nil && r.Owner == "" && r.Caller == nil && !hostKind && !profilePage {
		if line := siteHostOwnerLine(); line != "" && shapeLocalOnHostLine(r.App, r.User, line) {
			app.Owner, r.User = line, line
		}
	}
	if r.Verb == "undo" && r.Caller == nil && !hostKind && !profilePage {
		return src.UndoSealed(ctx, "", r.App, r.User, src.RestoreSealedOptions{})
	}
	if lookupErr != nil {
		return nil, lookupErr
	}
	opts := shapeServiceOptions(src.Home())
	opts.GenieTemplates = adapterembed.FS
	opts.Track = shape.NewTracking(src.Home())
	opts.Client = r.Client
	opts.Notify = shapeNotify(app.Name)
	if r.Source.Kind != "genie" && r.Verb == "wish" && r.From == "" && strings.TrimSpace(r.Agent) == "" && opts.Delegate == nil {
		if pref := preferredShapingAgent(); pref != "" {
			r.Agent = pref
		} else {
			return nil, fmt.Errorf("%w: shape: no shaping agent configured; set one with: bashy shape --agent TOOL:MODEL wish %s %q (or name the preferred worker in the fleet roles roster)", errShapePending, r.App, r.Request)
		}
	}
	if r.Agent != "" {
		opts.Delegate = newShapingDelegate(r.Agent)
	}
	svc := shape.Service{App: app, Options: opts}
	caller := shape.Caller{Principal: r.User, Actor: r.Actor, RepresentedUser: r.User}
	if r.Caller != nil {
		caller = *r.Caller
	}
	if profilePage {
		switch r.Verb {
		case "undo":
			return svc.UndoProfilePage(ctx, caller)
		case "history":
			if _, err := svc.Status(ctx, caller); err != nil {
				return nil, err
			}
			return src.History("", r.App, svc.Owner())
		case "restore", "release", "offer", "adopt", "autonomy":
			return nil, fmt.Errorf("shape: %s is unavailable for profile pages", r.Verb)
		}
	}
	if r.Verb == "autonomy" {
		// Owner-set level (shape.Service.SetLevel refuses any other tier). An
		// empty Request reads the level in force; "unset" clears it.
		if r.Level == "" {
			level, err := svc.Level(shape.Candidate{RepresentedUser: r.ForUser})
			if level == "" {
				level = "unset"
			}
			return map[string]string{"app": app.Name, "user": r.ForUser, "level": level}, err
		}
		level := r.Level
		if level == "unset" {
			level = ""
		}
		if r.Caller == nil {
			// The local owner verb: direct.
			if err := svc.SetLevel(caller, r.ForUser, level); err != nil {
				return nil, err
			}
			return map[string]string{"app": app.Name, "user": r.ForUser, "level": r.Level}, nil
		}
		// A gateway or site call: narrowing applies at once; widening to
		// auto waits for the owner's digest-bound confirmation.
		svc.Options.Confirm = shapeConfirm
		ch, err := svc.ChangeLevel(ctx, caller, r.ForUser, level)
		if err != nil {
			return nil, err
		}
		res := map[string]string{"app": app.Name, "user": r.ForUser, "level": r.Level}
		if ch.Waiting {
			res["level"], res["status"], res["digest"], res["text"] = "", "needs-approval", ch.Digest, ch.Text
			if cur, e := svc.Level(shape.Candidate{RepresentedUser: r.ForUser}); e == nil {
				res["level"] = cur
			}
		}
		return res, nil
	}
	if r.Verb == "ledger" {
		// The host CLI is the operator's view; an authenticated in-process
		// caller gets the view its identity allows.
		return svc.Ledger(caller, r.Caller == nil, r.ID, r.MaxBytes)
	}
	if hostKind {
		switch r.Verb {
		case "status":
			host, err := svc.HostStatus(ctx, caller)
			if err != nil {
				return host, err
			}
			state, err := svc.Status(ctx, caller)
			if err != nil {
				return host, err
			}
			return shapeHostStatusView{Status: state, Host: host}, nil
		case "history":
			return src.History("", r.App, shape.HostPrincipal)
		case "undo":
			return svc.HostUndo(ctx, caller)
		case "restore":
			return svc.HostRestore(ctx, caller, r.ID)
		case "release":
			return src.Release("", r.App, r.ID, shape.HostPrincipal, src.ReleaseOptions{Repair: r.Repair, Contract: r.Contract, Actor: r.Actor})
		case "incident":
			return nil, fmt.Errorf("shape: native CLI/service incident repair is not supported in this MVP; web incidents are unchanged")
		case "offer", "adopt":
			return nil, fmt.Errorf("shape: %s is not supported for host-kind artifacts in this MVP; web sharing is unchanged", r.Verb)
		case "preview":
			if svc.Kind() == "cli" {
				return svc.RunProgramPreview(ctx, caller, r.ID, r.PreviewArgs...)
			}
			return svc.PreviewProgram(ctx, caller, r.ID)
		}
	}
	wish := shape.Wish{Source: r.Source, Request: r.Request, Page: r.Page, Element: r.Element, Story: r.Story, Todo: r.Todo, Reproduction: r.Reproduction, Expected: r.Expected, Evidence: r.Evidence}
	if r.Source.Kind == "genie" {
		if r.From != "" {
			if strings.TrimSpace(wish.Request) == "" {
				wish.Request = "Updated summary settings from a local wish"
			}
			return svc.Import(ctx, caller, wish, r.From)
		}
		return svc.Wish(ctx, caller, wish)
	}
	if r.Verb == "wish" {
		root, err := shapeTrackingRoot(r.Actor)
		if err != nil {
			return nil, err
		}
		wish.TrackingRoot = root
		if r.From != "" && strings.TrimSpace(wish.Request) == "" {
			wish.Request = "Import hand-made app changes"
		}
	}
	switch r.Verb {
	case "pull":
		return svc.PullSource(ctx, caller)
	case "push":
		candidate, err := svc.PushPatch(ctx, caller, r.BaseRevision, r.Patch, r.PatchMetadata)
		if err != nil {
			return nil, err
		}
		return map[string]string{
			"id": candidate.ID, "status": candidate.Status, "principal": candidate.Principal,
			"activation_principal": candidate.ActivationPrincipal, "base_rev": candidate.BaseRev, "rev": candidate.Rev,
		}, nil
	case "submit":
		submitOpts := shape.SubmitOptions{Story: r.Story}
		if r.Story != "" {
			root, err := shapeTrackingRoot(r.Actor)
			if err != nil {
				return nil, err
			}
			submitOpts.TrackingRoot = root
		}
		return shapeSubmit(ctx, svc, caller, r.ID, submitOpts)
	case "status":
		return svc.Status(ctx, caller)
	case "request-approve":
		if _, err := svc.Show(ctx, caller, r.ID); err != nil {
			return nil, err
		}
		request, err := svc.FileRequest(ctx, caller, shape.Wish{Source: shape.Source{Kind: "suggestion", Ref: r.ID}, Request: "Approve candidate " + r.ID})
		if err != nil {
			return nil, err
		}
		return map[string]string{"id": request.ID, "candidate_id": r.ID, "status": request.Status,
			"message": "requested: the owner has been asked to approve candidate " + r.ID,
			"check":   "Call shape_list for this app to check the request state."}, nil
	case "wish":
		if r.From != "" {
			return svc.Import(ctx, caller, wish, r.From)
		}
		if hostKind || profilePage || shape.IsBashyTarget(app.Name) {
			return svc.Wish(ctx, caller, wish)
		}
		candidate, err := webconsole.LocalShapeWish(ctx, app, caller, opts, wish)
		if err == nil && candidate.Kind == shape.KindRequest && caller.Tier == siteTierMember {
			store := todo.AppStore(src.Home(), app.Name)
			_, err = fileAppIssue(ctx, store, app.Name, issue.Issue{
				Source: "shape", Kind: issue.KindFeature, Tier: siteTierMember,
				Reporter: caller.Principal, Text: wish.Request, Ref: candidate.ID,
			})
		}
		return candidate, err
	case "show":
		return svc.Show(ctx, caller, r.ID)
	case "diff":
		return svc.Diff(ctx, caller, r.ID)
	case "verify":
		c, err := svc.Verify(ctx, caller, r.ID)
		if c.Verdict != nil && !c.Verdict.Pass {
			if fix := shapeVerifyFix(c.Verdict.Detail); fix != "" && (err == nil || errors.Is(err, shape.ErrVerification)) {
				err = fmt.Errorf("%w: %s%s", shape.ErrVerification, c.Verdict.Detail, fix)
			} else if err == nil {
				err = fmt.Errorf("shape: verification failed: %s", c.Verdict.Detail)
			}
		}
		return c, err
	case "spec-review":
		return svc.ReviewSpec(ctx, caller, r.ID)
	case "accept-db":
		return svc.AcceptDatabaseChange(ctx, caller, r.ID)
	case "approve":
		return svc.Approve(ctx, caller, r.ID)
	case "undo":
		return svc.WebUndo(ctx, caller, nil, "")
	case "reject":
		return svc.Reject(ctx, caller, r.ID)
	case "suggest":
		examples, err := webconsole.LocalShapeSuggest(ctx, app, caller, opts, r.Page)
		if err != nil {
			return nil, err
		}
		return map[string]any{"examples": examples}, nil
	case "incident":
		if r.Request == "" {
			return webconsole.LocalShapeIncidents(ctx, app, caller, opts, r.ID)
		}
		return webconsole.LocalShapeReportIncident(ctx, app, caller, opts, webconsole.LocalIncidentReport{Kind: webconsole.IncidentKind(r.IncidentKind), Path: r.IncidentPath, Message: r.Request})
	case "preview":
		showCaller := caller
		if r.PreviewAppRoute {
			// The site gate already admitted the real caller; read the
			// owner's candidate on the owner's line so an admitted member
			// can preview it. r.User stays the result's principal and the
			// site layer still applies the member redaction.
			if ownerLine := svc.Owner(); ownerLine != "" {
				showCaller.Principal = ownerLine
			}
		}
		c, err := svc.Show(ctx, showCaller, r.ID)
		if err != nil {
			return nil, err
		}
		if c.Rev == "" || (c.Status != shape.Ready && c.Status != shape.Verified) {
			return nil, fmt.Errorf("shape: candidate %s has no previewable revision", r.ID)
		}
		if r.PreviewAppRoute {
			if r.PreviewUnreachable != "" {
				return shapePreviewUnreachableResult(r.App, r.User, c, r.PreviewUnreachable), nil
			}
			return shapePreviewResult(nil, r.App, r.User, c, true, r.PreviewBase), nil
		}
		u, err := shapeConsoleURL(r.Console)
		if err != nil {
			return nil, err
		}
		return shapePreviewResult(u, r.App, r.User, c, false, nil), nil
	}
	return nil, fmt.Errorf("shape: %s needs shared-service support that is not available in this candidate", r.Verb)
}

// shapePreviewUnreachableResult is an app-route preview with no address the
// caller could open: the candidate, no url, and a note with the cause and fix.
func shapePreviewUnreachableResult(app, principal string, candidate shape.Candidate, reason string) map[string]any {
	return map[string]any{"app": app, "principal": principal, "candidate": candidate, "note": "No preview address: " + reason}
}

func shapePreviewResult(console *url.URL, app, principal string, candidate shape.Candidate, previewAppRoute bool, previewBase *url.URL) map[string]any {
	if previewAppRoute {
		result := map[string]any{"app": app, "principal": principal, "candidate": candidate}
		if previewBase == nil {
			result["url"] = ".shape/preview/" + candidate.ID + "/"
			result["note"] = "The outpost app base could not be determined. Open this path relative to the app's outpost route."
			return result
		}
		u := *previewBase
		u.Path = strings.TrimRight(u.Path, "/") + "/.shape/preview/" + candidate.ID + "/"
		u.RawPath = ""
		u.RawQuery = ""
		u.Fragment = ""
		result["url"] = u.String()
		return result
	}
	u := *console
	u.Path = strings.TrimRight(u.Path, "/") + "/shape/" + app + "/preview/" + candidate.ID + "/"
	u.RawPath = ""
	return map[string]any{"app": app, "principal": principal, "candidate": candidate, "url": u.String()}
}

func shapeConsoleURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("shape: invalid console URL: %w", err)
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("shape: console URL must be an http(s) origin/base path without credentials, query or fragment")
	}
	return u, nil
}

// shapeHostStatusView keeps candidate discovery while exposing host artifact identity.
type shapeHostStatusView struct {
	shape.Status
	Host shape.HostStatus `json:"host"`
}

// shapeVerifyFix names the next command for a verification failure the
// operator can repair. A base without an effect cap is a starter registered
// before it shipped a contract.bsh: `app add` never rewrites a registered
// base, so the candidate cannot fix it and neither can a retry.
func shapeVerifyFix(detail string) string {
	if !strings.Contains(detail, "the base contract declares no effect cap") {
		return ""
	}
	return ". Fix: run bashy-defaults apply to refresh the base of a default app (today, tasks) from its shipped starter, " +
		"or bashy app refresh-base APP --source DIR for your own app once DIR holds a contract.bsh declaring @effects(...); " +
		"then make the wish again"
}
