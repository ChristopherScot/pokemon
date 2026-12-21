package main

import (
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/christopherscot/pokemon/services/pokedex/api"
	"github.com/christopherscot/pokemon/services/pokedex/battleclient"
)

// openerServer is a pokedex holding battle b1, which ash opens. It answers
// with the server's own shapes: waiting has one side and no turn, and the
// join adds the second side, bumps the version and gives the opener the
// first move. Once swept, b1 is gone, as a battle nobody joins is after a day.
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

// openerHarness signs ash in against s, on the team screen with a team picked.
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

// openABattle taps Start battle, returning once the battle is on screen.
func openABattle(t *testing.T, h *harness) {
	t.Helper()
	h.tapOn("Start battle")
	if !h.frameUntil(5*time.Second, func() bool { return h.ui.battle != nil }) {
		t.Fatalf("the battle never opened; status %q", h.ui.status)
	}
}

// offered reports whether a control described desc is on screen, for frameUntil.
func (h *harness) offered(desc string) func() bool {
	return func() bool {
		_, ok := h.find(desc)
		return ok
	}
}

// The trainer who opens a battle waits on a one-sided battle until someone
// joins, then plays the first turn.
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
	// Watch polls once per battleclient.PollInterval, so the join lands within a few.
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

// Going back to the lobby from a battle nobody has joined keeps it. The
// server holds it open either way, allows one per trainer, and has no way
// to withdraw it, so the app is the opener's only way back to it.
func TestGoingBackToTheLobbyKeepsAWaitingBattle(t *testing.T) {
	for _, tc := range []struct {
		name  string
		leave func(h *harness)
	}{
		{"button", func(h *harness) { h.tapOn("Back to lobby") }},
		{"back_key", func(h *harness) {
			// Up to two presses, so a screen that asks for confirmation first still gets left.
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

// A battle nobody has joined is kept when the opener goes back to the lobby,
// so it stays watched from whichever tab they are on, however long the wait,
// and the join takes them to it to play the first move.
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
	// Outlast the watch started on the battle screen, as a long wait would.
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

// A battle nobody joined is swept by the server after a day, and the app,
// which keeps it, then gets an error at once on every watch. A failing watch
// still asks no more than a healthy one, once a second, on whatever screen
// the opener is.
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
