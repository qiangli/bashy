// Package taas supplies the fake account and signed app boundary used by
// the native circle test. The container scenario also checks real Outpost.
package taas

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/qiangli/yoke/pkg/coopauth"
	"github.com/qiangli/yoke/pkg/fleet"
)

type Account struct{ User, Relation string }

func WorkFront(door *url.URL, accounts map[string]Account, secret string) http.Handler {
	proxy := httputil.NewSingleHostReverseProxy(door)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if r.URL.Path == "/api/v1/tokens/exchange" {
			if _, ok := accounts[token]; !ok {
				http.Error(w, "unknown fixture account", 403)
				return
			}
			_ = json.NewEncoder(w).Encode(fleet.TokenExchangeResponse{Token: "app-" + token, ExpiresAt: time.Now().Add(time.Minute)})
			return
		}
		key, app := strings.CutPrefix(token, "app-")
		a, ok := accounts[key]
		prefix, name, route := strings.Cut(r.URL.Path, "/offers/")
		if !ok || !app || !route || prefix != "/matrix/h/receiver/app/offer-"+name {
			http.Error(w, "unknown fixture app", 403)
			return
		}
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		sign := func(text string) string {
			mac := hmac.New(sha256.New, []byte(secret))
			mac.Write([]byte(text))
			return hex.EncodeToString(mac.Sum(nil))
		}
		r.Header.Del("Authorization")
		r.Header.Set(coopauth.HdrForwardedPrefix, prefix)
		r.Header.Set(coopauth.HdrRemoteUser, a.User)
		r.Header.Set(coopauth.HdrIdentityTs, ts)
		r.Header.Set(coopauth.HdrRelationship, a.Relation)
		r.Header.Set(coopauth.HdrIdentitySig, sign(a.User+"\n\n"+prefix+"\n"+ts))
		r.Header.Set(coopauth.HdrRelationshipSig, sign("v2\n"+a.Relation+"\n\n\n\n"+a.User+"\n"+prefix+"\n"+ts))
		r.URL.Path = "/offers/" + name
		proxy.ServeHTTP(w, r)
	})
}
