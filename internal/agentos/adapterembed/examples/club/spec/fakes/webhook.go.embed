//go:build ignore

// A fake team-chat incoming webhook for the club contract (C-33): it saves
// each POST body to -out and answers 200. Run it with go run.
package main

import (
	"flag"
	"io"
	"log"
	"net/http"
	"os"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:18195", "listen address")
	out := flag.String("out", ".contract-webhook.json", "where to save the last body")
	flag.Parse()
	http.HandleFunc("POST /hook", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
		_ = os.WriteFile(*out, b, 0o644)
	})
	log.Fatal(http.ListenAndServe(*addr, nil))
}
