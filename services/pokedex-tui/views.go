package main

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/christopherscot/pokemon/services/pokedex/battleclient"
)

var (
	statusStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
	titleStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("212"))
	selStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("212")).Bold(true)
)

func (m model) lobbyView(height int) string {
	hint := "  ↑/↓ choose · enter join · n new battle · r refresh · esc back · q quit"
	if m.lastBattle != "" {
		hint = "  ↑/↓ choose · enter join · n new battle · g back to battle · r refresh · esc back · q quit"
	}
	// rows is drawn one line per entry, each ending in a newline, so
	// frame("") is exactly the rows everything but the entries takes.
	frame := func(rows string) string {
		return "\n  " + titleStyle.Render("Battle lobby") +
			dimStyle.Render(fmt.Sprintf("  ·  you are %s", m.trainer)) + "\n\n" +
			rows + "\n" + dimStyle.Render(hint)
	}

	switch {
	case m.lobby == nil:
		return frame(dimStyle.Render("  loading…\n"))
	case len(m.lobby.Waiting) == 0:
		return frame(dimStyle.Render("  nobody is waiting.\n  press n to open a battle and let someone join you.\n"))
	}
	room := 0
	if height > 0 {
		room = max(height-lineCount(frame("")), 1)
	}
	return frame(m.waitingRows(room))
}

// waitingRows draws the waiting battles, one row each. With room above
// zero it draws at most room of them, scrolled to keep the cursor on
// screen.
func (m model) waitingRows(room int) string {
	waiting := m.lobby.Waiting
	from, to := 0, len(waiting)
	if room > 0 && len(waiting) > room {
		// Clamped, so a cursor outside the list cannot take the window
		// outside it.
		cursor := min(max(m.lobbyIdx, 0), len(waiting)-1)
		from = max(cursor-room+1, 0)
		to = from + room
	}
	var sb strings.Builder
	for i := from; i < to; i++ {
		w := waiting[i]
		marker := "  "
		line := fmt.Sprintf("%-8s %-12s %s", w.BattleId, w.Trainer, strings.Join(w.Team, ", "))
		if i == m.lobbyIdx {
			marker = selStyle.Render("▸ ")
			line = selStyle.Render(line)
		}
		sb.WriteString("  " + marker + line + "\n")
	}
	return sb.String()
}

func (m model) teamView() string {
	return m.listScreen(detailStyle.Render(m.detail()))
}

func (m model) teamHeader() string {
	head := "  " + titleStyle.Render("Choose three Pokemon")
	if m.joining != "" {
		head += dimStyle.Render(fmt.Sprintf("  ·  joining %s", m.joining))
	} else {
		head += dimStyle.Render("  ·  opening a new battle")
	}

	picked := "  "
	for i := 0; i < battleclient.TeamSize; i++ {
		if i < len(m.team) {
			picked += selStyle.Render(fmt.Sprintf("%d. %-14s", i+1, m.team[i]))
			continue
		}
		picked += dimStyle.Render(fmt.Sprintf("%d. \U0001F3B2 %-13s", i+1, "random"))
	}
	return head + "\n" + picked + "\n"
}

func (m model) teamFooter() string {
	return dimStyle.Render("  enter pick · backspace undo · / filter · tab start with what you have · esc back · q quit")
}
