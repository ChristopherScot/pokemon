package main

import (
	"encoding/json"
	"net/http"
	"testing"
)

// A name that is all whitespace passes the spec's minLength but is
// blank once trimmed. That is a bad request: the spec's 409 means the
// name is taken, which would send a client off to pick another name
// when the problem is that it sent none.
func TestABlankTrainerNameIsABadRequest(t *testing.T) {
	h := newHandler(t)
	for _, name := range []string{"   ", "\t", "\u00a0"} {
		body, err := json.Marshal(map[string]string{"name": name})
		if err != nil {
			t.Fatal(err)
		}
		w := post(t, h, "/trainers", string(body), nil)
		if w.Code != http.StatusBadRequest {
			t.Errorf("registering %q: status %d, want %d; body %s",
				name, w.Code, http.StatusBadRequest, w.Body)
			continue
		}
		if errorMessage(t, w) == "" {
			t.Errorf("registering %q: the 400 says nothing", name)
		}
	}
}

func TestATakenTrainerNameIsStillAConflict(t *testing.T) {
	h := newHandler(t)
	if w := post(t, h, "/trainers", `{"name":"ash"}`, nil); w.Code != http.StatusCreated {
		t.Fatalf("first registration: status %d; body %s", w.Code, w.Body)
	}
	w := post(t, h, "/trainers", `{"name":"ash"}`, nil)
	if w.Code != http.StatusConflict {
		t.Errorf("second registration: status %d, want %d; body %s",
			w.Code, http.StatusConflict, w.Body)
	}
}
