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

// An old watch can still return after the player switches battles.
func TestAWatchOnABattleYouLeftCannotReplaceTheOneYouAreIn(t *testing.T) {
	// Misty moves next in bA. In bC, Brock moves first, so Ash
	// must start a new watch after joining.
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

	// Leave bA while the app waits for Misty.
	h.tapOn("Leave")
	if !h.frameUntil(5*time.Second, h.offered("Brock")) {
		t.Fatalf("brock's battle never appeared in the lobby; visible: %v", h.visible())
	}
	h.tapOn("Brock")
	h.frame() // The team screen appears one frame after the tap.
	h.tapOn("Join battle")
	if !h.frameUntil(5*time.Second, func() bool { return h.ui.battle != nil && h.ui.battle.ID == "bC" }) {
		t.Fatalf("joining brock's battle never put it on screen; status %q", h.ui.status)
	}

	// Release the old watch after Ash has joined Brock's battle.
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

// An idle timeout should clear an earlier error even if nobody has moved.
func TestAWatchThatRunsOutClearsAnEarlierError(t *testing.T) {
	b := testBattle("ash", "misty")
	b.Turn = api.NewOptString("misty")
	// The client retries a 503 once, so fail both attempts.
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
	// Leave time for the one-second retry delay.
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

// Leave while a watch is in flight, then deliver the opponent's move.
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

// shownBattle formats the current battle ID for test failures.
func (h *harness) shownBattle() string {
	if h.ui.battle == nil {
		return "no battle"
	}
	return fmt.Sprintf("battle %q", h.ui.battle.ID)
}
