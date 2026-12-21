package main

import (
	"cmp"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// reply is a fake pokedex's answer to one request.
type reply struct {
	status int            // 0 means 200 OK
	body   json.Marshaler // nil sends no body
}

// fakePokedex serves the battle API from routes, keyed "METHOD /path", and
// returns its URL. Each route is asked for its reply when a request arrives,
// so a test can change the answer mid-way. Any other request fails the test.
func fakePokedex(t *testing.T, routes map[string]func() reply) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route, ok := routes[r.Method+" "+r.URL.Path]
		if !ok {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		rep := route()
		status := cmp.Or(rep.status, http.StatusOK)
		if rep.body == nil {
			w.WriteHeader(status)
			return
		}
		body, err := rep.body.MarshalJSON()
		if err != nil {
			t.Errorf("encoding reply to %s %s: %v", r.Method, r.URL.Path, err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		w.Write(body) // A failed write shows up as the client's error, which the test reports.
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}
