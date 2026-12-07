// The loopback fixture models the public DCR request and authorization redirect.
// Callback URLs are inspected as Location headers and are never followed.
package vendorgateway

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
)

var geminiCallback = regexp.MustCompile(`^https://oauth-redirect\.googleusercontent\.com/r/user_bound_custom-mcp-[A-Za-z0-9_-]+-[A-Za-z0-9.-]+$`)

func googleCallbackAllowed(uri string) bool {
	return uri == "https://antigravity.google/oauth-callback" ||
		uri == "https://antigravity.google.com/oauth/callback" ||
		geminiCallback.MatchString(uri)
}

type registration struct {
	Name      string   `json:"client_name"`
	Redirects []string `json:"redirect_uris"`
}

func TestGoogleOAuthCallbacks(t *testing.T) {
	for _, tc := range []struct {
		name, client, redirect string
		allowed                bool
	}{
		{"Gemini per-user", "Gemini", "https://oauth-redirect.googleusercontent.com/r/user_bound_custom-mcp-12345-ai.dhnt.io", true},
		{"Antigravity local", "Google Antigravity", "https://antigravity.google/oauth-callback", true},
		{"Antigravity remote", "Google Antigravity Remote", "https://antigravity.google.com/oauth/callback", true},
		{"Gemini look-alike host", "Gemini", "https://oauth-redirect.googleusercontent.com.example/r/user_bound_custom-mcp-12345-ai.dhnt.io", false},
		{"Antigravity look-alike path", "Google Antigravity Remote", "https://antigravity.google.com/oauth-callback", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// One registration per isolated fake gateway.
			var registered sync.Map
			mux := http.NewServeMux()
			mux.HandleFunc("/register", func(w http.ResponseWriter, r *http.Request) {
				var req registration
				if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&req) != nil || req.Name == "" || len(req.Redirects) != 1 {
					http.Error(w, "invalid registration", http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				uri := req.Redirects[0]
				if !googleCallbackAllowed(uri) {
					w.WriteHeader(http.StatusBadRequest)
					json.NewEncoder(w).Encode(map[string]string{"error": "invalid_redirect_uri", "error_description": "Unrecognized callback: " + uri})
					return
				}
				registered.Store("fixture-client", uri)
				w.WriteHeader(http.StatusCreated)
				json.NewEncoder(w).Encode(map[string]string{"client_id": "fixture-client"})
			})
			mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				uri, ok := registered.Load(q.Get("client_id"))
				if !ok || uri != q.Get("redirect_uri") || q.Get("response_type") != "code" {
					http.Error(w, "invalid authorization request", http.StatusBadRequest)
					return
				}
				callback := q.Get("redirect_uri") + "?" + url.Values{"code": {"fixture-code"}, "state": {q.Get("state")}}.Encode()
				http.Redirect(w, r, callback, http.StatusFound)
			})
			srv := httptest.NewServer(mux)
			defer srv.Close()
			client := srv.Client()
			client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

			body, err := json.Marshal(registration{tc.client, []string{tc.redirect}})
			if err != nil {
				t.Fatal(err)
			}
			resp, err := client.Post(srv.URL+"/register", "application/json", bytes.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			var result map[string]string
			if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
				t.Fatal(err)
			}
			if !tc.allowed {
				if resp.StatusCode != http.StatusBadRequest || result["error"] != "invalid_redirect_uri" || !strings.Contains(result["error_description"], tc.redirect) || result["client_id"] != "" {
					t.Fatalf("registration refusal: HTTP %d, %v", resp.StatusCode, result)
				}
				return
			}
			if resp.StatusCode != http.StatusCreated || result["client_id"] == "" {
				t.Fatalf("registration: HTTP %d, %v", resp.StatusCode, result)
			}
			const state = "test state"
			query := url.Values{"client_id": {result["client_id"]}, "redirect_uri": {tc.redirect}, "response_type": {"code"}, "state": {state}}
			auth, err := client.Get(srv.URL + "/authorize?" + query.Encode())
			if err != nil {
				t.Fatal(err)
			}
			defer auth.Body.Close()
			location, err := auth.Location()
			if err != nil {
				t.Fatal(err)
			}
			params := location.Query()
			location.RawQuery = ""
			if auth.StatusCode != http.StatusFound || location.String() != tc.redirect || params.Get("code") == "" || params.Get("state") != state {
				t.Fatalf("authorization: HTTP %d, Location %q", auth.StatusCode, auth.Header.Get("Location"))
			}
		})
	}
}
