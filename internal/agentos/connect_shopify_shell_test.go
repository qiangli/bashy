package agentos

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

// Shell is closed and needs a real store, so a stand-in plays it: a plain
// remote MCP client that knows only the URL a person copies from the connect
// sheet. It proves the recipe and the sign-in route, not Shell itself.
func TestGatewayConnectCatalogShopifyShellFakeGateway(t *testing.T) {
	gateway := &fakeOAuthGateway{}
	srv := httptest.NewServer(gateway.handler())
	defer srv.Close()

	out, _ := runFixtureConnectCatalog(t, nil, connectRecipes, "shopify-shell", "--no-open", "--origin", srv.URL)
	raw, err := os.ReadFile(strings.TrimSpace(out))
	if err != nil {
		t.Fatalf("read sheet from output %q: %v", out, err)
	}
	sheet := string(raw)
	for _, want := range []string{"Unverified", "Add custom MCP server", "https://shell.app/"} {
		if !strings.Contains(sheet, want) {
			t.Errorf("sheet missing %q", want)
		}
	}
	endpoint := regexp.MustCompile(regexp.QuoteMeta(srv.URL) + `[^"<\s]*`).FindString(sheet)
	if endpoint != srv.URL+"/mcp" {
		t.Fatalf("sheet offers %q, want %q", endpoint, srv.URL+"/mcp")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	const callback = "https://standin.example/callback"
	// The person's browser: follow the sign-in page to the callback, no further.
	browser := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	signIns := 0
	handler, err := auth.NewAuthorizationCodeHandler(&auth.AuthorizationCodeHandlerConfig{
		DynamicClientRegistrationConfig: &auth.DynamicClientRegistrationConfig{Metadata: &oauthex.ClientRegistrationMetadata{
			ClientName: "stand-in", RedirectURIs: []string{callback},
		}},
		AuthorizationCodeFetcher: func(ctx context.Context, args *auth.AuthorizationArgs) (*auth.AuthorizationResult, error) {
			signIns++
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, args.URL, nil)
			if err != nil {
				return nil, err
			}
			resp, err := browser.Do(req)
			if err != nil {
				return nil, err
			}
			defer resp.Body.Close()
			back, err := url.Parse(resp.Header.Get("Location"))
			if err != nil {
				return nil, err
			}
			return &auth.AuthorizationResult{Code: back.Query().Get("code"), State: back.Query().Get("state")}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "stand-in", Version: "0"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: endpoint, OAuthHandler: handler}, nil)
	if err != nil {
		t.Fatalf("connect with the sheet's URL: %v", err)
	}
	defer session.Close()
	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tools.Tools) != 1 || tools.Tools[0].Name != "hosts" {
		t.Errorf("tools = %+v, want the gateway's hosts tool", tools.Tools)
	}

	gateway.mu.Lock()
	defer gateway.mu.Unlock()
	if signIns != 1 || gateway.registrations != 1 || !gateway.pkceOK || gateway.challengeMeth != "S256" {
		t.Errorf("sign-ins %d, registrations %d, PKCE ok %v (%s); want one of each with S256", signIns, gateway.registrations, gateway.pkceOK, gateway.challengeMeth)
	}
	if methods := strings.Join(gateway.mcpMethods, " "); !strings.Contains(methods, "initialize") || !strings.Contains(methods, "tools/list") {
		t.Errorf("gateway saw %q, want initialize and tools/list after the sign-in", methods)
	}
}

// Until a live store connects, every place that names the route says so.
func TestGatewayConnectShopifyShellStaysUnverified(t *testing.T) {
	recipes, err := readConnectRecipes(connectRecipes)
	if err != nil {
		t.Fatal(err)
	}
	r, ok := recipes["shopify-shell"]
	if !ok {
		t.Fatal("shopify-shell missing from the catalog")
	}
	if r.Level != "L0" || r.Browser || !strings.Contains(r.LevelNote, "UNVERIFIED") || !strings.Contains(r.Note, "Unverified") {
		t.Errorf("shopify-shell = %s browser=%v %q / %q; want L0, guided only and marked unverified. After a live connection, update the recipe, examples/shopify-shell/README.md and this test together", r.Level, r.Browser, r.LevelNote, r.Note)
	}
	for _, s := range r.Surfaces {
		if !strings.HasPrefix(s.Verified, "docs ") || !strings.Contains(s.Install, "Unverified") {
			t.Errorf("surface %s claims %q / %q without a live store", s.ID, s.Verified, s.Install)
		}
	}
}
