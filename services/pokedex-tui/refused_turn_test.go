package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/christopherscot/pokemon/services/pokedex/battleclient"
)

// refusingPokedex answers like the real pokedex does for a battle the
// caller has fallen out of step with: every turn is refused with 409
// "not your turn", and the battle itself is 404 "no such battle".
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
