package membernotify

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"time"
)

func serveStatus(ctx context.Context, output io.Writer, load func() (status, error)) error {
	listener, err := net.Listen("tcp4", "localhost:0")
	if err != nil {
		return err
	}
	defer listener.Close()
	var token [32]byte
	if _, err := rand.Read(token[:]); err != nil {
		return err
	}
	host, path := listener.Addr().String(), "/"+hex.EncodeToString(token[:])
	server := &http.Server{
		Handler:           statusHandler(host, path, load),
		ReadHeaderTimeout: 5 * time.Second,
		WriteTimeout:      10 * time.Second,
	}
	if _, err := fmt.Fprintf(output, "http://%s%s\n", host, path); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			server.Close()
		case <-done:
		}
	}()
	if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func statusHandler(host, path string, load func() (status, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || r.URL.Path != path {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'; default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'")
		current, err := load()
		if err != nil {
			http.Error(w, "Could not load notification status", http.StatusServiceUnavailable)
			return
		}
		page, err := statusCard(current).HTML()
		if err != nil {
			http.Error(w, "Could not render notification status", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, strings.Replace(page, "</head>", `<meta http-equiv="refresh" content="5"></head>`, 1))
	})
}
