package main

import (
	"fmt"
	"net/http"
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
	url := fakePokedex(t, map[string]func() reply{
		"GET /battles/bA": func() reply {
			if aMoved.Load() {
				movedServed.Store(true)
				return reply{body: moved}
			}
			return reply{body: left}
		},
		"GET /trainers/waiting": func() reply { return reply{body: lobby} },
		"POST /battles/bC/join": func() reply { return reply{body: joined} },
		"GET /battles/bC": func() reply {
			cWatched.Add(1)
			return reply{body: joined}
		},
	})

	h := newHarness(t)
	t.Cleanup(func() { close(h.ui.done) })
	h.ui.useIdentity(battleclient.Identity{Name: "ash", Token: "t", API: url})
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
		t.Errorf("after leaving bA and joining bC, the screen shows %v with battle %q: a late answer about bA replaced bC", h.ui.screen, id)
	}
	if !h.frameUntil(3*time.Second, func() bool { return cWatched.Load() > 0 }) {
		t.Error("brock moves first in bC, but nothing is watching it, so ash would never see the move")
	}
}

// A watch that runs out with nothing new still heard from the server, so an
// error from an earlier watch must not stay on screen until the opponent
// finally moves.
func TestAWatchThatRunsOutClearsAnEarlierError(t *testing.T) {
	b := testBattle("ash", "misty")
	b.Turn = api.NewOptString("misty")
	// The client retries a failed GET once after a second's pause, so the
	// server has to fail twice for the watch to see an error.
	var failures atomic.Int32
	url := fakePokedex(t, map[string]func() reply{
		"GET /battles/b1": func() reply {
			if failures.Add(1) <= 2 {
				return reply{status: http.StatusServiceUnavailable}
			}
			return reply{body: b}
		},
	})

	h := newHarness(t)
	t.Cleanup(func() { close(h.ui.done) })
	h.ui.useIdentity(battleclient.Identity{Name: "ash", Token: "t", API: url})
	// Long enough for the retry with a second to spare, short enough that
	// the next watch runs out soon.
	h.ui.watchTimeout = 2 * time.Second
	h.ui.apply(result{kind: resBattle, battle: b})

	if !h.frameUntil(5*time.Second, func() bool { return h.ui.status != "" }) {
		t.Fatal("the watch's first request failed, but the app never said so")
	}
	failure := h.ui.status
	if !h.frameUntil(5*time.Second, func() bool { return h.ui.status == "" }) {
		t.Errorf("the server answers again and the next watch ran out with nothing new, but the screen still says %q", failure)
	}
}

// Leaving a battle during the opponent's turn lets it go, so their move,
// arriving on the watch that was already running, must not pull the player
// back into it.
func TestAMoveInABattleYouLeftDoesNotPullYouBack(t *testing.T) {
	left := testBattle("ash", "misty")
	left.Version, left.Turn = 3, api.NewOptString("misty")
	moved := testBattle("ash", "misty")
	moved.Version = 4
	var mistyMoved, movedServed atomic.Bool
	url := fakePokedex(t, map[string]func() reply{
		"GET /battles/b1": func() reply {
			if mistyMoved.Load() {
				movedServed.Store(true)
				return reply{body: moved}
			}
			return reply{body: left}
		},
		"GET /trainers/waiting": func() reply {
			return reply{body: &api.WaitingList{Waiting: []api.WaitingBattle{}}}
		},
	})

	h := newHarness(t)
	t.Cleanup(func() { close(h.ui.done) })
	h.ui.useIdentity(battleclient.Identity{Name: "ash", Token: "t", API: url})
	h.ui.apply(result{kind: resBattle, battle: left})
	h.frame()
	if h.ui.watchingID != "b1" {
		t.Fatalf("on misty's turn the app is watching %q, not the battle, so there is no answer to drop", h.ui.watchingID)
	}

	h.tapOn("Leave")
	if h.ui.screen != screenLobby || h.ui.battle != nil {
		t.Fatalf("leaving went to %v with %s; want the lobby and no battle", h.ui.screen, h.shownBattle())
	}

	mistyMoved.Store(true)
	if !h.frameUntil(5*time.Second, movedServed.Load) {
		t.Fatal("the watch on the battle ash left never asked about it again")
	}
	h.framesFor(500 * time.Millisecond)

	if h.ui.screen != screenLobby || h.ui.battle != nil {
		t.Errorf("ash left the battle, but misty's move put it back: screen %v with %s", h.ui.screen, h.shownBattle())
	}
}

// shownBattle names the battle the app holds, for a failure message.
func (h *harness) shownBattle() string {
	if h.ui.battle == nil {
		return "no battle"
	}
	return fmt.Sprintf("battle %q", h.ui.battle.ID)
}
