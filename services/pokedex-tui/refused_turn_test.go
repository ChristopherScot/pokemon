package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/christopherscot/pokemon/services/pokedex/api"
	"github.com/christopherscot/pokemon/services/pokedex/battleclient"
)

// refusingPokedex refuses every turn with 409 "not your turn" and
// answers every battle GET with 404 "no such battle", the bodies the
// real pokedex sends for those. No real battle gives both answers at
// once; each test uses one of them.
func refusingPokedex(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/battles/abc/turn":
			w.WriteHeader(http.StatusConflict)
			io.WriteString(w, `{"message":"not your turn"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/battles/abc":
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"message":"no such battle"}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// inBattleAgainst is a model on its turn in battle "abc", talking to
// srv through a real battleclient.
func inBattleAgainst(t *testing.T, srv *httptest.Server) model {
	t.Helper()
	bc, err := battleclient.New(battleclient.Identity{Name: "ash", Token: "tok", API: srv.URL}, "pokedex-tui")
	if err != nil {
		t.Fatal(err)
	}
	bs := &battleState{client: bc, id: "abc", shown: map[slot]int{}}
	bs.applyBattle(battleAt(1))
	return model{screen: screenBattle, battle: bs, bc: bc}
}

// doublePressPokedex answers a double press of enter and then the
// opponent's move, in the order the real pokedex does: the first turn
// is accepted (version 2, gary's turn), every later turn is refused
// with 409 "not your turn", and polls see gary's move (version 3, back
// on ash's turn).
func doublePressPokedex(t *testing.T) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	turns := 0
	writeBattle := func(w http.ResponseWriter, version int, turn string) {
		b := battleAt(version)
		b.Turn = api.NewOptString(turn)
		body, err := b.MarshalJSON()
		if err != nil {
			t.Errorf("encoding the battle: %v", err)
		}
		w.Write(body)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/battles/abc/turn":
			mu.Lock()
			turns++
			first := turns == 1
			mu.Unlock()
			if first {
				writeBattle(w, 2, "gary")
				return
			}
			w.WriteHeader(http.StatusConflict)
			io.WriteString(w, `{"message":"not your turn"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/battles/abc":
			writeBattle(w, 3, "ash")
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// pressEnter hands Update an enter and returns the turn it sends.
func pressEnter(t *testing.T, m model) (model, tea.Cmd) {
	t.Helper()
	out, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatalf("enter sent no turn; status %q", out.(model).status)
	}
	return out.(model), cmd
}

func deliver(m model, msg tea.Msg) model {
	out, _ := m.Update(msg)
	return out.(model)
}

// A refusal describes the battle as it was when the turn went out, so
// it must not outlast the battle moving on.
func TestARefusalGoesOnceTheBattleMovesOn(t *testing.T) {
	m := inBattleAgainst(t, doublePressPokedex(t))

	// Both presses land before either reply, so both turns go out.
	m, first := pressEnter(t, m)
	m, second := pressEnter(t, m)
	m = deliver(m, first())  // accepted: gary's turn
	m = deliver(m, second()) // refused
	if !strings.Contains(m.status, "not your turn") {
		t.Fatalf("the refusal was not shown; status %q", m.status)
	}

	b, err := m.bc.Get(t.Context(), "abc") // gary has moved
	if err != nil {
		t.Fatalf("polling the battle: %v", err)
	}
	m = deliver(m, battleMsg{polled: true, id: "abc", battle: b})

	if !m.bc.MyTurn(m.battle.battle) {
		t.Fatal("the poll should have put the battle back on ash's turn")
	}
	if v := m.View().Content; strings.Contains(v, "not your turn") {
		t.Errorf("it is ash's turn again, but the screen still says %q:\n%s", "not your turn", v)
	}
}

// takeRefusedTurn presses enter, sends the turn it produces, and hands
// the server's reply back to Update, the way the program would.
func takeRefusedTurn(t *testing.T, m model) model {
	t.Helper()
	out, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatalf("enter sent no turn; status %q", out.(model).status)
	}
	reply := cmd()
	if br, ok := reply.(battleMsg); !ok || br.err == nil {
		t.Fatalf("the server was meant to refuse the turn, got %#v", reply)
	}
	out, _ = out.(model).Update(reply)
	return out.(model)
}

func TestARefusedTurnShowsTheServersReason(t *testing.T) {
	m := takeRefusedTurn(t, inBattleAgainst(t, refusingPokedex(t)))

	if v := m.View().Content; !strings.Contains(v, "not your turn") {
		t.Errorf("the server refused the turn with %q, but the screen does not say so:\n%s",
			"not your turn", v)
	}
}

func TestRefusedTurnsDoNotEndTheBattle(t *testing.T) {
	m := inBattleAgainst(t, refusingPokedex(t))
	for i := 0; i < 2*maxPollMisses; i++ {
		m = takeRefusedTurn(t, m)
	}

	if m.battle == nil || m.screen != screenBattle {
		t.Fatalf("%d refused turns took the player out of a battle the server still answers for "+
			"(screen %v, status %q)", 2*maxPollMisses, m.screen, m.status)
	}
	if m.battle.misses != 0 {
		t.Errorf("misses = %d after refused turns, want 0: the server answered every one",
			m.battle.misses)
	}
}

// The player is told the reason the battle could not be reached, not
// a guess at it.
func TestLosingABattleSaysWhatWentWrong(t *testing.T) {
	m := inBattleAgainst(t, refusingPokedex(t))

	poll, ok := pollBattle(m.bc, "abc")().(battleMsg)
	if !ok || poll.err == nil {
		t.Fatalf("the poll was meant to fail, got %#v", poll)
	}
	var out tea.Model = m
	for i := 0; i < maxPollMisses; i++ {
		out, _ = out.(model).Update(poll)
	}
	got := out.(model)

	if got.battle != nil {
		t.Fatalf("after %d failed polls the battle is still open", maxPollMisses)
	}
	if !strings.Contains(got.status, poll.err.Error()) {
		t.Errorf("the polls failed with %q, but the player was told %q", poll.err, got.status)
	}
}
