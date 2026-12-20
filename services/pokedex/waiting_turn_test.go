package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/christopherscot/pokemon/services/pokedex/api"
)

// A turn on a battle nobody has joined is a 409, and the message a
// player reads has to say why: the battle is still waiting for an
// opponent. Saying the opposite sends them looking for a bug that is
// not there.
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
	// Wording on purpose: the message is the API's behaviour here, and
	// it was the bug - the status was already 409.
	if strings.Contains(msg, "not waiting") || !strings.Contains(msg, "waiting for an opponent") {
		t.Errorf("a turn while waiting is refused with %q, which does not say the battle is waiting for an opponent", msg)
	}
}
