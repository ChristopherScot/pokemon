package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/christopherscot/pokemon/services/pokedex/api"
)

// A turn before the opponent joins should explain that the invitation
// is still open.
func TestATurnBeforeAnyoneJoinsSaysTheBattleIsWaiting(t *testing.T) {
	h := newHandler(t)

	w := post(t, h, "/trainers", `{"name":"ash"}`, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("registering: status %d; body %s", w.Code, w.Body)
	}
	var trainer api.Trainer
	if err := trainer.UnmarshalJSON(w.Body.Bytes()); err != nil {
		t.Fatal(err)
	}
	token := http.Header{"X-Trainer-Token": {trainer.Token}}

	w = post(t, h, "/battles", `{}`, token)
	if w.Code != http.StatusCreated {
		t.Fatalf("opening a battle: status %d; body %s", w.Code, w.Body)
	}
	var opened api.Battle
	if err := opened.UnmarshalJSON(w.Body.Bytes()); err != nil {
		t.Fatal(err)
	}

	w = post(t, h, "/battles/"+opened.ID+"/turn", `{"attacker":0,"move":0,"target":0}`, token)
	if w.Code != http.StatusConflict {
		t.Fatalf("a turn while waiting: status %d, want %d; body %s",
			w.Code, http.StatusConflict, w.Body)
	}
	msg, err := errorMessage(w.Body.Bytes())
	if err != nil {
		t.Fatalf("a turn while waiting: %v", err)
	}
	// The old response had the correct 409 but said "not waiting".
	if strings.Contains(msg, "not waiting") || !strings.Contains(msg, "waiting for an opponent") {
		t.Errorf("a turn while waiting is refused with %q, which does not say the battle is waiting for an opponent", msg)
	}
}
