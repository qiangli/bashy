package main

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"

	kit "github.com/qiangli/bashy/examples/desk/kit"
)

// server is one drop: a directory, the capability token in its URL and the
// upload cap.
type server struct {
	dir   string
	token string
	max   int64 // bytes per upload request
	guard limiter
}

// handler serves every route under /t/TOKEN/. Any path without the right
// code is a plain 404, so the server reveals nothing to a guesser, and an
// address that sends too many wrong codes is locked out for a while.
func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /t/{tok}/{$}", s.page)
	mux.HandleFunc("GET /t/{tok}/api/files", s.files)
	mux.HandleFunc("POST /t/{tok}/api/upload", s.upload)
	mux.HandleFunc("GET /t/{tok}/f/{name}", s.download)
	return kit.WithSecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := clientIP(r)
		if s.guard.locked(ip) {
			kit.Fail(w, http.StatusTooManyRequests, fmt.Sprintf(
				"too many wrong codes from %s; wait %d minutes, or restart the receiver for a new code", ip, int(lockFor.Minutes())))
			return
		}
		rest, ok := strings.CutPrefix(r.URL.Path, "/t/")
		tok, _, _ := strings.Cut(rest, "/")
		if !ok || !sameCode(tok, s.token) {
			s.guard.fail(ip)
			http.NotFound(w, r)
			return
		}
		if rest == tok { // "/t/TOKEN" without the slash: relative links need it
			http.Redirect(w, r, r.URL.Path+"/", http.StatusFound)
			return
		}
		mux.ServeHTTP(w, r)
	}))
}

func (s *server) page(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	io.WriteString(w, pageHTML)
}

func (s *server) files(w http.ResponseWriter, r *http.Request) {
	items, err := list(s.dir)
	if err != nil {
		kit.Fail(w, http.StatusInternalServerError, "cannot read the drop directory "+s.dir+": "+err.Error()+"; check it exists and is readable, then restart `drop serve --dir DIR`")
		return
	}
	kit.WriteJSON(w, kit.Envelope("drop", map[string]any{"items": items, "max_bytes": s.max}))
}

func (s *server) upload(w http.ResponseWriter, r *http.Request) {
	if !kit.GuardPOST(w, r, "drop") {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, s.max)
	mr, err := r.MultipartReader()
	if err != nil {
		kit.Fail(w, http.StatusBadRequest, "send the files as multipart/form-data (the page, or `drop send URL FILE`)")
		return
	}
	saved := []string{}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			s.uploadFailed(w, err, saved)
			return
		}
		if part.FileName() == "" {
			part.Close()
			continue
		}
		name, err := cleanName(part.FileName())
		if err != nil {
			part.Close()
			kit.Fail(w, http.StatusBadRequest, fmt.Sprintf("file name %q refused: %v; rename the file and send it again", part.FileName(), err))
			return
		}
		got, err := save(s.dir, name, part)
		part.Close()
		if err != nil {
			s.uploadFailed(w, err, saved)
			return
		}
		saved = append(saved, got)
	}
	if len(saved) == 0 {
		kit.Fail(w, http.StatusBadRequest, "no file in the upload; choose at least one file")
		return
	}
	kit.WriteJSON(w, kit.Envelope("drop", map[string]any{"saved": saved}))
}

func (s *server) uploadFailed(w http.ResponseWriter, err error, saved []string) {
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		w.Header().Set("Connection", "close")
		kit.Fail(w, http.StatusRequestEntityTooLarge, fmt.Sprintf(
			"upload is over the %d MB limit (saved before the limit: %v); send fewer files at once, or restart the receiver with `drop serve --max-mb N`",
			s.max>>20, saved))
		return
	}
	kit.Fail(w, http.StatusInternalServerError, fmt.Sprintf("upload stopped: %v (saved: %v); check free space in %s and send it again", err, saved, s.dir))
}

func (s *server) download(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	f, info, err := open(s.dir, name)
	if err != nil {
		kit.Fail(w, http.StatusNotFound, fmt.Sprintf("no file %q in the drop; `drop list URL` shows what is there", name))
		return
	}
	defer f.Close()
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeContent(w, r, name, info.ModTime(), f)
}

