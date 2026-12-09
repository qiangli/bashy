package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBoard(t *testing.T) {
	const next = "bashy todo --app tasks-crew list"
	for _, tc := range []struct {
		name, data string
		err        error
		status     int
		want       []string
	}{
		{"tasks", `{"result":{"items":[{"id":"r1","title":"Review <draft>","state":"doing"},{"id":"r2","title":"Get a room","state":"blocked","assignee":"Rae"}]}}`, nil,
			http.StatusOK, []string{"In progress (1)", "Blocked (1)", "Review &lt;draft&gt;", "Get a room", "Rae", next}},
		{"graph stream", `{"t":"header"}
{"t":"node","kind":"todo","attrs":{"id":"r1","title":"Review the draft","state":"doing"}}
{"t":"edge","kind":"assigned-to"}
{"t":"end"}`, nil, http.StatusOK, []string{"Review the draft", "In progress (1)"}},
		{"empty", `{"result":{"items":[]}}`, nil, http.StatusOK, []string{"To do (0)", "In progress (0)", "Blocked (0)"}},
		{"missing result", `{}`, nil, http.StatusBadGateway, []string{"Run " + next + " --json"}},
		{"read failure", "", errors.New("fixture failure"), http.StatusBadGateway, []string{"Run " + next + " --json"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			board(func(context.Context) ([]byte, error) { return []byte(tc.data), tc.err }, next).
				ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/", nil))
			if w.Code != tc.status {
				t.Fatalf("response %d, want %d: %s", w.Code, tc.status, w.Body.String())
			}
			for _, want := range tc.want {
				if !strings.Contains(w.Body.String(), want) {
					t.Errorf("response missing %q: %s", want, w.Body.String())
				}
			}
		})
	}
}
