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

// A watch still in flight for a battle the player left must not replace
// the battle they have moved on to, nor keep that battle from being watched.
func TestAWatchOnABattleYouLeftCannotReplaceTheOneYouAreIn(t *testing.T) {
	// bA: ash against misty, misty to move, until moveA. bC: brock's, waiting in
	// the lobby; joining it gives brock the first move, so ash has to watch it.
	left := testBattle("ash", "misty")
	left.ID, left.Version, left.Turn = "bA", 3, api.NewOptString("misty")
	moved := testBattle("ash", "misty")
	moved.ID, moved.Version = "bA", 4
	joined := testBattle("brock", "ash")
	joined.ID, joined.Version = "bC", 2
	lobby := &api.WaitingList{Count: 1, Waiting: []api.WaitingBattle{
		{BattleId: "bC", Trainer: "brock", Team: []string{"pikachu"}, CreatedAt: time.Now()},
	}}

	var aMoved, movedServed atomic.Bool
	var cWatched atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var reply interface{ MarshalJSON() ([]byte, error) }
		switch r.Method + " " + r.URL.Path {
		case "GET /battles/bA":
			reply = left
			if aMoved.Load() {
				reply = moved
				movedServed.Store(true)
			}
		case "GET /trainers/waiting":
			reply = lobby
		case "POST /battles/bC/join":
			reply = joined
		case "GET /battles/bC":
			cWatched.Add(1)
			reply = joined
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		body, err := reply.MarshalJSON()
		if err != nil {
			t.Errorf("encoding reply: %v", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(body) // A failed write shows up as the client's error, which the test reports.
	}))
	t.Cleanup(srv.Close)

	h := newHarness(t)
	t.Cleanup(func() { close(h.ui.done) })
	h.ui.useIdentity(battleclient.Identity{Name: "ash", Token: "t", API: srv.URL})
	h.ui.team = []string{"pikachu", "geodude", "staryu"}
	h.ui.apply(result{kind: resBattle, battle: left})
	h.frame()

	// Misty's turn, so bA is being watched. Leave it and join brock's battle.
	h.tapOn("Leave")
	if !h.frameUntil(5*time.Second, h.offered("Brock")) {
		t.Fatalf("brock's battle never appeared in the lobby; visible: %v", h.visible())
	}
	h.tapOn("Brock")
	h.frame() // the lobby handles the tap while drawing, so the team screen appears a frame later
	h.tapOn("Join battle")
	if !h.frameUntil(5*time.Second, func() bool { return h.ui.battle != nil && h.ui.battle.ID == "bC" }) {
		t.Fatalf("joining brock's battle never put it on screen; status %q", h.ui.status)
	}

	// Misty moves in the battle ash left; the old watch sees it and answers.
	aMoved.Store(true)
	if !h.frameUntil(5*time.Second, movedServed.Load) {
		t.Fatal("the watch on the battle ash left never asked about it again")
	}
	h.framesFor(500 * time.Millisecond)

	if id := h.ui.battle.ID; id != "bC" || h.ui.screen != screenBattle {
		t.Errorf("after leaving bA and joining bC, the screen shows %v with battle %s: a late answer about bA replaced bC", h.ui.screen, id)
	}
	if !h.frameUntil(3*time.Second, func() bool { return cWatched.Load() > 0 }) {
		t.Error("brock moves first in bC, but nothing is watching it, so ash would never see the move")
	}
}
