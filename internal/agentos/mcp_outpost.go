package agentos

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/qiangli/yoke/pkg/coopauth"
	"github.com/qiangli/yoke/pkg/webconsole"
)

// mcpOutpostApp is the part of one outpost app registration the MCP fronts
// read: its signing key, its login posture and its loopback upstream.
type mcpOutpostApp struct {
	Name         string `json:"name"`
	SSOSecret    string `json:"sso_secret"`
	RequireLogin bool   `json:"require_login"`
	Scheme       string `json:"scheme"`
	Host         string `json:"host"`
	Port         int    `json:"port"`
	BasePath     string `json:"base_path"`
}

type mcpOutpostConfig struct {
	OAuth2Email string            `json:"oauth2_email"`
	AdminUsers  []string          `json:"admin_users"`
	ServiceSSO  map[string]string `json:"service_sso"`
	Apps        []mcpOutpostApp   `json:"apps"`
	Cloudbox    *struct {
		OwnerEmail string `json:"owner_email"`
	} `json:"cloudbox"`
}

// isHostOwner reports whether a signed identity is the host's owner: a
// populated admin_users list is the authority (as in outpost and the
// console), else the paired owner (ownerEmail: the current pairing, else
// oauth2_email).
func (c mcpOutpostConfig) isHostOwner(email string) bool {
	email = strings.TrimSpace(email)
	if email == "" {
		return false
	}
	if len(c.AdminUsers) > 0 {
		for _, a := range c.AdminUsers {
			if strings.EqualFold(strings.TrimSpace(a), email) {
				return true
			}
		}
		return false
	}
	return strings.EqualFold(c.ownerEmail(), email)
}

// hasHostOwner reports whether the config names the host's owner at all.
func (c mcpOutpostConfig) hasHostOwner() bool {
	return len(c.AdminUsers) > 0 || c.ownerEmail() != ""
}

func (c mcpOutpostConfig) ownerEmail() string {
	// The current pairing is authoritative. Only legacy-only hosts use
	// the top-level exchange identity.
	if c.Cloudbox != nil {
		return strings.TrimSpace(c.Cloudbox.OwnerEmail)
	}
	return strings.TrimSpace(c.OAuth2Email)
}

// Re-read the host's private app key on each request: outpost may provision it
// after this process starts, or rotate it without restarting the MCP server.
// No token is accepted on the command line or returned in diagnostics.
func readMCPOutpostConfig() (mcpOutpostConfig, bool) {
	var config mcpOutpostConfig
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return config, false
		}
		dir = filepath.Join(home, ".config")
	}
	path := filepath.Join(dir, "matrix", "agent.json")
	f, err := os.Open(path)
	if err != nil {
		return config, false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || (runtime.GOOS != "windows" && st.Mode().Perm()&0077 != 0) {
		return config, false
	}
	if json.NewDecoder(f).Decode(&config) != nil {
		return config, false
	}
	return config, true
}

// signingKeys are the keys outpost signs an app's requests with: the service
// unit (service_sso) or an app published with `outpost apps add
// --trust-cloud-identity` (apps[].sso_secret). Both are host-private entries
// in the same 0600 file; nothing else is ever accepted.
func (c mcpOutpostConfig) signingKeys(app string) []string {
	var keys []string
	if key := strings.TrimSpace(c.ServiceSSO[app]); key != "" {
		keys = append(keys, key)
	}
	for _, entry := range c.Apps {
		if key := strings.TrimSpace(entry.SSOSecret); entry.Name == app && key != "" {
			keys = append(keys, key)
		}
	}
	return keys
}

// consoleServed reports whether the bashy console serves app, published in
// outpost as name (usually the same): outpost does not publish it (only the console can show it), or its entry
// targets the console's port (webconsole.DefaultPort, or the port of the
// console's own "apps" entry) on the app's mount, /<app>, which is how
// console-hosted apps are published (`outpost apps add APP --url
// http://127.0.0.1:22749/APP`). A self-served app (`outpost apps add APP
// --port PORT` to its own server, as the shapeable website) is not.
func (c mcpOutpostConfig) consoleServed(name, app string) bool {
	entry, ok := c.app(name)
	if !ok {
		return true
	}
	if strings.Trim(entry.BasePath, "/") != app {
		return false
	}
	if entry.Port == webconsole.DefaultPort {
		return true
	}
	console, ok := c.app(siteConsoleMount)
	return ok && name != siteConsoleMount && strings.Trim(console.BasePath, "/") == "" &&
		console.Port == entry.Port && strings.EqualFold(console.Host, entry.Host)
}

// siteConsoleServed is consoleServed; a var so site tests model a
// console-hosted app without a console on their upstream.
var siteConsoleServed = func(c mcpOutpostConfig, name, app string) bool { return c.consoleServed(name, app) }

// siteConsoleMount is the console's own outpost app name (the console's
// default cloud app).
const siteConsoleMount = "apps"

func (c mcpOutpostConfig) app(name string) (mcpOutpostApp, bool) {
	for _, entry := range c.Apps {
		if entry.Name == name {
			return entry, true
		}
	}
	return mcpOutpostApp{}, false
}

func mcpOutpostAuthenticate(r *http.Request) bool {
	if !coopauth.IsLoopbackAddr(r.RemoteAddr) {
		return false
	}
	config, ok := readMCPOutpostConfig()
	if !ok {
		return false
	}
	verified := false
	for _, key := range config.signingKeys("bashy-mcp") {
		if coopauth.VerifyOutpost(r, []byte(key)) {
			verified = true
			break
		}
	}
	if !verified {
		return false
	}
	// Trust only the signed identity, never the advisory cloud role. Reject
	// conflicting aliases rather than letting downstream code pick another user.
	caller := r.Header.Get(coopauth.HdrRemoteUser)
	if strings.TrimSpace(caller) == "" {
		return false
	}
	for _, key := range []string{coopauth.HdrRemoteEmail, "X-Periscope-User"} {
		if v := r.Header.Get(key); v != "" && v != caller {
			return false
		}
	}
	prefix := strings.TrimRight(r.Header.Get(coopauth.HdrForwardedPrefix), "/")
	return strings.HasSuffix(prefix, "/app/bashy-mcp")
}

// The HTTP front has already verified the caller. Resolve its relationship
// through the same signed stamp the gateway shape and chat handlers use.
func mcpOutpostCallerGate() mcpsdk.Middleware {
	return mcpCallerGate(true, func(call *mcpsdk.CallToolRequest) string {
		return (&siteMCP{outpost: true, stamp: mcpGatewayApp}).caller(requestHeader(call)).Tier
	})
}
