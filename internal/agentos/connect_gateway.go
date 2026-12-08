package agentos

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/qiangli/coreutils/tool"
	"github.com/qiangli/yoke/pkg/browser/live"
	"github.com/qiangli/yoke/pkg/browser/wire"
	"github.com/qiangli/yoke/pkg/meet"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

//go:embed connect_recipes.yaml
var connectRecipes string

const (
	connectOrigin      = "https://ai.dhnt.io"
	connectName        = "bashy shapeware"
	connectDescription = "Connect to bashy shapeware"
	connectServerID    = "bashy-shapeware"
)

type connectRecipe struct {
	Title         string             `yaml:"title"`
	Level         string             `yaml:"level"`      // L0..L5, plan-vendor-integration-ranking.md
	Kind          string             `yaml:"kind"`       // assistant | cli | ide | desktop | service
	LevelNote     string             `yaml:"level_note"` // evidence for the level, with its verified date
	Settings      string             `yaml:"settings"`
	InstallURL    string             `yaml:"install_url"`
	InstallLink   string             `yaml:"install_link"`
	Reference     string             `yaml:"reference"`
	Note          string             `yaml:"note"`
	Reuse         string             `yaml:"reuse"`
	Browser       bool               `yaml:"browser"`
	Handoff       string             `yaml:"handoff"`
	InlineHandoff bool               `yaml:"inline_handoff"`
	Steps         []connectStep      `yaml:"steps"`
	CLI           *connectCLI        `yaml:"cli"`
	FreeTier      *connectFreeTier   `yaml:"free_tier"`
	Automation    *connectAutomation `yaml:"automation"`
	Desktop       *connectDesktop    `yaml:"desktop"`
	Launch        *connectLaunch     `yaml:"launch"`
	Surfaces      []connectSurface   `yaml:"surfaces"`
	NotTargeted   []connectExclusion `yaml:"not_targeted"`
}

type connectSurface struct {
	ID              string   `yaml:"id" json:"id"`
	Door            string   `yaml:"door" json:"door"`
	Elicitation     string   `yaml:"elicitation" json:"elicitation"`
	ApprovalFixture string   `yaml:"approval_fixture" json:"approval_fixture,omitempty"`
	Cards           string   `yaml:"cards" json:"cards"`
	Push            string   `yaml:"push" json:"push"`
	Install         string   `yaml:"install" json:"install"`
	Verified        string   `yaml:"verified" json:"verified"`
	Sources         []string `yaml:"sources" json:"sources"`
}

func (s connectSurface) validate() error {
	for _, field := range []struct {
		name    string
		value   string
		allowed []string
	}{
		{"id", s.ID, []string{"terminal", "headless", "desktop-chat", "desktop-agent", "web", "mobile"}},
		{"door", s.Door, []string{"local", "remote", "both"}},
		{"elicitation", s.Elicitation, []string{"form", "form+url", "none", "unverified"}},
		{"approval_fixture", s.ApprovalFixture, []string{"", "none"}},
		{"cards", s.Cards, []string{"yes", "no", "unverified"}},
		{"push", s.Push, []string{"yes", "preview", "no"}},
	} {
		if !slices.Contains(field.allowed, field.value) {
			return fmt.Errorf("%s must be one of %s", field.name, strings.Join(field.allowed, ", "))
		}
	}
	if strings.TrimSpace(s.Install) == "" {
		return errors.New("install is required")
	}
	return validateConnectEvidence(s.Verified, s.Sources)
}

type connectExclusion struct {
	Tool     string   `yaml:"tool" json:"tool"`
	Reason   string   `yaml:"reason" json:"reason"`
	Verified string   `yaml:"verified" json:"verified"`
	Sources  []string `yaml:"sources" json:"sources"`
}

func (e connectExclusion) validate() error {
	if strings.TrimSpace(e.Tool) == "" {
		return errors.New("tool is required")
	}
	switch e.Reason {
	case "third-party host", "superseded", "deprecated", "closed", "preview":
	default:
		return errors.New("reason must be third-party host, superseded, deprecated, closed or preview")
	}
	return validateConnectEvidence(e.Verified, e.Sources)
}

func validateConnectEvidence(verified string, sources []string) error {
	if !freeTierVerified.MatchString(verified) {
		return errors.New("verified must be \"live YYYY-MM-DD\" or \"docs YYYY-MM-DD\"")
	}
	if _, err := time.Parse(time.DateOnly, verified[5:]); err != nil {
		return fmt.Errorf("verified date: %w", err)
	}
	if len(sources) == 0 {
		return errors.New("sources requires at least one HTTPS URL")
	}
	for _, raw := range sources {
		if err := httpsURL(raw); err != nil {
			return fmt.Errorf("sources: %w", err)
		}
	}
	return nil
}

// connectLaunch records where an assistant's own UI opens for the Shape
// button's "open in my assistant", and whether that UI takes a prompt in its
// address. A prefill parameter is recorded only after a live check in a
// signed-in browser showed BOTH that the text appears in the composer and
// that it is not sent; an assistant whose parameter sends on arrival is
// recorded unsupported. Without a verified parameter the Shape form copies
// the request and opens the UI bare. A reuse entry does not inherit it: the
// claim is about one product's page.
type connectLaunch struct {
	URL      string   `yaml:"url"`      // the page that starts a new conversation, HTTPS, no query
	Clients  []string `yaml:"clients"`  // the OAuth client names (as registered) this UI serves
	Prefill  string   `yaml:"prefill"`  // verified | unsupported | unchecked
	Param    string   `yaml:"param"`    // the query parameter; only with prefill: verified
	Verified string   `yaml:"verified"` // "live YYYY-MM-DD"; required unless unchecked
	Note     string   `yaml:"note"`     // what the check saw
}

var (
	launchVerified = regexp.MustCompile(`^live \d{4}-\d{2}-\d{2}$`)
	launchParam    = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)
)

func (l *connectLaunch) validate() error {
	if l == nil {
		return nil
	}
	if err := httpsURL(l.URL); err != nil {
		return fmt.Errorf("launch.url: %w", err)
	}
	if u, _ := url.Parse(l.URL); u.RawQuery != "" || u.Fragment != "" {
		return errors.New("launch.url must have no query or fragment; the prefill parameter is launch.param")
	}
	if len(l.Clients) == 0 {
		return errors.New("launch.clients needs at least one OAuth client name")
	}
	for _, c := range l.Clients {
		if strings.TrimSpace(c) == "" || c != strings.TrimSpace(c) {
			return errors.New("launch.clients has an empty or padded name")
		}
	}
	switch l.Prefill {
	case "verified":
		if !launchParam.MatchString(l.Param) {
			return errors.New("launch.param is required when prefill is verified")
		}
	case "unsupported", "unchecked":
		if l.Param != "" {
			return errors.New("launch.param is recorded only when prefill is verified")
		}
	default:
		return errors.New("launch.prefill must be verified, unsupported or unchecked")
	}
	if l.Prefill == "unchecked" {
		if l.Verified != "" {
			return errors.New("launch.verified has a date but prefill is unchecked")
		}
	} else if !launchVerified.MatchString(l.Verified) {
		return errors.New("launch.verified must be \"live YYYY-MM-DD\": prefill is recorded from a live check only")
	}
	return nil
}

// probeURL is the address a person opens to check a prefill parameter: the
// recorded one, or a candidate to try. The message says not to send it.
func (l *connectLaunch) probeURL(candidate string) (string, error) {
	param := l.Param
	if candidate != "" {
		param = candidate
	}
	if !launchParam.MatchString(param) {
		return l.URL, nil
	}
	u, err := url.Parse(l.URL)
	if err != nil {
		return "", err
	}
	u.RawQuery = url.Values{param: {connectLaunchProbe}}.Encode()
	return u.String(), nil
}

const connectLaunchProbe = "dhnt prefill check: do not send this message"

// shapeLaunchers projects the catalog's launch entries for the Shape
// button. Only a verified parameter is passed on.
func shapeLaunchers(recipes map[string]connectRecipe) []meet.ShapeLauncher {
	ids := make([]string, 0, len(recipes))
	for id, r := range recipes {
		if r.Launch != nil {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	out := make([]meet.ShapeLauncher, 0, len(ids))
	for _, id := range ids {
		l := recipes[id].Launch
		entry := meet.ShapeLauncher{Clients: l.Clients, URL: l.URL}
		if l.Prefill == "verified" {
			entry.Prefill = l.Param
		}
		out = append(out, entry)
	}
	return out
}

// The Shape forms (console page, browser extension) ask pkg/meet where an
// assistant's UI opens; the catalog is read once, on first use.
func init() {
	meet.SetShapeLaunchers(sync.OnceValue(func() []meet.ShapeLauncher {
		recipes, err := readConnectRecipes(connectRecipes)
		if err != nil {
			return nil
		}
		return shapeLaunchers(recipes)
	}))
}

// connectDesktop records the vendor's own desktop app for one assistant:
// where each operating system gets it, and whether the app runs local MCP
// servers, so bashy on the same machine can be used directly besides the
// remote connector. A reuse entry does not inherit it: the claim is about one
// product. Every operating system is listed, so "none" is said, never implied.
type connectDesktop struct {
	App      string            `yaml:"app"`       // the vendor's name for the app
	MacOS    *connectDesktopOS `yaml:"macos"`     // all three are required
	Windows  *connectDesktopOS `yaml:"windows"`   //
	Linux    *connectDesktopOS `yaml:"linux"`     //
	LocalMCP string            `yaml:"local_mcp"` // yes | no | unknown: runs local (stdio) MCP servers
	Install  string            `yaml:"install"`   // where a local server is added; required when local_mcp is yes
	Remote   string            `yaml:"remote"`    // yes | no | unknown: the account's remote connector is usable in the app
	Note     string            `yaml:"note"`
	Verified string            `yaml:"verified"` // "live YYYY-MM-DD" or "docs YYYY-MM-DD"
	Sources  []string          `yaml:"sources"`  // vendor pages, HTTPS, at least one
}

// connectDesktopOS is one operating system's build of a desktop app.
type connectDesktopOS struct {
	Status string `yaml:"status"` // available | preview | beta | none
	URL    string `yaml:"url"`    // vendor download or install page; empty only for none
	Note   string `yaml:"note"`   // requirements, package formats
}

func (d *connectDesktop) validate() error {
	if d == nil {
		return nil
	}
	if strings.TrimSpace(d.App) == "" {
		return errors.New("desktop.app is required")
	}
	for _, item := range []struct {
		name string
		os   *connectDesktopOS
	}{{"macos", d.MacOS}, {"windows", d.Windows}, {"linux", d.Linux}} {
		if item.os == nil {
			return fmt.Errorf("desktop.%s is required; say status: none when the vendor has no build", item.name)
		}
		switch item.os.Status {
		case "available", "preview", "beta":
			if err := httpsURL(item.os.URL); err != nil {
				return fmt.Errorf("desktop.%s.url: %w", item.name, err)
			}
		case "none":
			if item.os.URL != "" {
				return fmt.Errorf("desktop.%s has a url but status none", item.name)
			}
		default:
			return fmt.Errorf("desktop.%s.status must be available, preview, beta or none", item.name)
		}
	}
	for name, value := range map[string]string{"local_mcp": d.LocalMCP, "remote": d.Remote} {
		switch value {
		case "yes", "no", "unknown":
		default:
			return fmt.Errorf("desktop.%s must be yes, no or unknown", name)
		}
	}
	if d.LocalMCP == "yes" && strings.TrimSpace(d.Install) == "" {
		return errors.New("desktop.install is required when local_mcp is yes")
	}
	if !freeTierVerified.MatchString(d.Verified) {
		return errors.New("desktop.verified must be \"live YYYY-MM-DD\" or \"docs YYYY-MM-DD\"")
	}
	if len(d.Sources) == 0 {
		return errors.New("desktop.sources needs at least one vendor page")
	}
	for _, raw := range d.Sources {
		if err := httpsURL(raw); err != nil {
			return fmt.Errorf("desktop.sources: %w", err)
		}
	}
	return nil
}

func httpsURL(raw string) error {
	if u, err := url.Parse(raw); err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
		return errors.New("expected an HTTPS URL")
	}
	return nil
}

// connectAutomation records whether the vendor's terms let bashy drive the
// settings page in the person's own browser. Only "allowed" may set
// browser: true; every other vendor gets the guided sheet.
type connectAutomation struct {
	UI       string   `yaml:"ui"`       // allowed | guide-only | unknown
	Basis    string   `yaml:"basis"`    // the clause, or why it permits the fill
	Verified string   `yaml:"verified"` // "live YYYY-MM-DD" or "docs YYYY-MM-DD"
	Sources  []string `yaml:"sources"`
}

func (a *connectAutomation) validate() error {
	if a == nil {
		return nil
	}
	switch a.UI {
	case "allowed", "guide-only", "unknown":
	default:
		return errors.New("automation.ui must be allowed, guide-only or unknown")
	}
	if strings.TrimSpace(a.Basis) == "" {
		return errors.New("automation.basis is required")
	}
	if !freeTierVerified.MatchString(a.Verified) {
		return errors.New("automation.verified must be \"live YYYY-MM-DD\" or \"docs YYYY-MM-DD\"")
	}
	for _, raw := range a.Sources {
		if _, err := connectURL(raw); err != nil {
			return err
		}
	}
	return nil
}

// connectFreeTier records whether a person on the vendor's free (unpaid)
// plan can add a custom MCP connector, and how that was established.
type connectFreeTier struct {
	Custom     string   `yaml:"custom"`     // yes | limited | no | unknown
	Limit      string   `yaml:"limit"`      // e.g. "1 custom connector"
	Conditions string   `yaml:"conditions"` // region, age, account type
	Verified   string   `yaml:"verified"`   // "live YYYY-MM-DD" or "docs YYYY-MM-DD"
	Sources    []string `yaml:"sources"`
}

func (f *connectFreeTier) validate() error {
	if f == nil {
		return nil
	}
	switch f.Custom {
	case "yes", "limited", "no", "unknown":
	default:
		return errors.New("free_tier.custom must be yes, limited, no or unknown")
	}
	if !freeTierVerified.MatchString(f.Verified) {
		return errors.New("free_tier.verified must be \"live YYYY-MM-DD\" or \"docs YYYY-MM-DD\"")
	}
	if f.Custom == "limited" && strings.TrimSpace(f.Limit) == "" {
		return errors.New("free_tier.limit is required when custom is limited")
	}
	for _, raw := range f.Sources {
		if _, err := connectURL(raw); err != nil {
			return err
		}
	}
	return nil
}

var freeTierVerified = regexp.MustCompile(`^(live|docs) \d{4}-\d{2}-\d{2}$`)

// line renders the free-plan status for the connect sheet.
func (f *connectFreeTier) line() string {
	if f == nil {
		return ""
	}
	s := "Free plan: custom connector " + f.Custom
	if f.Limit != "" {
		s += " (" + f.Limit + ")"
	}
	if f.Conditions != "" {
		s += "; " + f.Conditions
	}
	return s + " [" + f.Verified + "]"
}

type connectCLI struct {
	Argv         []string          `yaml:"argv"`
	SettingsFile string            `yaml:"settings_file"`
	ServerMap    string            `yaml:"server_map"`
	Root         map[string]any    `yaml:"root"`
	Entry        map[string]string `yaml:"entry"`
}

type connectStep struct {
	Instruction string `yaml:"instruction"`
	Open        string `yaml:"open"`
	Key         string `yaml:"key"`
	Field       string `yaml:"field"`
	Value       string `yaml:"value"`
}

func readConnectRecipes(data string) (map[string]connectRecipe, error) {
	dec := yaml.NewDecoder(strings.NewReader(data))
	dec.KnownFields(true)
	var recipes map[string]connectRecipe
	if err := dec.Decode(&recipes); err != nil {
		return nil, err
	}
	clients := map[string]string{}
	for id, recipe := range recipes {
		if err := recipe.validate(recipes); err != nil {
			return nil, fmt.Errorf("recipe %q: %w", id, err)
		}
		if recipe.Launch == nil {
			continue
		}
		// One client name opens one UI.
		for _, c := range recipe.Launch.Clients {
			key := strings.ToLower(c)
			if other, taken := clients[key]; taken && other != id {
				return nil, fmt.Errorf("recipe %q: launch.clients %q is also claimed by %q", id, c, other)
			}
			clients[key] = id
		}
	}
	return recipes, nil
}

var connectLevel = regexp.MustCompile(`^L[0-5]$`)

// validateLevelKind checks the catalog classification fields whenever they
// are recorded. A reuse entry may omit them and inherit its target's.
func (r connectRecipe) validateLevelKind() error {
	if r.Level != "" && !connectLevel.MatchString(r.Level) {
		return errors.New("level must be L0 to L5")
	}
	switch r.Kind {
	case "", "assistant", "cli", "ide", "desktop", "service":
	default:
		return errors.New("kind must be assistant, cli, ide, desktop or service")
	}
	if r.Level != "" && strings.TrimSpace(r.LevelNote) == "" {
		return errors.New("level_note is required with a level: the evidence for the claim")
	}
	return nil
}

func (r connectRecipe) validate(recipes map[string]connectRecipe) error {
	if r.Title == "" {
		return errors.New("missing title")
	}
	if err := r.validateLevelKind(); err != nil {
		return err
	}
	if err := r.FreeTier.validate(); err != nil {
		return err
	}
	if err := r.Automation.validate(); err != nil {
		return err
	}
	if err := r.Desktop.validate(); err != nil {
		return err
	}
	if err := r.Launch.validate(); err != nil {
		return err
	}
	seenSurfaces := make(map[string]bool, len(r.Surfaces))
	for i, surface := range r.Surfaces {
		if err := surface.validate(); err != nil {
			return fmt.Errorf("surfaces[%d]: %w", i, err)
		}
		if seenSurfaces[surface.ID] {
			return fmt.Errorf("duplicate surface id %q", surface.ID)
		}
		seenSurfaces[surface.ID] = true
	}
	for i, exclusion := range r.NotTargeted {
		if err := exclusion.validate(); err != nil {
			return fmt.Errorf("not_targeted[%d]: %w", i, err)
		}
	}
	if r.Browser && (r.Automation == nil || r.Automation.UI != "allowed") {
		return errors.New("browser recipes require automation.ui allowed from the vendor's terms")
	}
	if r.Reuse != "" && r.InstallLink != "" {
		return errors.New("reuse entries inherit the install link; leave install_link empty")
	}
	if r.Reuse != "" {
		target, ok := recipes[r.Reuse]
		if !ok || target.Reuse != "" || target.Settings == "" || r.Settings != "" || r.Browser || len(r.Steps) != 0 {
			return errors.New("reuse must point directly to a settings recipe")
		}
		return nil
	}
	if r.Settings == "" && (r.CLI == nil || len(r.Steps) != 0) {
		return errors.New("missing settings URL or CLI configuration")
	}
	for _, raw := range []string{r.Settings, r.InstallURL, r.Reference} {
		if raw != "" {
			if _, err := connectURL(raw); err != nil {
				return err
			}
		}
	}
	if r.InstallLink != "" {
		if _, err := r.installLinkFor(connectOrigin + "/mcp"); err != nil {
			return fmt.Errorf("install_link: %w", err)
		}
	}
	if r.Browser != (r.Handoff != "") || (r.InlineHandoff && !r.Browser) {
		return errors.New("browser recipes require a handoff selector")
	}
	var manual, fillsEndpoint bool
	for _, step := range r.Steps {
		if strings.TrimSpace(step.Instruction) == "" {
			return errors.New("step missing its sheet instruction")
		}
		if step.Key != "" && (step.Key != "Enter" || step.Open == "") {
			return errors.New("only Enter on an opening control is supported")
		}
		switch {
		case step.Open == "" && step.Field == "" && step.Value == "":
			manual = true
		case !r.Browser || manual:
			return errors.New("browser steps must precede all human steps")
		case step.Open != "" && step.Field == "" && step.Value == "":
			if step.Open == r.Handoff {
				return errors.New("opening selector matches the human handoff")
			}
		case step.Open == "" && step.Field != "" && connectValue(step.Value, "endpoint") != "":
			fillsEndpoint = fillsEndpoint || step.Value == "endpoint"
		default:
			return errors.New("step must open a control or fill a public connector field")
		}
	}
	if r.Browser && (!manual || !fillsEndpoint) {
		return errors.New("browser recipes require an endpoint field and human instructions")
	}
	return nil
}

func connectURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err == nil && u.User == nil && u.Hostname() != "" {
		if u.Scheme == "https" || (u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "::1" || u.Hostname() == "localhost")) {
			return u, nil
		}
	}
	return nil, errors.New("expected an HTTPS URL or a loopback HTTP URL")
}

func connectEndpoint(origin string) (string, error) {
	u, err := connectURL(origin)
	if err != nil {
		return "", err
	}
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return "", errors.New("expected a gateway origin, without a path, query or fragment")
	}
	u.Path = "/mcp"
	return u.String(), nil
}

// installLinkFor renders the recipe's one-click install_link template for
// endpoint. Templates are data; placeholders are generic, never per-vendor:
// {endpoint}, {endpoint_query}, {name}, {name_query}, {install_json}
// (URL-escaped VS Code-style JSON) and {install_config_b64} (Cursor-style).
func (r connectRecipe) installLinkFor(endpoint string) (string, error) {
	if strings.TrimSpace(r.InstallLink) == "" {
		return "", errors.New("this client has no one-click install link")
	}
	vscodeJSON, err := json.Marshal(map[string]string{"name": connectServerID, "type": "http", "url": endpoint})
	if err != nil {
		return "", err
	}
	cursorJSON, err := json.Marshal(map[string]string{"url": endpoint})
	if err != nil {
		return "", err
	}
	replacer := strings.NewReplacer(
		"{endpoint_query}", url.QueryEscape(endpoint),
		"{endpoint}", endpoint,
		"{name_query}", url.QueryEscape(connectServerID),
		"{name}", connectServerID,
		"{install_json}", url.QueryEscape(string(vscodeJSON)),
		"{install_config_b64}", base64.StdEncoding.EncodeToString(cursorJSON),
	)
	out := replacer.Replace(r.InstallLink)
	if strings.ContainsAny(out, "{}") {
		return "", errors.New("install_link has an unknown placeholder")
	}
	u, err := url.Parse(out)
	if err != nil || u.Scheme == "" || u.User != nil {
		return "", errors.New("install_link must be an absolute URI without credentials")
	}
	return out, nil
}

func connectValue(key, endpoint string) string {
	switch key {
	case "name":
		return connectName
	case "description":
		return connectDescription
	case "endpoint":
		return endpoint
	default:
		return ""
	}
}

type connectBrowser interface {
	Execute(context.Context, wire.Action) (*wire.Result, error)
}

func connectAction(ctx context.Context, browser connectBrowser, a wire.Action) *wire.Result {
	res, err := browser.Execute(ctx, a)
	if err != nil || res == nil || !res.Success || (a.TabID > 0 && res.TabID != a.TabID) {
		return nil
	}
	return res
}

func connectSettingsTab(ctx context.Context, browser connectBrowser, id int, settings string) bool {
	expected, _ := url.Parse(settings)
	for {
		res := connectAction(ctx, browser, wire.Action{Type: wire.ActionTabs, TabAction: "list"})
		var tabs []struct {
			ID  int    `json:"id"`
			URL string `json:"url"`
		}
		if res == nil || json.Unmarshal([]byte(res.Data), &tabs) != nil {
			return false
		}
		for _, tab := range tabs {
			if tab.ID != id || tab.URL == "" || tab.URL == "about:blank" {
				continue
			}
			u, err := url.Parse(tab.URL)
			return err == nil && u.Scheme == expected.Scheme && u.Host == expected.Host &&
				u.EscapedPath() == expected.EscapedPath() && u.User == nil
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// drive stops at the first vendor permission surface or the OAuth handoff.
// Browser messages may contain private text or URLs, so only recipe step numbers
// are reported on drift.
func (r connectRecipe) drive(ctx context.Context, browser connectBrowser, endpoint string) error {
	settings := r.Settings
	if r.InstallURL != "" {
		settings = r.InstallURL
	}
	tab := connectAction(ctx, browser, wire.Action{Type: wire.ActionTabs, TabAction: "new", URL: settings})
	if tab == nil || tab.TabID <= 0 {
		return errors.New("live browser could not open connector settings")
	}
	selectorAction := func(kind, sel string) wire.Action {
		return wire.Action{
			Type: kind, Selector: "frame:0::" + sel, TabID: tab.TabID,
			MatchURL: strings.SplitN(settings, "#", 2)[0],
		}
	}
	tabMatches := func() bool {
		check, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		return connectSettingsTab(check, browser, tab.TabID, settings)
	}
	handoff := selectorAction(wire.ActionWaitForSelector, r.Handoff)
	handoff.TimeoutMs = 150
	for i, step := range r.Steps {
		if !tabMatches() {
			return fmt.Errorf("recipe drift at step %d: settings tab changed", i+1)
		}
		// A permission checkbox can share the form with the connector fields.
		// In that layout the recipe only fills public fields and never targets the checkbox.
		if !(r.InlineHandoff && step.Field != "") && connectAction(ctx, browser, handoff) != nil {
			return nil
		}
		if step.Open == "" && step.Field == "" {
			handoff.TimeoutMs = 5000
			if connectAction(ctx, browser, handoff) != nil {
				return nil
			}
			return errors.New("recipe drift: permission handoff did not appear")
		}
		selector := step.Open
		if selector == "" {
			selector = step.Field
		}
		wait := selectorAction(wire.ActionWaitForSelector, selector)
		wait.TimeoutMs = 4000
		if connectAction(ctx, browser, wait) == nil || !tabMatches() {
			return fmt.Errorf("recipe drift at step %d: expected control did not appear", i+1)
		}
		if !(r.InlineHandoff && step.Field != "") && connectAction(ctx, browser, handoff) != nil {
			return nil
		}
		action := selectorAction(wire.ActionClick, selector)
		switch {
		case step.Field != "":
			action.Type, action.Text = wire.ActionType, connectValue(step.Value, endpoint)
		case step.Key != "":
			action.Type, action.Key = wire.ActionKeyboardPress, step.Key
		}
		if connectAction(ctx, browser, action) == nil {
			return fmt.Errorf("recipe drift at step %d: control action failed", i+1)
		}
	}
	return errors.New("recipe drift: missing permission handoff")
}

func (r connectRecipe) sheet(stdout, stderr io.Writer, endpoint string, port int, target live.Target, noOpen bool) error {
	lines := []string{}
	if r.Note != "" {
		lines = append(lines, r.Note)
	}
	if l := r.FreeTier.line(); l != "" {
		lines = append(lines, l)
	}
	if r.Settings != "" {
		lines = append(lines, "Open "+r.Settings)
	}
	if r.InstallURL != "" {
		lines = append(lines, "Open the vendor's install page at "+r.InstallURL)
	}
	if link, err := r.installLinkFor(endpoint); err == nil {
		lines = append(lines, "One-click install: "+link)
	}
	for i, step := range r.Steps {
		lines = append(lines, fmt.Sprintf("%d. %s", i+1, step.Instruction))
	}
	if r.Reference != "" {
		lines = append(lines, "Reference "+r.Reference)
	}
	payload, err := json.Marshal(map[string]any{
		"title":  "Connect Bashy to " + r.Title,
		"intro":  strings.Join(lines, "\n"),
		"fields": []map[string]string{{"label": "MCP server URL", "value": endpoint}},
	})
	if err != nil {
		return err
	}
	args := []string{"--live-port", fmt.Sprint(port)}
	args = append(args, strings.Fields(target.Flags())...)
	if noOpen {
		args = append(args, "--no-open")
	}
	args = append(args, "copysheet", "-")
	rc := &tool.RunContext{Ctx: context.Background(), Env: os.Environ(), Stdio: tool.Stdio{
		In: bytes.NewReader(payload), Out: stdout, Err: stderr,
	}}
	if code := tool.Lookup("browser").Run(rc, args); code != 0 {
		return fmt.Errorf("could not generate connect sheet (exit %d)", code)
	}
	return nil
}

func confirmConnect(in io.Reader, out io.Writer, title, endpoint string) bool {
	fmt.Fprintf(out, "Add %s to %s? [y/N] ", endpoint, title)
	answer, _ := bufio.NewReader(in).ReadString('\n')
	answer = strings.ToLower(strings.TrimSpace(answer))
	return answer == "y" || answer == "yes"
}

func (c connectCLI) install(ctx context.Context, endpoint string, stdout, stderr io.Writer) error {
	if len(c.Argv) > 0 {
		args := make([]string, 0, len(c.Argv)-1)
		for _, arg := range c.Argv[1:] {
			args = append(args, strings.ReplaceAll(arg, "{endpoint}", endpoint))
		}
		cmd := exec.CommandContext(ctx, c.Argv[0], args...)
		cmd.Stdout, cmd.Stderr = stdout, stderr
		return cmd.Run()
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	path := filepath.Join(home, c.SettingsFile)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	lock, err := os.OpenFile(path+".connect.lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("lock client settings: %w", err)
	}
	lock.Close()
	defer os.Remove(lock.Name())
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return errors.New("client settings must be a regular file")
	}
	return updateJSONFile(path, func(config map[string]any) (bool, error) {
		changed := false
		for key, value := range c.Root {
			if _, exists := config[key]; !exists {
				config[key] = value
				changed = true
			}
		}
		servers, ok := config[c.ServerMap].(map[string]any)
		if !ok {
			if _, exists := config[c.ServerMap]; exists {
				return false, errors.New("expected an object for client MCP settings")
			}
			servers = make(map[string]any)
			config[c.ServerMap] = servers
		}
		entry := make(map[string]any, len(c.Entry))
		for key, value := range c.Entry {
			entry[key] = strings.ReplaceAll(value, "{endpoint}", endpoint)
		}
		if existing, ok := servers[connectServerID]; ok {
			previous, _ := existing.(map[string]any)
			// Compare under the keys this entry itself declares (url,
			// serverUrl, type, ...): a vendor whose endpoint key is not
			// "url" still retries and conflicts exactly.
			for key, value := range entry {
				if previous[key] != value {
					return false, errors.New("client already has a different server with this name")
				}
			}
			return changed, nil
		}
		servers[connectServerID] = entry
		return true, nil
	})
}

func listConnectRecipes(out io.Writer, recipes map[string]connectRecipe, asJSON bool) error {
	type entry struct {
		ID          string             `json:"id"`
		Title       string             `json:"title"`
		Surfaces    []connectSurface   `json:"surfaces,omitempty"`
		NotTargeted []connectExclusion `json:"not_targeted,omitempty"`
	}
	entries := make([]entry, 0, len(recipes))
	for id, recipe := range recipes {
		entries = append(entries, entry{
			ID: id, Title: recipe.Title, Surfaces: recipe.Surfaces, NotTargeted: recipe.NotTargeted,
		})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].ID < entries[j].ID })
	if asJSON {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(entries)
	}
	var listing strings.Builder
	for _, entry := range entries {
		fmt.Fprintf(&listing, "%s — %s\n", entry.ID, entry.Title)
		for _, s := range entry.Surfaces {
			fmt.Fprintf(&listing, "  %s: door=%s, elicitation=%s, cards=%s, push=%s [%s]\n    %s\n",
				s.ID, s.Door, s.Elicitation, s.Cards, s.Push, s.Verified, s.Install)
		}
		for _, e := range entry.NotTargeted {
			fmt.Fprintf(&listing, "  Not targeted: %s (%s) [%s]\n", e.Tool, e.Reason, e.Verified)
		}
	}
	_, err := io.WriteString(out, listing.String())
	return err
}

func newConnectCmd(recipes map[string]connectRecipe, openBrowser func(context.Context, int) (connectBrowser, func(), error)) *cobra.Command {
	var origin, browserName string
	var cli, guide, noOpen, installLink, launchCheck, list, asJSON bool
	var prefillParam string
	cmd := &cobra.Command{
		Use:   "connect --gateway <client> | --list [--json]",
		Short: "Connect a client to Bashy with human approval",
		Args: func(cmd *cobra.Command, args []string) error {
			if list {
				return cobra.NoArgs(cmd, args)
			}
			if asJSON {
				return errors.New("--json requires --list")
			}
			return cobra.ExactArgs(1)(cmd, args)
		},
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if list {
				return listConnectRecipes(cmd.OutOrStdout(), recipes, asJSON)
			}
			r, ok := recipes[args[0]]
			if !ok {
				return fmt.Errorf("unknown connector client %q", args[0])
			}
			endpoint, err := connectEndpoint(origin)
			if err != nil {
				return err
			}
			if launchCheck {
				// The owner's live check of prompt prefill: print the address
				// to open by hand. Nothing is opened or driven from here.
				if r.Launch == nil {
					return errors.New("this client has no launch entry")
				}
				link, err := r.Launch.probeURL(prefillParam)
				if err != nil {
					return err
				}
				fmt.Fprintln(cmd.OutOrStdout(), link)
				fmt.Fprintf(cmd.ErrOrStderr(), "prefill: %s. Open the address signed in. Record verified only when the message is in the composer and was not sent; record unsupported when it is absent or was sent.\n", r.Launch.Prefill)
				return nil
			}
			if installLink {
				src := r
				if src.Reuse != "" {
					src = recipes[src.Reuse]
				}
				link, err := src.installLinkFor(endpoint)
				if err != nil {
					return err
				}
				fmt.Fprintln(cmd.OutOrStdout(), link)
				return nil
			}
			if cli {
				if r.CLI == nil {
					return errors.New("this client has no CLI installer")
				}
				if !confirmConnect(cmd.InOrStdin(), cmd.ErrOrStderr(), r.Title, endpoint) {
					return errors.New("connection declined")
				}
				if err := r.CLI.install(cmd.Context(), endpoint, cmd.OutOrStdout(), cmd.ErrOrStderr()); err != nil {
					return err
				}
				fmt.Fprintln(cmd.OutOrStdout(), "Server configured. Complete OAuth in your client when prompted.")
				return nil
			}
			if r.Reuse != "" {
				parent := recipes[r.Reuse]
				parent.Title = r.Title
				parent.Note = strings.TrimSpace(parent.Note + "\n" + r.Note)
				if r.FreeTier != nil {
					parent.FreeTier = r.FreeTier
				}
				if r.Automation != nil {
					parent.Automation = r.Automation
				}
				r = parent
			}
			if r.Settings == "" {
				return errors.New("this client uses --cli")
			}
			// One hub proxies every browser and profile; an older hub is
			// reached on the browser's own port (live.Route).
			port, target, err := live.Route(cmd.Context(), 0, live.Target{Browser: browserName})
			if err != nil {
				return err
			}
			live.SetTarget(target)
			if r.Browser && !guide {
				ctx, cancel := context.WithTimeout(cmd.Context(), 50*time.Second)
				defer cancel()
				client, closeBrowser, err := openBrowser(ctx, port)
				if err == nil {
					defer closeBrowser()
					err = r.drive(ctx, client, endpoint)
					if err == nil {
						fmt.Fprintln(cmd.OutOrStdout(), "Browser handoff. Review the permission prompt and complete OAuth in the browser.")
						return nil
					}
				}
				fmt.Fprintf(cmd.ErrOrStderr(), "connect: %v. Opening the connect sheet.\n", err)
			}
			return r.sheet(cmd.OutOrStdout(), cmd.ErrOrStderr(), endpoint, port, target, noOpen)
		},
	}
	cmd.Flags().StringVar(&origin, "origin", connectOrigin, "gateway origin")
	cmd.Flags().StringVar(&browserName, "browser", "chrome", "browser connected to the live hub")
	cmd.Flags().BoolVar(&cli, "cli", false, "configure the local CLI after confirmation")
	cmd.Flags().BoolVar(&guide, "guide", false, "generate the guided connect sheet")
	cmd.Flags().BoolVar(&noOpen, "no-open", false, "write the fallback sheet without opening it")
	cmd.Flags().BoolVar(&installLink, "install-link", false, "print the one-click install link for this client and exit")
	cmd.Flags().BoolVar(&launchCheck, "launch-check", false, "print the address for a live check of this assistant's prompt prefill and exit")
	cmd.Flags().StringVar(&prefillParam, "prefill-param", "", "with --launch-check: a candidate query parameter to try")
	cmd.Flags().BoolVar(&list, "list", false, "list connector clients and their surface profiles")
	cmd.Flags().BoolVar(&asJSON, "json", false, "with --list: print the catalog profiles as JSON")
	cmd.MarkFlagsMutuallyExclusive("cli", "guide", "install-link", "launch-check", "list")
	return cmd
}

func runGatewayConnect(ctx context.Context, args []string) error {
	recipes, err := readConnectRecipes(connectRecipes)
	if err != nil {
		return err
	}
	cmd := newConnectCmd(recipes, func(ctx context.Context, port int) (connectBrowser, func(), error) {
		if !live.LiveStatus(ctx, port).Reachable {
			return nil, nil, errors.New("live browser is unavailable (check bashy browser --mode live status)")
		}
		client, err := live.NewClient(ctx, port)
		if err != nil {
			return nil, nil, errors.New("live browser hub is unavailable")
		}
		return client, func() { client.Close() }, nil
	})
	cmd.SilenceErrors = true
	setCobraArgs(cmd, args)
	return cmd.ExecuteContext(ctx)
}
