package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// StatusContext is the name the verdict carries on a commit.
const StatusContext = "bashy/contained-gate"

// StatusPoster creates GitHub commit statuses:
// POST /repos/{owner}/{repo}/statuses/{sha}.
type StatusPoster struct {
	API       string // https://api.github.com
	Repo      string // owner/name
	TokenFile string
	Client    *http.Client
}

// Post reads the token on every call, so a rotated token file needs no restart.
func (s *StatusPoster) Post(ctx context.Context, sha, state, description string) error {
	raw, err := os.ReadFile(s.TokenFile)
	token := strings.TrimSpace(string(raw))
	if err != nil || token == "" {
		return fmt.Errorf("commit status for %s not posted: no token in %s (%v)\n  fix: write a GitHub token with commit-status write access to that file, or unset BASHY_MERGE_GATE_STATUS_TOKEN_FILE to turn statuses off", short(sha), s.TokenFile, err)
	}
	if len(description) > 140 {
		description = description[:140]
	}
	body, err := json.Marshal(map[string]string{"state": state, "context": StatusContext, "description": description})
	if err != nil {
		return err
	}
	url := strings.TrimRight(s.API, "/") + "/repos/" + s.Repo + "/statuses/" + sha
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "bashy-merge-gate")
	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("commit status for %s not posted: %w\n  fix: check that this host reaches %s", short(sha), err, s.API)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusCreated {
		return nil
	}
	answer, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	fix := "see the answer above"
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		fix = "the token in " + s.TokenFile + " is not valid or has expired: replace it"
	case http.StatusForbidden, http.StatusNotFound:
		fix = "the token in " + s.TokenFile + " needs commit-status write access to " + s.Repo + " (classic scope repo:status, or fine-grained \"Commit statuses: read and write\"), and -status-repo must name the repository that has the commit"
	case http.StatusUnprocessableEntity:
		fix = "the commit is not in " + s.Repo + ", or it already has 1000 statuses: set -status-repo to the repository the gate polls"
	}
	return fmt.Errorf("commit status for %s not posted: %s answered %s: %s\n  fix: %s", short(sha), url, resp.Status, strings.TrimSpace(string(answer)), fix)
}
