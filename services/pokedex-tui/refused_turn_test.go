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

// The second press loses the turn race. Polls return version 2 until
// garyMoves advances the battle to version 3.
func doublePressPokedex(t *testing.T) (srv *httptest.Server, garyMoves func()) {
	t.Helper()
	var mu sync.Mutex
	turns, moved := 0, false
	writeBattle := func(w http.ResponseWriter, version int, turn string) {
		b := battleAt(version)
		b.Turn = api.NewOptString(turn)
		body, err := b.MarshalJSON()
		if err != nil {
			t.Errorf("encoding the battle: %v", err)
		}
		w.Write(body)
	}
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
			mu.Lock()
			hasMoved := moved
			mu.Unlock()
			if hasMoved {
				writeBattle(w, 3, "ash")
				return
			}
			writeBattle(w, 2, "gary")
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() {
		mu.Lock()
		moved = true
		mu.Unlock()
	}
}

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

func poll(t *testing.T, m model) model {
	t.Helper()
	b, err := m.bc.Get(t.Context(), "abc")
	if err != nil {
		t.Fatalf("polling the battle: %v", err)
	}
	return deliver(m, battleMsg{polled: true, id: "abc", battle: b})
}

func TestARefusalGoesOnceTheBattleMovesOn(t *testing.T) {
	srv, garyMoves := doublePressPokedex(t)
	m := inBattleAgainst(t, srv)

	// Both presses land before either reply, so both turns go out.
	m, first := pressEnter(t, m)
	m, second := pressEnter(t, m)
	m = deliver(m, first())
	m = deliver(m, second())
	if !strings.Contains(m.status, "not your turn") {
		t.Fatalf("the refusal was not shown; status %q", m.status)
	}

	m = poll(t, m)
	if !strings.Contains(m.status, "not your turn") {
		t.Fatalf("a poll with nothing new cleared the refusal while it is still gary's turn; status %q", m.status)
	}

	garyMoves()
	m = poll(t, m)
	if !m.bc.MyTurn(m.battle.battle) {
		t.Fatal("the poll should have put the battle back on ash's turn")
	}
	if v := m.View().Content; strings.Contains(v, "not your turn") {
		t.Errorf("it is ash's turn again, but the screen still says %q:\n%s", "not your turn", v)
	}
}

func takeRefusedTurn(t *testing.T, m model) model {
	t.Helper()
	m, cmd := pressEnter(t, m)
	reply := cmd()
	if br, ok := reply.(battleMsg); !ok || br.err == nil {
		t.Fatalf("the server was meant to refuse the turn, got %#v", reply)
	}
	return deliver(m, reply)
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
