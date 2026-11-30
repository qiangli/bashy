package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type fixtureTransport func(*http.Request) (*http.Response, error)

func (f fixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestGitHubBlobReadsRawSkill(t *testing.T) {
	const address = "https://github.com/example/repo/blob/release%2Fv1/with%20space/SKILL.md"
	const raw = "https://raw.githubusercontent.com/example/repo/release%2Fv1/with%20space/SKILL.md"
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = fixtureTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.URL.String() != raw {
			return nil, fmt.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		body := "---\nname: fixture-blob\ndescription: Fixture skill.\n---\n# Fixture\n"
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	var work staging
	defer work.cleanup()
	got, err := detectAddress(context.Background(), address, nil, &work, true)
	if err != nil || got.Kind != "skill" || got.Name != "fixture-blob" || got.Address != address || got.SHA256 == "" {
		t.Fatalf("blob detection: %+v, %v", got, err)
	}
}
