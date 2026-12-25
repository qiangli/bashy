package main

import (
	"net/http"
	"testing"
)

func TestSignInOnlyForTheConsole(t *testing.T) {
	const header = "x-table-test"
	for name, tc := range map[string]struct {
		in   map[string]string
		want string
	}{
		"console":                {map[string]string{"X-Bashy-Principal": "device:one"}, tableUser},
		"nobody named":           {nil, ""},
		"header sent by caller":  {map[string]string{header: "someone@example.com"}, ""},
		"API key":                {map[string]string{"X-Bashy-Principal": "device:one", "Authorization": "Bearer k"}, ""},
		"both, caller overruled": {map[string]string{"X-Bashy-Principal": "device:one", header: "someone@example.com"}, tableUser},
	} {
		r, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1/", nil)
		for k, v := range tc.in {
			r.Header.Set(k, v)
		}
		signIn(r, header)
		if got := r.Header.Get(header); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}
