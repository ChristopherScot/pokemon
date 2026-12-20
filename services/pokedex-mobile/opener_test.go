package main

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/christopherscot/pokemon/services/pokedex/api"
	"github.com/christopherscot/pokemon/services/pokedex/battleclient"
)

// The trainer who opens a battle waits on a one-sided battle until someone
// joins, then plays the first turn.
func TestTheOpenerPlaysOnceSomeoneJoins(t *testing.T) {
	// The server's shapes: a waiting battle has one side and no turn, and
	// the join adds the second side, bumps the version and gives the
	// opener the first move.
	joined := testBattle("ash", "misty")
	joined.Version = 2
	waiting := testBattle("ash", "misty")
	waiting.Status = api.BattleStatusWaiting
	waiting.Turn = api.OptString{}
	waiting.Sides = waiting.Sides[:1]

	var hasJoined atomic.Bool
	var turns atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := waiting
		if hasJoined.Load() {
			b = joined
		}
		status := http.StatusOK
		switch r.Method + " " + r.URL.Path {
		case "POST /battles":
			status = http.StatusCreated
		case "GET /battles/b1":
		case "POST /battles/b1/turn":
			turns.Add(1)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		body, err := b.MarshalJSON()
		if err != nil {
			t.Errorf("encoding battle: %v", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		w.Write(body) // A failed write shows up as the client's error, which the test reports.
	}))
	t.Cleanup(srv.Close)

	h := newHarness(t)
	t.Cleanup(func() { close(h.ui.done) })
	h.ui.useIdentity(battleclient.Identity{Name: "ash", Token: "t", API: srv.URL})
	h.ui.screen = screenTeam
	h.ui.team = []string{"pikachu", "geodude", "staryu"}
	h.frame()

	h.tapOn("Start battle")
	if !h.frameUntil(5*time.Second, func() bool { return h.ui.battle != nil }) {
		t.Fatalf("the battle never opened; status %q", h.ui.status)
	}

	if !h.ui.watching {
		t.Error("waiting for an opponent, the app is not polling, so it will never see one join")
	}
	if _, ok := h.find("Leave"); !ok {
		t.Errorf("waiting for an opponent offers no way to leave; visible: %v", h.visible())
	}
	h.shot("battle-opened")

	hasJoined.Store(true)
	// Watch polls once per battleclient.PollInterval, so the join lands within a few.
	if !h.frameUntil(5*time.Second, func() bool {
		_, ok := h.find("choose Pikachu")
		return ok
	}) {
		t.Fatalf("misty joined but the opener was never offered a move; battle version %d, visible: %v",
			h.ui.battle.Version, h.visible())
	}

	h.tapOn("choose Pikachu")
	h.tapOn("choose Thunderbolt  ·  90")
	if !h.frameUntil(5*time.Second, func() bool { return turns.Load() > 0 }) {
		t.Error("the opener picked a move but no turn reached the server")
	}
}
