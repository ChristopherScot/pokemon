package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/christopherscot/pokemon/services/pokedex/battleclient"
)

// Whitespace passes minLength. A name that trims to an empty string
// should return 400. A taken name returns 409.
func TestABlankTrainerNameIsABadRequest(t *testing.T) {
	h := newHandler(t)
	for _, tc := range []struct{ desc, name string }{
		{desc: "spaces", name: "   "},
		{desc: "tab", name: "\t"},
		{desc: "no-break-space", name: "\u00a0"},
	} {
		t.Run(tc.desc, func(t *testing.T) {
			body, err := json.Marshal(map[string]string{"name": tc.name})
			if err != nil {
				t.Fatal(err)
			}
			w := post(t, h, "/trainers", string(body), nil)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("registering %q: status %d, want %d; body %s",
					tc.name, w.Code, http.StatusBadRequest, w.Body)
			}
			msg, err := errorMessage(w.Body.Bytes())
			if err != nil {
				t.Fatalf("registering %q: %v", tc.name, err)
			}
			if msg == "" {
				t.Errorf("registering %q: the 400 says nothing", tc.name)
			}
		})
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

// The generated client delivers the blank-name 400 as a default error.
// Register should return the server's message to the player unchanged.
func TestABlankNameReachesAGoClientAsTheServersMessage(t *testing.T) {
	// Protect the user's trainer.json if registration succeeds by mistake.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)

	h := newHandler(t)
	srv := httptest.NewServer(h)
	defer srv.Close()

	want, err := errorMessage(post(t, h, "/trainers", `{"name":"   "}`, nil).Body.Bytes())
	if err != nil {
		t.Fatalf("registering a blank name over HTTP: %v", err)
	}

	_, err = battleclient.Register(t.Context(), srv.URL, "   ", "pokedex-test")
	if err == nil {
		t.Fatal("registering a blank name succeeded")
	}
	if err.Error() != want {
		t.Errorf("Register reported %q, want the server's message %q", err, want)
	}
}
