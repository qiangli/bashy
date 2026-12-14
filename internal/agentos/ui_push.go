package agentos

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/qiangli/bashy/internal/mcpcard"
	"github.com/qiangli/coreutils/pkg/lockfile"
	"github.com/qiangli/yoke/pkg/fleet"
	"github.com/qiangli/yoke/pkg/outpostagent"
)

const (
	uiContentRoute = "/api/v1/content/view/"
	uiPageRoute    = "/view/"
	uiMaxBody      = 256 << 10
)

type uiPushView struct {
	key string
	uiRequest
	shape *mcpcard.ViewShape
}

var defaultUIPushViews = []uiPushView{
	// Publish the done page before rendering the sprint page that links to it.
	{"sprint-done", uiRequest{tool: "sprint", args: []string{"board", "--brief", "--column", "done"}, surface: "web"},
		&mcpcard.ViewShape{Title: new("Done sprints"), Hide: []string{"id", "uuid", "epic", "owner", "primary_goal", "column"}}},
	{"sprint", uiRequest{tool: "sprint", args: []string{"board", "--brief", "--column", "doing,backlog"}, surface: "web"},
		// Title first, then state and the brief: a board reads as titles.
		&mcpcard.ViewShape{Title: new("Sprints"), Hide: []string{"uuid", "seq"}, Order: []string{"title", "column", "state", "priority", "brief"}}},
	{"meet", uiRequest{tool: "meet", args: []string{"list", "--status", "open"}, surface: "web"},
		&mcpcard.ViewShape{Title: new("Open rooms")}},
	{"shape", uiRequest{tool: "shape", args: []string{"status", "--all"}, surface: "web"},
		&mcpcard.ViewShape{Title: new("Shaping in flight")}},
}

func defaultUIView(req uiRequest) (uiPushView, bool) {
	for _, view := range defaultUIPushViews {
		if view.tool == req.tool && slices.Equal(view.args, req.args) {
			return view, true
		}
	}
	return uiPushView{}, false
}

var uiKeySeparators = regexp.MustCompile("[^a-z0-9]+")
var uiExplicitKey = regexp.MustCompile("^[a-zA-Z0-9_-]+$")

func uiViewKey(req uiRequest) string {
	if view, ok := defaultUIView(req); ok {
		return view.key
	}
	return uiCallKey(req)
}

func uiCallKey(req uiRequest) string {
	name := strings.Join(append([]string{req.tool}, req.args...), " ")
	return uiKeySeparators.ReplaceAllString(strings.ToLower(name), "-")
}

type uiPushOptions struct {
	views                   []uiPushView
	dryRun, json, scheduled bool
}

func parseUIPush(args []string) (uiPushOptions, error) {
	var opts uiPushOptions
	var toolArgs []string
	var key string
	var defaults, hasKey bool
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch name, value, assigned := strings.Cut(arg, "="); name {
		case "-c":
			// A script is opaque even when its first character is a dash.
			toolArgs = append(toolArgs, arg)
			if i+1 < len(args) {
				i++
				toolArgs = append(toolArgs, args[i])
			}
		case "--key":
			if !assigned && i+1 < len(args) {
				i++
				value = args[i]
			}
			if !uiExplicitKey.MatchString(value) {
				return opts, errors.New("--key needs a key containing only letters, digits, hyphens or underscores")
			}
			key, hasKey = value, true
		default:
			switch arg {
			case "--default":
				defaults = true
			case "--dry-run":
				opts.dryRun = true
			case "--json":
				opts.json = true
			case "--scheduled":
				opts.scheduled = true
			case "--":
				toolArgs = append(toolArgs, args[i:]...)
				i = len(args)
			default:
				toolArgs = append(toolArgs, arg)
			}
		}
	}
	if defaults {
		if len(toolArgs) != 0 || hasKey {
			return opts, errors.New("--default cannot be combined with a tool or --key")
		}
		opts.views = defaultUIPushViews
		return opts, nil
	}
	if opts.scheduled {
		return opts, errors.New("--scheduled requires --default")
	}
	req, err := parseUI(toolArgs)
	if err != nil {
		return opts, err
	}
	if req.output != "" || req.surface != "terminal" {
		return opts, errors.New("push always renders the web surface and sends it to the hub")
	}
	req.surface = "web"
	if !hasKey {
		key = uiViewKey(req)
	}
	opts.views = []uiPushView{{key: key, uiRequest: req}}
	return opts, nil
}

const (
	uiRequestWaitAliveMaxAge = 90 * time.Second
	uiScheduledPushMaxAge    = 15 * time.Minute
)

func uiViewsLastPushPath() string {
	return filepath.Join(effectiveBashyHome(os.Getenv("BASHY_HOME")), "ui", "views", "last_pushed")
}

func uiFileYoungerThan(path string, now time.Time, max time.Duration) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular() && now.Sub(st.ModTime()) < max
}

func uiRequestWaitAliveFresh(now time.Time) bool {
	for _, agentFile := range fleet.OutpostAgentFiles() {
		if uiFileYoungerThan(filepath.Join(filepath.Dir(agentFile), "requestwait.alive"), now, uiRequestWaitAliveMaxAge) {
			return true
		}
	}
	return false
}

func uiViewsPushFresh(now time.Time) bool {
	if uiFileYoungerThan(uiViewsLastPushPath(), now, uiScheduledPushMaxAge) {
		return true
	}
	// Views pushed before the marker existed recorded only their digests.
	matches, _ := filepath.Glob(filepath.Join(effectiveBashyHome(os.Getenv("BASHY_HOME")), "ui", "views", "*", "*.digest"))
	for _, p := range matches {
		if uiFileYoungerThan(p, now, uiScheduledPushMaxAge) {
			return true
		}
	}
	return false
}

func uiScheduledShouldSkip(now time.Time) bool {
	return uiRequestWaitAliveFresh(now) && uiViewsPushFresh(now)
}

func touchUILastPush() {
	p := uiViewsLastPushPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return
	}
	now := time.Now()
	if err := os.WriteFile(p, []byte(now.Format(time.RFC3339Nano)+"\n"), 0o600); err == nil {
		_ = os.Chtimes(p, now, now)
	}
}

var errUINotPaired = errors.New("this machine has no outpost pairing. Run outpost pair, then retry bashy ui push")

type uiHubPairing struct {
	base, token, owner string
}

func pairedUIHub() (uiHubPairing, error) {
	for _, path := range fleet.OutpostAgentFiles() {
		raw, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return uiHubPairing{}, fmt.Errorf("read outpost pairing: %w. Run bashy outpost check", err)
		}
		var record struct{ Cloudbox *outpostagent.Cloudbox }
		if err := json.Unmarshal(raw, &record); err != nil {
			return uiHubPairing{}, fmt.Errorf("invalid outpost pairing: %w. Run bashy outpost check", err)
		}
		if !record.Cloudbox.Paired() {
			return uiHubPairing{}, errUINotPaired
		}
		p := record.Cloudbox
		base := strings.TrimRight(strings.TrimSpace(p.PortalURL), "/")
		u, err := url.Parse(base)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" ||
			u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.ForceQuery {
			return uiHubPairing{}, errors.New("invalid paired hub URL. Run bashy outpost check")
		}
		return uiHubPairing{base, strings.TrimSpace(p.Token), strings.ToLower(strings.TrimSpace(p.OwnerEmail))}, nil
	}
	return uiHubPairing{}, errUINotPaired
}

func (hub uiHubPairing) digestPath(key string) string {
	// The same key may be pushed after re-pairing with another hub or account.
	scope := sha256.Sum256([]byte(hub.base + "\x00" + hub.owner))
	name := sha256.Sum256([]byte(key))
	return filepath.Join(effectiveBashyHome(os.Getenv("BASHY_HOME")), "ui", "views", fmt.Sprintf("%x", scope), fmt.Sprintf("%x.digest", name))
}

func (hub uiHubPairing) publishedViewURL(key string) string {
	if info, err := os.Stat(hub.digestPath(key)); err == nil && info.Mode().IsRegular() {
		return hub.base + uiPageRoute + key
	}
	return ""
}

func appendUIDoneLink(req uiRequest, view *mcpcard.View) {
	if uiViewKey(req) != "sprint" {
		return
	}
	if hub, err := pairedUIHub(); err == nil {
		if url := hub.publishedViewURL("sprint-done"); url != "" {
			view.Blocks = append(view.Blocks, mcpcard.Block{Type: mcpcard.BlockText, Text: "Done sprints: " + url})
		}
	}
}

func appendUIViewLink(req uiRequest, page string) string {
	if req.json || req.surface != "terminal" {
		return page
	}
	hub, err := pairedUIHub()
	if err != nil {
		return page
	}
	keys := []string{uiViewKey(req), uiCallKey(req)}
	if req.tool == "sprint" && slices.Equal(req.args, []string{"board"}) {
		keys = append(keys, "sprint")
	}
	if req.tool == "meet" && slices.Equal(req.args, []string{"list"}) {
		keys = append(keys, "meet")
	}
	if len(req.args) == 0 {
		keys = append(keys, req.tool)
	}
	for _, key := range keys {
		if url := hub.publishedViewURL(key); url != "" {
			if page != "" && !strings.HasSuffix(page, "\n") {
				page += "\n"
			}
			return page + "view: " + url + "\n"
		}
	}
	return page
}

type uiPushResult struct {
	Key    string `json:"key"`
	Path   string `json:"path"`
	URL    string `json:"url,omitempty"`
	Size   int    `json:"size"`
	Digest string `json:"digest,omitempty"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

func dispatchUIPush(ctx context.Context, args []string, lookup func(string) (fleet.Command, bool), run func([]string) (string, error), stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprint(stdout, uiUsage)
		return 0
	}
	opts, err := parseUIPush(args)
	if err != nil {
		fmt.Fprintf(stderr, "bashy ui push: %v. Run bashy ui push --help\n", err)
		return 2
	}
	if opts.scheduled && !opts.dryRun && uiScheduledShouldSkip(time.Now()) {
		return 0
	}
	var hub uiHubPairing
	var pairingErr error
	if !opts.dryRun {
		hub, pairingErr = pairedUIHub()
		if opts.scheduled && errors.Is(pairingErr, errUINotPaired) {
			return 0
		}
	}

	results := make([]uiPushResult, 0, len(opts.views))
	code := 0
	for _, view := range opts.views {
		view.uiRequest = resolveSavedUI(view.uiRequest, lookup)
		var snapshot mcpcard.View
		render := func(req uiRequest) (string, error) {
			if req.script == nil {
				return renderUI(req, lookup, run)
			}
			// Hub frames only receive a static snapshot. No script source,
			// callback or refresh capability crosses the relay.
			var err error
			snapshot, err = uiScriptView(req, run)
			if err != nil {
				return "", err
			}
			return snapshot.HTML(), nil
		}
		result := uiPushResult{Key: view.key, Path: uiContentRoute + view.key}
		err := pairingErr
		if err == nil {
			err = pushUIView(ctx, hub, view, opts.dryRun, render, &result)
		}
		if err != nil {
			code = 1
			result.Status, result.Error = "error", err.Error()
			fmt.Fprintf(stderr, "bashy ui push %s: %v\n", view.key, err)
		} else if !opts.json {
			if opts.dryRun {
				fmt.Fprintf(stdout, "%s key=%s size=%d digest=%s\n", result.Path, result.Key, result.Size, result.Digest)
			} else if view.script != nil {
				fmt.Fprint(stdout, uiReceipt(result.URL, snapshot))
			} else {
				fmt.Fprintln(stdout, result.URL)
			}
		}
		results = append(results, result)
	}
	if opts.json {
		status := "ok"
		if code != 0 {
			status = "error"
		}
		var result any = results
		if len(results) == 1 {
			result = results[0]
		}
		env := struct {
			SchemaVersion int    `json:"schema_version"`
			Command       string `json:"command"`
			Status        string `json:"status"`
			Result        any    `json:"result"`
		}{1, "ui push", status, result}
		if err := json.NewEncoder(stdout).Encode(env); err != nil {
			fmt.Fprintf(stderr, "bashy ui push: cannot write JSON: %v. Retry bashy ui push --json with writable output\n", err)
			return 1
		}
	}
	return code
}

func pushUIView(ctx context.Context, hub uiHubPairing, view uiPushView, dryRun bool, render func(uiRequest) (string, error), result *uiPushResult) error {
	page, err := render(view.uiRequest)
	if err != nil {
		return err
	}
	result.Size = len(page)
	if page == "" {
		return fmt.Errorf("the web surface is empty. Run bashy ui %s --surface=web to inspect it", shellQuote(view.tool))
	}
	if result.Size > uiMaxBody {
		if view.script != nil {
			return fmt.Errorf("HTML body is %d bytes (limit %d bytes). Filter the script to fewer rows or columns and retry bashy ui push", result.Size, uiMaxBody)
		}
		return fmt.Errorf("HTML body is %d bytes (limit %d bytes). Narrow the tool's arguments and retry bashy ui push %s", result.Size, uiMaxBody, shellQuote(view.tool))
	}
	result.Digest = fmt.Sprintf("%x", sha256.Sum256([]byte(page)))
	if dryRun {
		result.Status = "dry-run"
		return nil
	}

	state := hub.digestPath(view.key)
	if err := os.MkdirAll(filepath.Dir(state), 0o700); err != nil {
		return fmt.Errorf("create digest directory: %w. Check BASHY_HOME permissions and retry bashy ui push", err)
	}
	lock, err := lockfile.AcquireWithin(state+".lock", time.Second, lockfile.Holder{Name: "ui push"})
	if err != nil {
		return fmt.Errorf("lock view digest: %w. Retry bashy ui push when the other push finishes or check BASHY_HOME permissions", err)
	}
	defer lock.Release()
	old, err := os.ReadFile(state)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read view digest: %w. Check BASHY_HOME permissions and retry bashy ui push", err)
	}
	result.URL = hub.base + uiPageRoute + view.key
	if strings.TrimSpace(string(old)) == result.Digest {
		result.Status = "unchanged"
		touchUILastPush()
		return nil
	}
	if err := putUIView(ctx, hub, result.Path, page, result.Digest); err != nil {
		return err
	}
	if err := writeFileAtomic(state, []byte(result.Digest+"\n")); err != nil {
		return fmt.Errorf("the hub accepted the view but its digest could not be saved: %w. Check BASHY_HOME permissions and retry bashy ui push", err)
	}
	result.Status = "pushed"
	touchUILastPush()
	return nil
}

func putUIView(ctx context.Context, hub uiHubPairing, path, page, digest string) error {
	// The hub caps the HTML body field at 256 KiB after JSON decoding.
	payload, _ := json.Marshal(map[string]string{"content_type": "text/html", "body": page, "digest": digest})
	client := &http.Client{
		Timeout: 30 * time.Second,
		// The pairing authorizes requests to the configured hub only.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, hub.base+path, bytes.NewReader(payload))
		if err != nil {
			return fmt.Errorf("create hub request: %w. Run bashy outpost check", err)
		}
		req.Header.Set("Authorization", "Bearer "+hub.token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return fmt.Errorf("the paired hub is unavailable: %w. Check the network and retry bashy ui push", err)
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if err := errors.Join(readErr, resp.Body.Close()); err != nil {
			return fmt.Errorf("read hub response: %w. Check the network and retry bashy ui push", err)
		}
		switch {
		case resp.StatusCode >= 200 && resp.StatusCode < 300:
			return nil
		case resp.StatusCode == http.StatusTooManyRequests && attempt == 0:
			if err := waitUIRetry(ctx, resp.Header.Get("Retry-After")); err != nil {
				return err
			}
		case resp.StatusCode == http.StatusForbidden:
			var refusal struct {
				Code     string   `json:"code"`
				Required string   `json:"required_scope"`
				Granted  []string `json:"granted_scopes"`
			}
			if json.Unmarshal(body, &refusal) == nil && refusal.Code == "insufficient_scope" {
				return fmt.Errorf("hub refused the push (insufficient_scope): required %q, granted %v. Refresh scopes in the hub's Outposts settings or run outpost pair, then retry bashy ui push", refusal.Required, refusal.Granted)
			}
			fallthrough
		default:
			return fmt.Errorf("hub push failed (%s): %s. Run bashy outpost check, then retry bashy ui push", resp.Status, strings.TrimSpace(string(body)))
		}
	}
}

func waitUIRetry(ctx context.Context, header string) error {
	header = strings.TrimSpace(header)
	var delay time.Duration
	if seconds, err := strconv.ParseUint(header, 10, 33); err == nil {
		delay = time.Duration(seconds) * time.Second
	} else if at, err := http.ParseTime(header); err == nil {
		delay = time.Until(at)
	} else {
		return errors.New("the hub rate limit omitted a valid Retry-After. Wait one minute, then retry bashy ui push")
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("waiting for the hub's Retry-After: %w. Retry bashy ui push after the rate limit clears", ctx.Err())
	}
}
