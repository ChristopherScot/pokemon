package main

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/christopherscot/pokemon/services/pokedex/api"
	"github.com/christopherscot/pokemon/services/pokedex/battleclient"
)

func shortCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 10*time.Second)
}

func (m model) browseKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {

	case "enter", "\r":
		it, ok := m.list.SelectedItem().(item)
		if !ok {
			return m, nil
		}
		for i, n := range m.team {
			if n == it.p.Name {
				m.team = append(m.team[:i], m.team[i+1:]...)
				return m, nil
			}
		}
		if len(m.team) < battleclient.TeamSize {
			m.team = append(m.team, it.p.Name)
		} else {
			m.status = "three is a full team — press enter on one to drop it"
		}
		return m, nil

	case "backspace":
		if n := len(m.team); n > 0 {
			m.team = m.team[:n-1]
		}
		return m, nil

	case "b":
		if m.bc == nil {
			m.status = "no trainer registered — run `pokedex-cli register <name>` first"
			return m, nil
		}
		m.screen = screenLobby
		m.status = ""
		return m, fetchLobby(m.bc)

	case "ctrl+r":
		if m.bc == nil {
			m.status = "no trainer registered — run `pokedex-cli register <name>` first"
			return m, nil
		}
		m.joining = ""
		m.status = "opening a battle…"
		return m, m.startBattle()

	case "g":
		if m.lastBattle == "" {
			m.status = "no battle to go back to"
			return m, nil
		}
		m.status = "resuming " + m.lastBattle + "…"
		return m, m.resumeBattle()
	}
	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	return m, cmd
}

func (m model) lobbyKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.screen = screenBrowse
		m.status = ""
		return m, nil
	case "r":
		return m, fetchLobby(m.bc)
	case "g":
		if m.lastBattle == "" {
			m.status = "no battle to go back to"
			return m, nil
		}
		m.status = "resuming " + m.lastBattle + "..."
		return m, m.resumeBattle()
	case "up", "k":
		if m.lobbyIdx > 0 {
			m.lobbyIdx--
		}
		return m, nil
	case "down", "j":
		if m.lobby != nil && m.lobbyIdx < len(m.lobby.Waiting)-1 {
			m.lobbyIdx++
		}
		return m, nil
	case "n":
		m.screen = screenTeam
		m.joining = ""
		m.team = nil
		m.status = ""
		return m, nil
	case "enter", "\r":
		if m.lobby == nil || len(m.lobby.Waiting) == 0 {
			return m, nil
		}
		m.screen = screenTeam
		m.joining = m.lobby.Waiting[m.lobbyIdx].BattleId
		m.team = nil
		m.status = ""
		return m, nil
	}
	return m, nil
}

func (m model) teamKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.screen = screenLobby
		m.team = nil
		m.status = ""
		return m, nil
	case "backspace":
		if n := len(m.team); n > 0 {
			m.team = m.team[:n-1]
		}
		return m, nil
	case "enter", "\r":
		if it, ok := m.list.SelectedItem().(item); ok && len(m.team) < battleclient.TeamSize {
			m.team = append(m.team, it.p.Name)
		}
		if len(m.team) == battleclient.TeamSize {
			return m, m.startBattle()
		}
		return m, nil
	case "tab":
		return m, m.startBattle()
	}
	// Pass unhandled keys to the list so the player can filter the team picker.
	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	return m, cmd
}

func (m model) battleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	bs := m.battle
	if bs == nil {
		m.screen = screenBrowse
		return m, nil
	}
	switch msg.String() {
	case "esc":
		m.screen = screenLobby
		m.battle = nil
		// Keep battle errors out of the lobby.
		m.status = ""
		return m, fetchLobby(m.bc)
	}

	// Players can leave or quit while waiting for their turn.
	if bs.battle == nil || !m.bc.MyTurn(bs.battle) {
		return m, nil
	}
	mine, theirs, ok := m.bc.SideFor(bs.battle)
	if !ok {
		return m, nil
	}

	switch msg.String() {
	case "tab":
		bs.focus = (bs.focus + 1) % 3
	case "shift+tab":
		bs.focus = (bs.focus + 2) % 3
	case "up", "k":
		switch bs.focus {
		case focusAttacker:
			bs.pickAttacker = prevPick(mine.Team, bs.pickAttacker, battleclient.CanAct)
			bs.pickMove = 0
		case focusTarget:
			bs.pickTarget = prevPick(theirs.Team, bs.pickTarget, battleclient.CanBeTargeted)
		}
	case "down", "j":
		switch bs.focus {
		case focusAttacker:
			bs.pickAttacker = nextPick(mine.Team, bs.pickAttacker, battleclient.CanAct)
			bs.pickMove = 0
		case focusTarget:
			bs.pickTarget = nextPick(theirs.Team, bs.pickTarget, battleclient.CanBeTargeted)
		}
	case "left", "h":
		if bs.pickMove > 0 {
			bs.pickMove--
		}
	case "right", "l":
		if n := len(mine.Team[bs.pickAttacker].Moves); bs.pickMove < n-1 {
			bs.pickMove++
		}
	case "enter", "\r":
		turn := battleclient.Turn{
			Attacker: bs.pickAttacker,
			Move:     bs.pickMove,
			Target:   bs.pickTarget,
		}
		if err := m.bc.CheckTurn(bs.battle, turn); err != nil {
			m.status = err.Error()
			return m, nil
		}
		return m, m.attack()
	}
	return m, nil
}

// nextPick and prevPick wrap around the team and keep the current index
// if no slot qualifies. Use CanAct for attackers and CanBeTargeted for
// targets. The API sets CanAct to false for the entire opposing team.
func nextPick(team []api.BattlePokemon, i int, selectable func(api.BattlePokemon) bool) int {
	for step := 1; step <= len(team); step++ {
		j := (i + step) % len(team)
		if selectable(team[j]) {
			return j
		}
	}
	return i
}

func prevPick(team []api.BattlePokemon, i int, selectable func(api.BattlePokemon) bool) int {
	for step := 1; step <= len(team); step++ {
		j := (i - step + len(team)*2) % len(team)
		if selectable(team[j]) {
			return j
		}
	}
	return i
}
