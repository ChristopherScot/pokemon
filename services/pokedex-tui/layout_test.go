package main

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/christopherscot/pokemon/services/pokedex/api"
)

// At 17 rows the battle board fits only with the log hidden.
var terminalSizes = []struct{ w, h int }{
	{80, 17}, {80, 20}, {80, 24}, {110, 30}, {120, 40},
}

const probeStatus = "probe status line"

// sizedTo sends the same message as a terminal resize.
func sizedTo(m model, w, h int) model {
	out, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return out.(model)
}

// press returns the model after one keystroke.
func press(m model, k string) model {
	msg := tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
	if k == "esc" {
		msg = tea.KeyPressMsg{Code: tea.KeyEscape}
	}
	out, _ := m.Update(msg)
	return out.(model)
}

// assertFits adds a status after sizing to check that the screen
// reserved a row for it.
func assertFits(t *testing.T, m model, h int) {
	t.Helper()
	m.status = probeStatus
	content := m.View().Content
	if got := lipgloss.Height(content); got > h {
		t.Errorf("%v screen draws %d rows in a %d-row terminal, so its last %d are cut off:\n%s",
			m.screen, got, h, got-h, content)
	}
	if !strings.Contains(content, probeStatus) {
		t.Errorf("%v screen does not draw the status line:\n%s", m.screen, content)
	}
}

// withTrainer supplies the client and name for lobby and battle tests.
func withTrainer(t *testing.T, m model) model {
	t.Helper()
	m.bc = testBattleState(t).client
	m.trainer = m.bc.Name
	return m
}

// fullDex fills several pages of the list.
func fullDex(t *testing.T) model {
	t.Helper()
	dex := make([]api.Pokemon, 60)
	for i := range dex {
		dex[i] = api.Pokemon{
			ID: i + 1, Name: fmt.Sprintf("mon%02d", i+1), Types: []string{"normal"},
			Moves: []api.Move{
				{Name: "tackle", Type: "normal", Power: 40}, {Name: "growl", Type: "normal"},
				{Name: "ember", Type: "fire", Power: 40}, {Name: "bite", Type: "dark", Power: 60},
				{Name: "slam", Type: "normal", Power: 80}, {Name: "rest", Type: "psychic"},
			},
		}
	}
	m, _ := withTrainer(t, testModel(t)).Update(loadedMsg(dex))
	return m.(model)
}

func TestEveryScreenFitsTheTerminal(t *testing.T) {
	waiting := make([]api.WaitingBattle, 40)
	for i := range waiting {
		waiting[i] = api.WaitingBattle{BattleId: fmt.Sprintf("b%02d", i), Trainer: "gary",
			Team: []string{"onix", "geodude", "zubat"}}
	}

	screens := map[string]func(t *testing.T) model{
		"browse": fullDex,
		"team": func(t *testing.T) model {
			m := fullDex(t)
			m.screen, m.joining = screenTeam, "b07"
			return m
		},
		"lobby_long": func(t *testing.T) model {
			m := fullDex(t)
			m.screen = screenLobby
			m.lobby = &api.WaitingList{Count: len(waiting), Waiting: waiting}
			return m
		},
		"battle": func(t *testing.T) model {
			m := withTrainer(t, testModel(t))
			m.screen, m.battle = screenBattle, battleWithLog(t, 12)
			return m
		},
	}
	for name, build := range screens {
		t.Run(name, func(t *testing.T) {
			for _, sz := range terminalSizes {
				t.Run(fmt.Sprintf("%dx%d", sz.w, sz.h), func(t *testing.T) {
					assertFits(t, sizedTo(build(t), sz.w, sz.h), sz.h)
				})
			}
		})
	}
}

// Switching between browse and team views changes the space around
// the list even when the terminal size stays the same.
func TestTheListRefitsWhenTheScreenChanges(t *testing.T) {
	for _, sz := range terminalSizes {
		t.Run(fmt.Sprintf("%dx%d", sz.w, sz.h), func(t *testing.T) {
			m := sizedTo(fullDex(t), sz.w, sz.h)

			m = press(m, "b") // browse -> lobby
			m = press(m, "n") // lobby -> team picker
			if m.screen != screenTeam {
				t.Fatalf("on %v, want the team picker", m.screen)
			}
			assertFits(t, m, sz.h)

			m = press(m, "esc") // team picker -> lobby
			m = press(m, "esc") // lobby -> browse
			if m.screen != screenBrowse {
				t.Fatalf("on %v, want browse", m.screen)
			}
			assertFits(t, m, sz.h)
		})
	}
}

// A lobby taller than the terminal shows the part with the cursor.
func TestTheLobbyKeepsTheCursorOnScreen(t *testing.T) {
	m := fullDex(t)
	m.screen = screenLobby
	m.lobby = &api.WaitingList{}
	for i := 0; i < 40; i++ {
		m.lobby.Waiting = append(m.lobby.Waiting, api.WaitingBattle{BattleId: fmt.Sprintf("b%02d", i), Trainer: "gary"})
	}
	m.lobbyIdx = 39
	m = sizedTo(m, 80, 24)

	if v := m.View().Content; !strings.Contains(v, "b39") {
		t.Errorf("the selected battle b39 is not on screen:\n%s", v)
	}
}

// A stale cursor must keep the scroll window within the shorter list.
func TestTheLobbyDrawsWithACursorPastTheEnd(t *testing.T) {
	m := fullDex(t)
	m.screen = screenLobby
	m.lobby = &api.WaitingList{}
	for i := 0; i < 40; i++ {
		m.lobby.Waiting = append(m.lobby.Waiting, api.WaitingBattle{BattleId: fmt.Sprintf("b%02d", i), Trainer: "gary"})
	}
	m.lobbyIdx = len(m.lobby.Waiting)
	m = sizedTo(m, 80, 24)

	if v := m.View().Content; !strings.Contains(v, "b39") {
		t.Errorf("the last battle b39 is not on screen:\n%s", v)
	}
}

// In a short terminal the log drops the oldest entries first.
func TestTheBattleLogUsesTheRoomItHas(t *testing.T) {
	build := func() model {
		m := withTrainer(t, testModel(t))
		m.screen, m.battle = screenBattle, battleWithLog(t, 12)
		return m
	}

	roomy := sizedTo(build(), 80, 24).View().Content
	for i := 12 - maxLogLines + 1; i <= 12; i++ {
		if want := fmt.Sprintf("turn %d happened", i); !strings.Contains(roomy, want) {
			t.Errorf("24 rows is room for the whole log, but %q is missing:\n%s", want, roomy)
		}
	}

	short := sizedTo(build(), 80, 20).View().Content
	if !strings.Contains(short, "turn 12 happened") {
		t.Errorf("a short terminal dropped the newest log entry:\n%s", short)
	}
}

// battleWithLog starts on ash's turn with two full teams and n events.
func battleWithLog(t *testing.T, n int) *battleState {
	t.Helper()
	bs := testBattleState(t)
	b := twoSided(1,
		[]api.BattlePokemon{mon("pikachu", 95, 95, false), mon("eevee", 90, 90, false), mon("mew", 100, 100, false)},
		[]api.BattlePokemon{mon("onix", 95, 95, false), mon("zubat", 80, 80, false), mon("abra", 70, 70, false)})
	for i := 0; i < n; i++ {
		b.Log = append(b.Log, api.BattleEvent{TurnNumber: i + 1, Text: fmt.Sprintf("turn %d happened", i+1)})
	}
	bs.applyBattle(b)
	return bs
}
