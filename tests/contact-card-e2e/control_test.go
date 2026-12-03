package contactcard

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	"github.com/libp2p/go-libp2p/p2p/host/autonat"
	"github.com/libp2p/go-libp2p/p2p/host/autonat/pb"
	"github.com/libp2p/go-msgio/pbio"
	ma "github.com/multiformats/go-multiaddr"
	"github.com/qiangli/yoke/pkg/boundary"
	"github.com/qiangli/yoke/pkg/fleet/cloudboxfake"
)

const controlPort = "18080"
const relayPort = "18081"

// controlTLSPort serves the same fixture over HTTPS (self-signed for
// contact-control) so HTTPS-only clients such as herald can reach it.
const controlTLSPort = "18443"
const relayName = "contact-relay"

type fixtureOwner struct {
	Email string `json:"email"`
	Host  string `json:"host"`
	Token string `json:"token"`
}

type fixture struct {
	Owners    map[string]fixtureOwner `json:"owners"`
	TicketKey string                  `json:"ticket_key"`
	TLSCert   string                  `json:"tls_cert"`
}

// fixtureTLS returns a self-signed certificate for the control fixture's name.
func fixtureTLS(t *testing.T) (tls.Certificate, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: "contact-control"},
		DNSNames: []string{"contact-control"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true, IsCA: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

type control struct {
	fixture
	fakeURL string
	relayID peer.ID
	key     ed25519.PrivateKey

	mu    sync.Mutex
	peers map[string]string // fixture host to current mesh peer ID
}

func jsonResponse(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func ticketNotFound(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "private, no-store")
	jsonResponse(w, http.StatusNotFound, cloudboxfake.ErrorBody{Code: "not_found", Error: "profile not found"})
}

func (c *control) members(ctx context.Context, owner fixtureOwner) ([]boundary.Member, error) {
	client := &boundary.Client{BaseURL: c.fakeURL, Token: owner.Token, HTTP: &http.Client{Timeout: 3 * time.Second}}
	rows, _, err := client.List(ctx)
	return rows, err
}

func (c *control) ownerByEmail(email string) fixtureOwner {
	for _, owner := range c.Owners {
		if owner.Email == email {
			return owner
		}
	}
	return fixtureOwner{}
}

func (c *control) caller(r *http.Request) fixtureOwner {
	value := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	for _, owner := range c.Owners {
		if value == owner.Token {
			return owner
		}
	}
	return fixtureOwner{}
}

func (c *control) circuit(pid string) string {
	return c.relayAddr() + "/p2p-circuit/p2p/" + pid
}

func (c *control) relayAddr() string {
	return relayTransport() + "/p2p/" + c.relayID.String()
}

func relayTransport() string {
	return "/dns4/contact-control/tcp/" + relayPort
}

func signTicket(key ed25519.PrivateKey, sender, recipient, pid string) (string, error) {
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return "", err
	}
	now := time.Now().UTC()
	return jwt.NewWithClaims(jwt.SigningMethodEdDSA, jwt.MapClaims{
		"iss": "contact-fixture", "aud": "chat:" + recipient, "sub": sender,
		"peer_id": pid, "jti": hex.EncodeToString(id), "iat": now.Unix(),
		"exp": now.Add(10 * time.Minute).Unix(),
	}).SignedString(key)
}

func (c *control) ticket(w http.ResponseWriter, r *http.Request) {
	sender := c.caller(r)
	var in struct {
		To        string
		ProbePeer string `json:"probe_peer"`
	}
	if r.Method != http.MethodPost || sender.Host == "" || json.NewDecoder(r.Body).Decode(&in) != nil {
		ticketNotFound(w)
		return
	}
	recipient := c.ownerByEmail(in.To)
	if recipient.Host == "" {
		ticketNotFound(w)
		return
	}
	rows, err := c.members(r.Context(), recipient)
	if err != nil {
		http.Error(w, "membership unavailable", http.StatusBadGateway)
		return
	}
	for _, row := range rows {
		if row.Email != sender.Email || row.Status != "active" || !row.Mutual {
			continue
		}
		c.mu.Lock()
		from, to := c.peers[sender.Host], c.peers[recipient.Host]
		c.mu.Unlock()
		// The fixture probe has its own transport key. Normal ticket requests
		// always use the identity from the outpost's announcement.
		if r.URL.Path == "/fixture/chat-ticket" {
			if _, err := peer.Decode(in.ProbePeer); err != nil {
				ticketNotFound(w)
				return
			}
			from = in.ProbePeer
		}
		if from == "" || to == "" {
			http.Error(w, "peer offline", http.StatusServiceUnavailable)
			return
		}
		signed, err := signTicket(c.key, sender.Email, recipient.Email, from)
		if err != nil {
			http.Error(w, "ticket unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		jsonResponse(w, http.StatusOK, map[string]any{
			"ticket": signed, "peer": map[string]any{"peer_id": to, "addrs": []string{c.circuit(to)}},
		})
		return
	}
	ticketNotFound(w)
}

func (c *control) handler(proxy http.Handler) http.Handler {
	mux := http.NewServeMux()
	mountTaskPeer(mux)
	mux.Handle("/", proxy)
	mux.HandleFunc("GET /fixture", func(w http.ResponseWriter, _ *http.Request) {
		jsonResponse(w, http.StatusOK, c.fixture)
	})
	mux.HandleFunc("GET /api/v1/peer/relay", func(w http.ResponseWriter, _ *http.Request) {
		jsonResponse(w, http.StatusOK, map[string]any{"relays": []string{c.relayAddr()}})
	})
	mux.HandleFunc("POST /api/v1/peer/announce", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Host   string
			PeerID string `json:"peer_id"`
		}
		if caller := c.caller(r); caller.Host == "" || json.NewDecoder(r.Body).Decode(&in) != nil || in.Host != caller.Host {
			http.Error(w, "invalid fixture announcement", http.StatusBadRequest)
			return
		}
		if _, err := peer.Decode(in.PeerID); err == nil {
			c.mu.Lock()
			c.peers[in.Host] = in.PeerID
			c.mu.Unlock()
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /api/v1/peers", func(w http.ResponseWriter, r *http.Request) {
		caller := c.caller(r)
		c.mu.Lock()
		defer c.mu.Unlock()
		peers := []map[string]any{{"host": relayName, "shared": true, "online": true}}
		for _, o := range c.Owners {
			if pid := c.peers[o.Host]; pid != "" {
				peers = append(peers, map[string]any{"host": o.Host, "owned": o == caller, "shared": o != caller, "online": true})
			}
		}
		jsonResponse(w, http.StatusOK, map[string]any{"peers": peers})
	})
	mux.HandleFunc("POST /api/v1/peer/connect", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			To string `json:"to_host"`
		}
		if c.caller(r).Host == "" || json.NewDecoder(r.Body).Decode(&in) != nil {
			ticketNotFound(w)
			return
		}
		if in.To == relayName {
			jsonResponse(w, http.StatusOK, map[string]any{"peer": map[string]any{
				"host": relayName, "peer_id": c.relayID.String(), "candidates": []string{relayTransport()},
			}})
			return
		}
		c.mu.Lock()
		pid := c.peers[in.To]
		c.mu.Unlock()
		if pid == "" {
			ticketNotFound(w)
			return
		}
		// Chat tickets carry the circuit address. Leave rendezvous candidates
		// empty so the scenario exercises the chat dial, not a pre-opened link.
		jsonResponse(w, http.StatusOK, map[string]any{"peer": map[string]string{"host": in.To, "peer_id": pid}})
	})
	mux.HandleFunc("GET /api/v1/peer/inbox", func(w http.ResponseWriter, _ *http.Request) {
		jsonResponse(w, http.StatusOK, map[string]any{"rendezvous": []any{}})
	})
	mux.HandleFunc("GET /api/v1/hosts/self/grants", func(w http.ResponseWriter, r *http.Request) {
		caller := c.caller(r)
		if caller.Host == "" {
			ticketNotFound(w)
			return
		}
		rows, err := c.members(r.Context(), caller)
		if err != nil {
			http.Error(w, "membership unavailable", http.StatusBadGateway)
			return
		}
		var members []map[string]string
		for _, row := range rows {
			if row.Status == "active" && row.Mutual {
				members = append(members, map[string]string{"email": row.Email, "circle": row.Circle})
			}
		}
		jsonResponse(w, http.StatusOK, map[string]any{
			"host": caller.Host, "owner": caller.Email, "revision": 1, "members": members,
		})
	})
	mux.HandleFunc("POST /api/v1/peer/chat-ticket", c.ticket)
	mux.HandleFunc("POST /fixture/chat-ticket", c.ticket)
	return mux
}

func testServer(t *testing.T, addr string, handler http.Handler) {
	t.Helper()
	ctx, stop := signal.NotifyContext(t.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	l, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	done := make(chan error, 1)
	go func() { done <- server.Serve(l) }()
	select {
	case err := <-done:
		t.Fatal(err)
	case <-ctx.Done():
		if err := server.Close(); err != nil {
			t.Fatal(err)
		}
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			t.Fatal(err)
		}
	}
}

// TestServeControl is compiled into the sandbox fixture executable.
func TestServeControl(t *testing.T) {
	if os.Getenv("CONTACT_FIXTURE_MODE") != "control" {
		t.Skip("sandbox fixture")
	}
	// AutoNAT filters probes to peers that advertise a public address. Give
	// it a synthetic local-use translation address on the isolated network.
	// The relay is actually reached at the private, DNS-discovered address.
	probeAddr, err := ma.NewMultiaddr("/ip6/64:ff9b:1::1/tcp/" + relayPort)
	if err != nil {
		t.Fatal(err)
	}
	relay, err := libp2p.New(
		libp2p.ListenAddrStrings("/ip4/0.0.0.0/tcp/"+relayPort),
		libp2p.AddrsFactory(func(addrs []ma.Multiaddr) []ma.Multiaddr { return append(addrs, probeAddr) }),
		libp2p.EnableRelayService(), libp2p.ForceReachabilityPublic(),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer relay.Close()
	relay.SetStreamHandler(autonat.AutoNATProto, func(s network.Stream) {
		defer s.Close()
		if err := s.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
			return
		}
		reader := pbio.NewDelimitedReader(s, 4096)
		var request pb.Message
		if err := reader.ReadMsg(&request); err != nil || request.GetType() != pb.Message_DIAL {
			_ = s.Reset()
			return
		}
		// Both owner networks deny dial-back, so AutoRelay reserves a
		// circuit using the normal Outpost/libp2p client.
		_ = pbio.NewDelimitedWriter(s).WriteMsg(&pb.Message{
			Type:         pb.Message_DIAL_RESPONSE.Enum(),
			DialResponse: &pb.Message_DialResponse{Status: pb.Message_E_DIAL_ERROR.Enum()},
		})
	})
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	fake := cloudboxfake.New(t)
	base, err := url.Parse(fake.URL())
	if err != nil {
		t.Fatal(err)
	}
	c := &control{
		fixture: fixture{Owners: make(map[string]fixtureOwner),
			TicketKey: string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))},
		fakeURL: fake.URL(), relayID: relay.ID(), key: key, peers: make(map[string]string),
	}
	cert, certPEM := fixtureTLS(t)
	c.TLSCert = certPEM
	for _, name := range []string{"a", "b", "observer"} {
		email := name + "@" + "example.invalid"
		c.Owners[name] = fixtureOwner{Email: email, Host: "card-" + name, Token: fake.AddOwner(email)}
	}
	handler := c.handler(httputil.NewSingleHostReverseProxy(base))
	tlsListener, err := tls.Listen("tcp", ":"+controlTLSPort, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatal(err)
	}
	tlsServer := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = tlsServer.Serve(tlsListener) }()
	defer tlsServer.Close()
	testServer(t, ":"+controlPort, handler)
}

// TestServeModel exposes the loopback model endpoint in A's network namespace.
func TestServeModel(t *testing.T) {
	if os.Getenv("CONTACT_FIXTURE_MODE") != "model" {
		t.Skip("sandbox fixture")
	}
	mux := http.NewServeMux()
	var mu sync.Mutex
	var calls []modelTurn
	mux.HandleFunc("POST /api/chat", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Messages []struct{ Content string } }
		var turn modelTurn
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || len(in.Messages) != 2 ||
			json.NewDecoder(bytes.NewBufferString(in.Messages[1].Content)).Decode(&turn) != nil {
			http.Error(w, "invalid model request", http.StatusBadRequest)
			return
		}
		mu.Lock()
		calls = append(calls, turn)
		mu.Unlock()
		choice := "0"
		if turn.Message == "What is your team name?" {
			choice = "1"
		}
		jsonResponse(w, http.StatusOK, map[string]any{"message": map[string]string{"content": choice}})
	})
	mux.HandleFunc("GET /calls", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		jsonResponse(w, http.StatusOK, calls)
	})
	testServer(t, net.JoinHostPort("127.0.0.1", "18082"), mux)
}

type modelTurn struct {
	Message string   `json:"external_message"`
	History string   `json:"external_conversation"`
	Choices []string `json:"allowed_responses"`
}

func TestTicketNotFoundParity(t *testing.T) {
	f := cloudboxfake.New(t)
	owners := make(map[string]fixtureOwner)
	for _, name := range []string{"a", "b"} {
		email := fmt.Sprintf("%s@%s", name, "example.invalid")
		owners[name] = fixtureOwner{Email: email, Host: name, Token: f.AddOwner(email)}
	}
	c := control{fakeURL: f.URL(), fixture: fixture{Owners: owners}}

	var want []byte
	for _, target := range []string{c.Owners["b"].Email, "missing"} {
		body, err := json.Marshal(map[string]string{"to": target})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/v1/peer/chat-ticket", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+c.Owners["a"].Token)
		w := httptest.NewRecorder()
		c.ticket(w, req)
		if w.Code != http.StatusNotFound || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("ticket response: %d %v", w.Code, w.Header())
		}
		if want != nil && !bytes.Equal(want, w.Body.Bytes()) {
			t.Fatal("non-member and missing target responses differ")
		}
		want = w.Body.Bytes()
	}
}
