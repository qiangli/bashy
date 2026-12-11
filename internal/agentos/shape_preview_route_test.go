package agentos

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/yoke/pkg/coopauth"
	"github.com/qiangli/yoke/pkg/shape"
)

const previewCandidateID = "0123456789abcdef"

// stubPreviewExecute captures the request the site gate builds and answers
// with the real preview-result builder, as executeShapeCLI's web branch does.
func stubPreviewExecute(t *testing.T) *[]shapeCLIRequest {
	t.Helper()
	calls := stubSiteShape(t)
	siteShapeExecute = func(_ context.Context, r shapeCLIRequest) (any, error) {
		*calls = append(*calls, r)
		candidate := shape.Candidate{ID: previewCandidateID, App: r.App, Principal: r.User, Status: shape.Verified, Rev: "rev1"}
		return shapePreviewResult(nil, r.App, r.User, candidate, r.PreviewAppRoute, r.PreviewBase), nil
	}
	return calls
}

func previewMemberHeader(t *testing.T, forwarded map[string]string) http.Header {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "shaped.json"), []byte(`{"scopes":{"edit":{"circles":["company"],"groups":["support"]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	oldLookup := shapeAppLookup
	shapeAppLookup = func(string) (shape.App, error) { return shape.App{Name: "site", SourceDir: dir}, nil }
	t.Cleanup(func() { shapeAppLookup = oldLookup })
	header := make(http.Header)
	stampAudience(header, siteTestKey, "member", "member@example.com", "", "company", "support")
	for name, value := range forwarded {
		header.Set(name, value)
	}
	return header
}

func callPreview(t *testing.T, header http.Header) (map[string]any, string) {
	t.Helper()
	s := newSiteMCP(context.Background(), "site", "", true)
	req := &mcpsdk.CallToolRequest{Extra: &mcpsdk.RequestExtra{Header: header}}
	_, out, err := s.shape(context.Background(), req, "shape_preview", shapeCLIRequest{Verb: "preview", ID: previewCandidateID})
	if err != nil {
		return nil, err.Error()
	}
	result, _ := out.Result.(map[string]any)
	return result, ""
}

func TestSiteShapePreviewMemberGetsAppRouteURL(t *testing.T) {
	writeSiteOutpostConfig(t, "http://127.0.0.1:1", false)
	calls := stubPreviewExecute(t)
	header := previewMemberHeader(t, map[string]string{
		coopauth.HdrForwardedProto: "https",
		coopauth.HdrForwardedHost:  "preview.example.test",
	})
	result, refusal := callPreview(t, header)
	if refusal != "" {
		t.Fatal(refusal)
	}
	want := "https://preview.example.test/h/host/app/site/.shape/preview/" + previewCandidateID + "/"
	if result["url"] != want {
		t.Fatalf("member preview url = %v, want %q (full result %v)", result["url"], want, result)
	}
	if _, hasNote := result["note"]; hasNote {
		t.Fatalf("full app-route preview carries a note: %v", result)
	}
	if strings.Contains(result["url"].(string), "127.0.0.1") {
		t.Fatalf("remote caller handed a loopback URL: %v", result["url"])
	}
	if len(*calls) != 1 || !(*calls)[0].PreviewAppRoute || (*calls)[0].PreviewBase == nil ||
		(*calls)[0].PreviewBase.String() != "https://preview.example.test/h/host/app/site" || (*calls)[0].User != "member@example.com" {
		t.Fatalf("preview request = %+v", *calls)
	}
}

func TestSiteShapePreviewWithoutPublicBaseIsRelativeWithNote(t *testing.T) {
	for _, tc := range []struct {
		name      string
		forwarded map[string]string
	}{
		{name: "no forwarded base", forwarded: nil},
		{name: "loopback forwarded host", forwarded: map[string]string{
			coopauth.HdrForwardedProto: "https", coopauth.HdrForwardedHost: "127.0.0.1:18880"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeSiteOutpostConfig(t, "http://127.0.0.1:1", false)
			calls := stubPreviewExecute(t)
			result, refusal := callPreview(t, previewMemberHeader(t, tc.forwarded))
			if refusal != "" {
				t.Fatal(refusal)
			}
			if result["url"] != ".shape/preview/"+previewCandidateID+"/" {
				t.Fatalf("preview url = %v, want the app-relative path (full result %v)", result["url"], result)
			}
			wantNote := "The outpost app base could not be determined. Open this path relative to the app's outpost route."
			if result["note"] != wantNote {
				t.Fatalf("preview note = %v, want %q", result["note"], wantNote)
			}
			if len(*calls) != 1 || !(*calls)[0].PreviewAppRoute || (*calls)[0].PreviewBase != nil {
				t.Fatalf("preview request = %+v, want app-route with a nil base", *calls)
			}
		})
	}
}

func TestShapePreviewGatewayUsesSiblingAppRoute(t *testing.T) {
	writeSiteOutpostConfig(t, "http://127.0.0.1:1", false)
	oldLookup := shapeAppLookup
	shapeAppLookup = func(string) (shape.App, error) { return shape.App{Name: "site"}, nil }
	t.Cleanup(func() { shapeAppLookup = oldLookup })
	s := newSiteMCP(context.Background(), "site", "", true)
	s.stamp = mcpGatewayApp
	header := make(http.Header)
	header.Set(coopauth.HdrForwardedProto, "https")
	header.Set(coopauth.HdrForwardedHost, "preview.example.test")
	header.Set(coopauth.HdrForwardedPrefix, "/h/host/app/"+mcpGatewayApp)
	req := &mcpsdk.CallToolRequest{Extra: &mcpsdk.RequestExtra{Header: header}}
	base, err := s.previewAppBase(siteCaller{Principal: "member@example.com", Tier: siteTierMember}, req)
	if err != nil {
		t.Fatal(err)
	}
	if base == nil || base.String() != "https://preview.example.test/h/host/app/site" {
		t.Fatalf("gateway preview base = %v, want the sibling /app/site route", base)
	}
}

func TestShapePreviewLocalCLIURLUnchanged(t *testing.T) {
	console, err := shapeConsoleURL("http://127.0.0.1:22749")
	if err != nil {
		t.Fatal(err)
	}
	candidate := shape.Candidate{ID: previewCandidateID, App: "site", Principal: "owner@example.com", Status: shape.Verified, Rev: "rev1"}
	result := shapePreviewResult(console, "site", "owner@example.com", candidate, false, nil)
	want := "http://127.0.0.1:22749/shape/site/preview/" + previewCandidateID + "/"
	if result["url"] != want {
		t.Fatalf("local preview url = %v, want %q", result["url"], want)
	}
	if _, hasNote := result["note"]; hasNote {
		t.Fatalf("local preview carries a remote note: %v", result)
	}
	// The remote builder joins paths on the app base and clears RawPath.
	base := &url.URL{Scheme: "https", Host: "preview.example.test", Path: "/h/host/app/site", RawPath: "/h/host/app/site"}
	remote := shapePreviewResult(nil, "site", "member@example.com", candidate, true, base)
	if remote["url"] != "https://preview.example.test/h/host/app/site/.shape/preview/"+previewCandidateID+"/" {
		t.Fatalf("app-route preview url = %v", remote["url"])
	}
}

// An app not published through the outpost has no preview address for a
// remote caller: the result carries the candidate and the note, never a url.
func TestShapePreviewUnreachableHasNoURL(t *testing.T) {
	candidate := shape.Candidate{ID: "c1", App: "site"}
	result := shapePreviewUnreachableResult("site", "member@example.com", candidate, "app site is not published through the outpost, so no app route can be built; the owner can inspect the publication with `outpost apps list`")
	if _, ok := result["url"]; ok {
		t.Fatalf("unreachable preview carries a url: %v", result)
	}
	note, _ := result["note"].(string)
	if !strings.Contains(note, "not published through the outpost") || !strings.Contains(note, "outpost apps list") || result["candidate"] == nil {
		t.Fatalf("unreachable preview = %v, want the candidate and a note with cause and fix", result)
	}
}
