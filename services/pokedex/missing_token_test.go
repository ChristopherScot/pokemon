package main

import (
	"net/http"
	"testing"
)

// A missing trainer token gets the same answer as an unknown one, the
// spec's 401, so a client has one signal to register on. The generated
// router checks the required header before any handler runs, so only a
// request through the whole stack reaches the code that answers it.
func TestAMissingTrainerTokenIsUnauthorized(t *testing.T) {
	h := newHandler(t)
	for _, req := range []struct{ path, body string }{
		{"/battles", `{}`},
		{"/battles/nope/join", `{}`},
		{"/battles/nope/turn", `{"attacker":0,"move":0,"target":0}`},
	} {
		w := post(t, h, req.path, req.body, nil)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("POST %s without a token: status %d, want %d; body %s",
				req.path, w.Code, http.StatusUnauthorized, w.Body)
			continue
		}
		if errorMessage(t, w) == "" {
			t.Errorf("POST %s without a token: the 401 says nothing", req.path)
		}
	}
}
