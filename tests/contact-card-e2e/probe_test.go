package contactcard

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/libp2p/go-libp2p"
	"github.com/libp2p/go-libp2p/core/host"
	"github.com/libp2p/go-libp2p/core/network"
	"github.com/libp2p/go-libp2p/core/peer"
	ma "github.com/multiformats/go-multiaddr"
)

type probeTicket struct {
	Ticket string
	Peer   struct {
		ID    string `json:"peer_id"`
		Addrs []string
	}
}

func probeRequest(t *testing.T, ctx context.Context, path, token string, body io.Reader, dst any) {
	t.Helper()
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, fixtureBase+path, body)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("%s returned HTTP %d", path, resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(dst); err != nil {
		t.Fatal(err)
	}
}

func checkTicketStream(t *testing.T, ctx context.Context, sender host.Host, receiver peer.ID,
	ticket string, message json.RawMessage, messageID string, accept bool,
) {
	t.Helper()
	stream, err := sender.NewStream(ctx, receiver, "/dhnt/chat/1")
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Reset()
	if err := stream.SetDeadline(time.Now().Add(4 * time.Second)); err != nil {
		t.Fatal(err)
	}
	hello, err := json.Marshal(map[string]string{"ticket": ticket})
	if err != nil {
		t.Fatal(err)
	}
	frame := bytes.Join([][]byte{hello, message, {}}, []byte{'\n'})
	if _, err := stream.Write(frame); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(stream).ReadBytes('\n')
	if !accept {
		if len(line) != 0 || (!errors.Is(err, network.ErrReset) && !errors.Is(err, io.EOF)) {
			t.Fatalf("expected stream rejection, got a response or transport error: %v", err)
		}
		return
	}
	var ack struct{ Ack string }
	if err != nil || json.Unmarshal(line, &ack) != nil || ack.Ack != messageID {
		t.Fatalf("valid ticket did not receive the expected ack: %v", err)
	}
}

func TestTicketStreams(t *testing.T) {
	if os.Getenv("CONTACT_FIXTURE_MODE") != "probe" {
		t.Skip("sandbox fixture")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 18*time.Second)
	defer cancel()
	ctx = network.WithAllowLimitedConn(ctx, "contact fixture")
	sender, err := libp2p.New(libp2p.NoListenAddrs, libp2p.EnableRelay())
	if err != nil {
		t.Fatal(err)
	}
	defer sender.Close()

	var meta fixture
	probeRequest(t, ctx, "/fixture", "", nil, &meta)
	payload, err := json.Marshal(map[string]string{"to": meta.Owners["a"].Email, "probe_peer": sender.ID().String()})
	if err != nil {
		t.Fatal(err)
	}
	var target probeTicket
	probeRequest(t, ctx, "/fixture/chat-ticket", meta.Owners["b"].Token, bytes.NewReader(payload), &target)
	if len(target.Peer.Addrs) != 1 || !strings.Contains(target.Peer.Addrs[0], "/p2p-circuit/") {
		t.Fatal("fixture did not return a relay-only target")
	}
	circuit, err := ma.NewMultiaddr(target.Peer.Addrs[0])
	if err != nil {
		t.Fatal(err)
	}
	info, err := peer.AddrInfoFromP2pAddr(circuit)
	if err != nil || info.ID.String() != target.Peer.ID {
		t.Fatal("unexpected relay target identity")
	}
	if err := sender.Connect(ctx, *info); err != nil {
		t.Fatal(err)
	}
	if sender.Network().Connectedness(info.ID) != network.Limited {
		t.Fatal("stream probe did not traverse a circuit")
	}

	message, err := os.ReadFile("/state/probe-message.json")
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct{ ID string }
	if err := json.Unmarshal(message, &decoded); err != nil || decoded.ID == "" {
		t.Fatal("missing delivered fixture message")
	}
	prefix, sigText, ok := strings.Cut(target.Ticket, ".")
	claims, signature, valid := strings.Cut(sigText, ".")
	sig, err := base64.RawURLEncoding.DecodeString(signature)
	if !ok || !valid || err != nil || len(sig) == 0 {
		t.Fatal("fixture issued an invalid ticket")
	}
	sig[0] ^= 1
	forged := prefix + "." + claims + "." + base64.RawURLEncoding.EncodeToString(sig)
	checkTicketStream(t, ctx, sender, info.ID, forged, message, decoded.ID, false)
	// Re-send the same message with a fresh ticket. A must acknowledge the
	// duplicate without admitting it to the cache or invoking its sink again.
	checkTicketStream(t, ctx, sender, info.ID, target.Ticket, message, decoded.ID, true)
	checkTicketStream(t, ctx, sender, info.ID, target.Ticket, message, decoded.ID, false)
}
