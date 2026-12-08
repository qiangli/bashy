// Package recipe reads the real-run pack in place. It owns no runner or fixture.
package recipe

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type Seat struct {
	DirectorModel string `yaml:"director_model" json:"director_model"`
	Harness       string `yaml:"harness" json:"harness"`
	Adapter       string `yaml:"harness_adapter" json:"harness_adapter"`
	Model         string `yaml:"model" json:"model"`
	MinimumBand   int    `yaml:"minimum_band" json:"minimum_band"`
}

type Source struct {
	Question        string   `yaml:"question" json:"question,omitempty"`
	Repository      string   `yaml:"repository" json:"repository"`
	SpecVersion     string   `yaml:"spec_version" json:"spec_version"`
	SpecCommit      string   `yaml:"spec_commit" json:"spec_commit"`
	ReferenceCommit string   `yaml:"reference_commit" json:"reference_commit"`
	Request         string   `yaml:"request" json:"request"`
	Sheet           string   `yaml:"sheet" json:"sheet"`
	Contracts       []string `yaml:"contracts" json:"contracts"`
}

type Inputs struct {
	RowSources map[string]Source          `yaml:"row_sources" json:"row_sources,omitempty"`
	Source     Source                     `yaml:"source" json:"source"`
	Stack      []string                   `yaml:"stack" json:"stack"`
	Rows       map[string]map[string]Seat `yaml:"rows" json:"-"`
	Directory  string                     `yaml:"-" json:"-"`
	Files      map[string]string          `yaml:"-" json:"files"`
	Digest     string                     `yaml:"-" json:"digest"`
}

// Load hashes every regular pack file, including instructions and newly added
// files. Call on every invocation (never use Go's cached test result as a run).
// The paths in Directory remain authoritative: no pack file is staged or copied.
func Load(directory string) (*Inputs, error) {
	abs, err := filepath.Abs(directory)
	if err != nil {
		return nil, err
	}
	p := &Inputs{Directory: abs}
	data, err := os.ReadFile(filepath.Join(abs, "seats.yaml"))
	if err != nil {
		return nil, fmt.Errorf("read real-run seats.yaml: %w", err)
	}
	if err := yaml.Unmarshal(data, p); err != nil {
		return nil, err
	}
	if len(p.Rows["rehearsal"]) != 3 {
		return nil, fmt.Errorf("repair seats.yaml: rehearsal requires owner, admin and contractor")
	}
	for _, name := range []string{"owner", "admin", "contractor"} {
		s := p.Rows["rehearsal"][name]
		if s.Harness != "starter-gate-stand-in" || s.Adapter != "codex" || s.Model == "" || s.DirectorModel == "" || s.MinimumBand < 1 {
			return nil, fmt.Errorf("repair rehearsal.%s: select starter-gate-stand-in with harness_adapter codex and explicit models/band", name)
		}
	}
	if p.Source.Repository == "" || len(p.Source.SpecCommit) != 40 || len(p.Source.ReferenceCommit) != 40 || p.Source.SpecVersion == "" || len(p.Source.Contracts) != 2 {
		return nil, fmt.Errorf("repair seats.yaml source: require repository, full immutable commits, version and both contracts")
	}
	for _, ref := range []string{p.Source.SpecCommit, p.Source.ReferenceCommit} {
		if _, err := hex.DecodeString(ref); err != nil {
			return nil, fmt.Errorf("repair seats.yaml source: commit identities must be hexadecimal")
		}
	}
	for _, path := range append([]string{p.Source.Request, p.Source.Sheet}, p.Source.Contracts...) {
		if !fs.ValidPath(path) || strings.Contains(path, "\\") {
			return nil, fmt.Errorf("repair source path %q: require a repository-relative path", path)
		}
	}
	p.Files = map[string]string{}
	h := sha256.New()
	err = filepath.WalkDir(abs, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("pack input %s is not a regular file; remove links and special files", d.Name())
		}
		rel, err := filepath.Rel(abs, path)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		name := filepath.ToSlash(rel)
		p.Files[name] = hex.EncodeToString(sum[:])
		fmt.Fprintf(h, "%s\x00%s\n", name, p.Files[name])
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, name := range []string{"seats.yaml", "DAG.md", "scrub.bsh"} {
		if p.Files[name] == "" {
			return nil, fmt.Errorf("missing real-run %s; restore the pack before rehearsing", name)
		}
	}
	p.Digest = hex.EncodeToString(h.Sum(nil))
	return p, nil
}

// Unchanged refuses a mixed-input result if any file changed during the run.
func (p *Inputs) Unchanged() error {
	now, err := Load(p.Directory)
	if err != nil {
		return err
	}
	if now.Digest != p.Digest {
		return fmt.Errorf("real-run pack changed during rehearsal; rerun all stages with the new inputs")
	}
	return nil
}

var Stages = []string{"pack_inputs", "accounts", "request", "dispatch", "stand_in_change", "owner_approval", "admin_load", "judge", "result_row", "scrub", "publish_scratch"}

const FakeLayers = "The hub and owner identities are cloudboxfake; owner authorize uses the seat-host fake verifier; harness launch targets the gate's headless stand-in through the configured adapter. Genie uses a controlled model stub, and shape activation copies the verified binary inside the fixture. The real run is the first to exercise the real hub, owner authorization and vendor harness launch."

func Layers(row string) string {
	if row == "visitor-aoc" {
		return FakeLayers + " Visitor opens the website shaping layer and calls site MCP directly on loopback as anonymous; satellite/outpost ingress is fake-replaced and NOT exercised. website.bsh serve does not start/register site MCP; the gate composes the shipped layer binary and bashy mcp serve."
	}
	return FakeLayers
}

// ValidateStages requires one affirmative observation per stage. A helper exit
// status, a duplicate row or a native preflight is not rehearsal evidence.
func RequiredStages(row string) []string {
	stages := append([]string(nil), Stages...)
	if row == "visitor-aoc" {
		stages = append(stages, "site_setup", "public_site_offline_registration", "site_mcp_unsigned_transport", "anonymous_shape_refusals", "visitor_open_site", "visitor_question", "admin_reads_question", "visitor_triage_candidate", "visitor_resolved", "visitor_owner_only", "verify_preview", "after_change")
	}
	if row == "solo" {
		stages = []string{"pack_inputs", "accounts", "harness_tools", "shape_wish", "stand_in_change", "verify_preview", "owner_approval", "after_change", "admin_load", "judge", "result_row", "scrub", "publish_scratch"}
	}
	return stages
}

func ValidateStages(cases map[string][]string, row ...string) error {
	name := ""
	if len(row) > 0 {
		name = row[0]
	}
	if name == "solo" {
		for _, forbidden := range []string{"request", "dispatch", "director_tools", "steward_live", "harness_question"} {
			if _, ok := cases[forbidden]; ok {
				return fmt.Errorf("solo must use shape_wish, not director stage %s", forbidden)
			}
		}
	}
	for _, name := range RequiredStages(name) {
		statuses := cases[name]
		if len(statuses) != 1 || statuses[0] != "PASS" {
			return fmt.Errorf("rehearsal stage %s requires exactly one PASS, got %v", name, statuses)
		}
	}
	for name, statuses := range cases {
		if len(statuses) != 1 || statuses[0] != "PASS" {
			return fmt.Errorf("rehearsal stage %s requires exactly one PASS, got %v", name, statuses)
		}
	}
	return nil
}

// Seats selects business roles without inventing an absent admin or contractor.
func (p *Inputs) Seats(row string) (map[string]Seat, error) {
	seats := p.Rows[row]
	if _, ok := seats["owner"]; !ok {
		return nil, fmt.Errorf("seats row %q has no owner; select a row with an owner", row)
	}
	for role, seat := range seats {
		if role == "visitor" && row == "visitor-aoc" && seat.Harness == "public-site-mcp" && seat.Model == "none" {
			continue
		}
		if role != "owner" && role != "admin" && role != "contractor" {
			return nil, fmt.Errorf("unknown seat %q; use owner, admin or contractor", role)
		}
		if seat.Harness != "starter-gate-stand-in" || seat.Adapter != "codex" || seat.Model == "" || seat.DirectorModel == "" || seat.MinimumBand < 1 {
			return nil, fmt.Errorf("seat %s must bind the gate stand-in, codex adapter and explicit models/band", role)
		}
	}
	return seats, nil
}

// SelectSource changes only this invocation; the pack's price source stays pinned.
func (p *Inputs) SelectSource(row string) error {
	if source, ok := p.RowSources[row]; ok {
		if len(source.SpecCommit) != 40 || len(source.ReferenceCommit) != 40 || len(source.Contracts) != 2 || source.Repository == "" || source.SpecVersion == "" {
			return fmt.Errorf("row %s has incomplete immutable source", row)
		}
		for _, ref := range []string{source.SpecCommit, source.ReferenceCommit} {
			if _, err := hex.DecodeString(ref); err != nil {
				return err
			}
		}
		for _, path := range append([]string{source.Question, source.Request, source.Sheet}, source.Contracts...) {
			if !fs.ValidPath(path) || strings.Contains(path, "\\") {
				return fmt.Errorf("invalid row source path %q", path)
			}
		}
		p.Source = source
	} else if row == "visitor-aoc" {
		return fmt.Errorf("visitor-aoc needs its own source pin")
	}
	return nil
}
