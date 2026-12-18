package startergate

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// Count actual writes (including duplicates), independently of connector receipts.
type paidSites struct {
	freelancer, paypal        *httptest.Server
	writes, releases, payouts atomic.Int32
}

func newPaidSites(t *testing.T, payee string) *paidSites {
	f := new(paidSites)
	f.freelancer = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("freelancer-oauth-v1") != "fixture-owner" {
			http.Error(w, "invalid token", 401)
			return
		}
		response := `{"id":101}`
		if r.Method != "GET" {
			f.writes.Add(1)
		}
		switch r.Method + " " + r.URL.RequestURI() {
		case "POST /projects/0.1/projects/":
			var post struct {
				Budget      struct{ Minimum, Maximum int }
				Description string
			}
			if json.NewDecoder(r.Body).Decode(&post) != nil || post.Budget.Minimum != 4137 || post.Budget.Maximum != 8913 || post.Description == "" {
				http.Error(w, "invalid project", 400)
				return
			}
		case "GET /projects/0.1/projects/101/bids/":
			response = `{"bids":[{"id":7,"bidder_id":55,"amount":6719},{"id":8,"bidder_id":56,"amount":7913}]}`
		case "PUT /projects/0.1/bids/7/?action=award":
		case "PUT /projects/0.1/milestones/31/?action=release":
			f.releases.Add(1)
			var release struct{ Amount int }
			if json.NewDecoder(r.Body).Decode(&release) != nil || release.Amount != 6719 {
				http.Error(w, "wrong milestone amount", 400)
				return
			}
		default:
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"status":"success","result":%s}`, response)
	}))
	f.paypal = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/oauth2/token":
			id, secret, ok := r.BasicAuth()
			if !ok || id != "fixture-app" || secret != "fixture-secret" {
				http.Error(w, "invalid client", 401)
				return
			}
			fmt.Fprint(w, `{"access_token":"fixture-token","token_type":"Bearer","expires_in":3600}`)
		case "POST /v1/payments/payouts":
			f.writes.Add(1)
			f.payouts.Add(1)
			var body struct {
				Header struct {
					ID string `json:"sender_batch_id"`
				} `json:"sender_batch_header"`
				Items []struct {
					Receiver string
					Amount   struct{ Value, Currency string }
				}
			}
			if r.Header.Get("Authorization") != "Bearer fixture-token" || json.NewDecoder(r.Body).Decode(&body) != nil || len(body.Header.ID) != 30 || len(body.Items) != 1 || body.Items[0].Receiver != payee || body.Items[0].Amount.Value != "6719.00" || body.Items[0].Amount.Currency != "USD" {
				http.Error(w, "invalid payout", 400)
				return
			}
			fmt.Fprint(w, `{"batch_header":{"payout_batch_id":"BATCH-1","batch_status":"PENDING"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.freelancer.Close)
	t.Cleanup(f.paypal.Close)
	return f
}
