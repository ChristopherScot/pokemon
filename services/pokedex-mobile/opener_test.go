package main

import (
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/christopherscot/pokemon/services/pokedex/api"
	"github.com/christopherscot/pokemon/services/pokedex/battleclient"
)

// openerServer models a waiting battle with one side and no turn.
// Joining adds the second side and gives the host the first move.
// After a sweep, the server returns 404 for that battle.
type openerServer struct {
	url    string
	joined atomic.Bool
	swept  atomic.Bool
	turns  atomic.Int32
	gets   atomic.Int32 // requests for b1
}

func newOpenerServer(t *testing.T) *openerServer {
	t.Helper()
	joined := testBattle("ash", "misty")
	joined.Version = 2
	waiting := testBattle("ash", "misty")
	waiting.Status = api.BattleStatusWaiting
	waiting.Turn = api.OptString{}
	waiting.Sides = waiting.Sides[:1]
	lobby := &api.WaitingList{Waiting: []api.WaitingBattle{}}

	s := &openerServer{}
	battle := func() *api.Battle {
		if s.joined.Load() {
			return joined
		}
		return waiting
	}
	s.url = fakePokedex(t, map[string]func() reply{
		"POST /battles": func() reply { return reply{status: http.StatusCreated, body: battle()} },
		"GET /battles/b1": func() reply {
			s.gets.Add(1)
			if s.swept.Load() {
				return reply{status: http.StatusNotFound, body: &api.Error{Message: "no such battle"}}
			}
			return reply{body: battle()}
		},
		"POST /battles/b1/turn": func() reply {
			s.turns.Add(1)
			return reply{body: battle()}
		},
		"GET /trainers/waiting": func() reply { return reply{body: lobby} },
	})
	return s
}

func (s *openerServer) join() { s.joined.Store(true) }

// openerHarness starts Ash on the team screen with three picks.
func openerHarness(t *testing.T, s *openerServer) *harness {
	t.Helper()
	h := newHarness(t)
	t.Cleanup(func() { close(h.ui.done) })
	h.ui.useIdentity(battleclient.Identity{Name: "ash", Token: "t", API: s.url})
	h.ui.screen = screenTeam
	h.ui.team = []string{"pikachu", "geodude", "staryu"}
	h.frame()
	return h
}

// openABattle taps Start battle and waits for the server's reply.
func openABattle(t *testing.T, h *harness) {
	t.Helper()
	h.tapOn("Start battle")
	if !h.frameUntil(5*time.Second, func() bool { return h.ui.battle != nil }) {
		t.Fatalf("the battle never opened; status %q", h.ui.status)
	}
}

// offered gives frameUntil a condition to check for a visible control.
func (h *harness) offered(desc string) func() bool {
	return func() bool {
		_, ok := h.find(desc)
		return ok
	}
}

func TestTheOpenerPlaysOnceSomeoneJoins(t *testing.T) {
	s := newOpenerServer(t)
	h := openerHarness(t, s)
	openABattle(t, h)

	if h.ui.watchingID != "b1" {
		t.Error("waiting for an opponent, the app is not polling, so it will never see one join")
	}
	if _, ok := h.find("Back to lobby"); !ok {
		t.Errorf("waiting for an opponent offers no way back to the lobby; visible: %v", h.visible())
	}
	h.shot("battle-opened")

	s.join()
	// Allow time for several polls after the join.
	if !h.frameUntil(5*time.Second, h.offered("choose Pikachu")) {
		t.Fatalf("misty joined but the opener was never offered a move; battle version %d, visible: %v",
			h.ui.battle.Version, h.visible())
	}

	h.tapOn("choose Pikachu")
	h.tapOn("choose Thunderbolt  ·  90")
	if !h.frameUntil(5*time.Second, func() bool { return s.turns.Load() > 0 }) {
		t.Error("the opener picked a move but no turn reached the server")
	}
}

// The server keeps a waiting battle open. The Battle tab must still
// take the host back to it after a visit to the lobby.
func TestGoingBackToTheLobbyKeepsAWaitingBattle(t *testing.T) {
	for _, tc := range []struct {
		name  string
		leave func(h *harness)
	}{
		{"button", func(h *harness) { h.tapOn("Back to lobby") }},
		{"back_key", func(h *harness) {
			// Allow for a confirmation prompt.
			for i := 0; i < 2 && h.ui.screen == screenBattle; i++ {
				h.ui.handleBack(h.gtx())
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newOpenerServer(t)
			h := openerHarness(t, s)
			openABattle(t, h)

			tc.leave(h)
			h.frame()
			if h.ui.screen != screenLobby {
				t.Fatalf("leaving went to %v, want the lobby", h.ui.screen)
			}
			if h.ui.battle == nil {
				t.Fatal("the app forgot a battle the server still holds open: the opener can neither go back to it nor open another")
			}

			h.tapOn("Battle")
			if h.ui.screen != screenBattle {
				t.Fatalf("the Battle tab did not lead back to the waiting battle; screen is %v", h.ui.screen)
			}
			s.join()
			if !h.frameUntil(5*time.Second, h.offered("choose Pikachu")) {
				t.Errorf("after coming back, the opener never saw the join; visible: %v", h.visible())
			}
		})
	}
}

// Wait on the Team tab across several timeouts before the opponent joins.
func TestAJoinWhileYouAreOnAnotherTabTakesYouToTheBattle(t *testing.T) {
	const watchTimeout = 200 * time.Millisecond
	s := newOpenerServer(t)
	h := openerHarness(t, s)
	h.ui.watchTimeout = watchTimeout
	openABattle(t, h)

	h.tapOn("Back to lobby")
	h.frame()
	h.tapOn("Team")
	if h.ui.screen != screenTeam {
		t.Fatalf("the Team tab went to %v", h.ui.screen)
	}
	h.framesFor(5 * watchTimeout)
	if h.ui.screen != screenTeam {
		t.Fatalf("nobody has joined, yet the app left the Team tab for %v", h.ui.screen)
	}

	s.join()
	if !h.frameUntil(5*time.Second, func() bool { return h.ui.screen == screenBattle }) {
		t.Fatalf("misty joined while ash was on the Team tab, but the app never took ash to the battle; holding %s, watching %q",
			h.shownBattle(), h.ui.watchingID)
	}
	if !h.frameUntil(time.Second, h.offered("choose Pikachu")) {
		t.Errorf("back on the battle, ash is not offered the first move; visible: %v", h.visible())
	}
}

// The server can remove a waiting battle after 24 hours. A fast 404
// must still leave a poll interval between requests.
func TestAWatchOnASweptBattleAsksAtMostOnceASecond(t *testing.T) {
	const wait = 3 * time.Second
	s := newOpenerServer(t)
	h := openerHarness(t, s)
	openABattle(t, h)
	h.tapOn("Back to lobby")

	s.swept.Store(true)
	before := s.gets.Load()
	h.framesFor(wait)
	asked := s.gets.Load() - before

	if limit := int32(wait/battleclient.PollInterval) + 1; asked > limit {
		t.Errorf("the server no longer has b1, yet the app asked about it %d times in %v from the lobby; want at most %d, one a second",
			asked, wait, limit)
	}
}
