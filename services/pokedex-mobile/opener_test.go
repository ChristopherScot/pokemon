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

// openerServer is a pokedex holding battle b1, which ash opens. It answers
// with the server's own shapes: waiting has one side and no turn, and the
// join adds the second side, bumps the version and gives the opener the
// first move.
type openerServer struct {
	url    string
	joined atomic.Bool
	turns  atomic.Int32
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
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var reply interface{ MarshalJSON() ([]byte, error) }
		b := waiting
		if s.joined.Load() {
			b = joined
		}
		status := http.StatusOK
		switch r.Method + " " + r.URL.Path {
		case "POST /battles":
			reply, status = b, http.StatusCreated
		case "GET /battles/b1":
			reply = b
		case "POST /battles/b1/turn":
			s.turns.Add(1)
			reply = b
		case "GET /trainers/waiting":
			reply = lobby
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
		w.WriteHeader(status)
		w.Write(body) // A failed write shows up as the client's error, which the test reports.
	}))
	t.Cleanup(srv.Close)
	s.url = srv.URL
	return s
}

func (s *openerServer) join() { s.joined.Store(true) }

// openABattle signs ash in against s and taps Start battle, returning once the battle is on screen.
func openABattle(t *testing.T, s *openerServer) *harness {
	t.Helper()
	h := newHarness(t)
	t.Cleanup(func() { close(h.ui.done) })
	h.ui.useIdentity(battleclient.Identity{Name: "ash", Token: "t", API: s.url})
	h.ui.screen = screenTeam
	h.ui.team = []string{"pikachu", "geodude", "staryu"}
	h.frame()

	h.tapOn("Start battle")
	if !h.frameUntil(5*time.Second, func() bool { return h.ui.battle != nil }) {
		t.Fatalf("the battle never opened; status %q", h.ui.status)
	}
	return h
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
	h := openABattle(t, s)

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
		{"back key", func(h *harness) {
			// Up to two presses, so a screen that asks for confirmation first still gets left.
			for i := 0; i < 2 && h.ui.screen == screenBattle; i++ {
				h.ui.handleBack(h.gtx())
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newOpenerServer(t)
			h := openABattle(t, s)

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
