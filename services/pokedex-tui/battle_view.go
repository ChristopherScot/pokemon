package main

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/christopherscot/pokemon/services/pokedex/api"
	"github.com/christopherscot/pokemon/services/pokedex/battleclient"
	"github.com/christopherscot/pokemon/services/pokedex/battletext"
)

var (
	// Stat changes read as a buff; a condition reads as a warning.
	stageStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("117"))
	disabledStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("240")).Strikethrough(true)
	condStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("214")).Italic(true)

	nameCol = lipgloss.NewStyle().Width(24)
	hpCol   = lipgloss.NewStyle().Width(9)

	hpGood     = lipgloss.NewStyle().Foreground(lipgloss.Color("78"))
	hpWarn     = lipgloss.NewStyle().Foreground(lipgloss.Color("220"))
	hpDanger   = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
	faintStyle = lipgloss.NewStyle().Faint(true).Strikethrough(true)
	pickStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("212")).Bold(true)
	dimStyle   = lipgloss.NewStyle().Faint(true)
	bannerYou  = lipgloss.NewStyle().Foreground(lipgloss.Color("78")).Bold(true)
	bannerThem = lipgloss.NewStyle().Foreground(lipgloss.Color("203")).Bold(true)
	superStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("220")).Bold(true)
	weakStyle  = lipgloss.NewStyle().Faint(true)
)

// impactStyle colours a hit by what the event WAS, not by re-reading
// the effectiveness float. battletext.Classify is the one place that
// decides, and it ranks fainting above effectiveness - so a killing
// blow is styled as a faint rather than as super-effective, matching
// the skull EventIcon already puts on the same row.
func impactStyle(kind battletext.EventKind) lipgloss.Style {
	switch kind {
	case battletext.EventFainted:
		return lipgloss.NewStyle().Foreground(lipgloss.Color("196")).Bold(true)
	case battletext.EventSuperEffective:
		return lipgloss.NewStyle().Foreground(lipgloss.Color("220")).Bold(true)
	case battletext.EventNoEffect:
		return dimStyle
	case battletext.EventResisted:
		return lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	default:
		return lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
	}
}

func hpStyleFor(hp, max int) lipgloss.Style {
	if max <= 0 {
		return dimStyle
	}
	switch frac := float64(hp) / float64(max); {
	case frac <= 0.2:
		return hpDanger
	case frac <= 0.5:
		return hpWarn
	default:
		return hpGood
	}
}

func hpBar(shown, max, width int) string {
	if max <= 0 {
		return strings.Repeat("░", width)
	}
	filled := shown * width / max
	if filled < 0 {
		filled = 0
	}
	if filled > width {
		filled = width
	}
	if shown > 0 && filled == 0 {
		// Alive should never look empty.
		filled = 1
	}
	return hpStyleFor(shown, max).Render(strings.Repeat("█", filled)) +
		dimStyle.Render(strings.Repeat("░", width-filled))
}

func (bs *battleState) monLine(si, pi int, p api.BattlePokemon, selected bool) string {
	k := slot{si, pi}
	shown := bs.shown[k]

	name := "  " + p.Name
	if selected {
		name = "▸ " + p.Name
	}
	nameStyle := nameCol
	switch {
	case p.Fainted:
		nameStyle = nameCol.Faint(true).Strikethrough(true)
	case selected:
		nameStyle = nameCol.Foreground(lipgloss.Color("212")).Bold(true)
	}
	name = nameStyle.Render(name)

	badges := make([]string, 0, len(p.Types))
	for _, t := range p.Types {
		badges = append(badges, typeBadge(t))
	}

	bar := hpBar(shown, p.MaxHp, 14)

	lead := ""
	if im, ok := bs.impacts[k]; ok {
		if im.life%4 < 2 {
			lead = " "
		}
		bar = impactStyle(im.kind).Render(strings.Repeat("━", 14))
	}

	line := lead + fmt.Sprintf("%s %s %s %s",
		name,
		bar,
		hpCol.Render(fmt.Sprintf("%d/%d", shown, p.MaxHp)),
		strings.Join(badges, " "))

	if st := battletext.StageLabel(p); st != "" {
		line += "  " + stageStyle.Render(st)
	}
	for _, cond := range battletext.Conditions(p) {
		line += "  " + condStyle.Render(cond)
	}

	for _, f := range bs.floats {
		if f.slot != k {
			continue
		}
		line += "  " + renderFloat(f)
	}
	return line
}

func renderFloat(f damageFloat) string {
	text := fmt.Sprintf("-%d", f.amount)
	style := hpDanger
	// One switch on the server's own classification, where there were
	// two ladders over the raw float - which disagreed with each other
	// and with logView about where "resisted" starts.
	switch f.kind {
	case battletext.EventNoEffect:
		text, style = "no effect", dimStyle
	case battletext.EventSuperEffective:
		text, style = text+" !!", superStyle
	case battletext.EventResisted:
		text, style = text+" ...", weakStyle
	case battletext.EventFainted:
		style = superStyle
	}
	if f.life < floatLife/2 {
		style = style.Faint(true)
	}
	return style.Render(text)
}

func (bs *battleState) view(width, height int) string {
	if bs.err != nil {
		return errStyle.Render(fmt.Sprintf("battle error\n\n%v\n\npress esc to go back", bs.err))
	}
	b := bs.battle
	if b == nil {
		return dimStyle.Render("  loading battle…")
	}

	var sb strings.Builder

	mine, theirs, ok := bs.client.SideFor(b)
	if !ok {
		sb.WriteString(fmt.Sprintf("  battle %s — waiting for an opponent\n\n", b.ID))
		if len(b.Sides) > 0 {
			for pi, p := range b.Sides[0].Team {
				sb.WriteString(bs.monLine(0, pi, p, false) + "\n")
			}
		}
		sb.WriteString(dimStyle.Render("\n  share the id above · esc to leave"))
		return sb.String()
	}

	mineIdx, theirsIdx, _ := bs.client.SideIndex(b)

	sb.WriteString("  " + bs.banner(b) + "\n\n")

	sb.WriteString(dimStyle.Render("  "+theirs.Trainer) + "\n")
	for pi, p := range theirs.Team {
		sel := bs.focus == focusTarget && pi == bs.pickTarget
		sb.WriteString(bs.monLine(theirsIdx, pi, p, sel) + "\n")
	}

	sb.WriteString("\n" + dimStyle.Render("  you") + "\n")
	for pi, p := range mine.Team {
		sel := bs.focus == focusAttacker && pi == bs.pickAttacker
		sb.WriteString(bs.monLine(mineIdx, pi, p, sel) + "\n")
	}

	sb.WriteString("\n" + bs.moveRow(mine) + "\n")
	top, help := sb.String(), bs.help(b)
	withLog := func(logRows int) string {
		return top + "\n" + bs.logView(logRows) + "\n" + help
	}

	// The log takes the rows the rest leaves it, up to maxLogLines, so
	// the help line stays on screen in a short terminal. Each log line
	// adds one row, so withLog(0) is exactly the rows the rest takes.
	logRows := maxLogLines
	if height > 0 {
		logRows = min(maxLogLines, height-lineCount(withLog(0)))
	}
	return withLog(logRows)
}

func (bs *battleState) banner(b *api.Battle) string {
	switch b.Status {
	case api.BattleStatusFinished:
		if w, ok := b.Winner.Get(); ok {
			if w == bs.client.Name {
				return bannerYou.Render("★  you win!  ★")
			}
			return bannerThem.Render(fmt.Sprintf("%s wins", w))
		}
		return dimStyle.Render("a draw")
	case api.BattleStatusActive:
		if bs.client.MyTurn(b) {
			if bs.bannerPulse > 0 && bs.bannerPulse%6 < 3 {
				return bannerYou.Reverse(true).Render(" your turn ")
			}
			return bannerYou.Render("your turn")
		}
		return dimStyle.Render(fmt.Sprintf("waiting on %s…", b.Turn.Value))
	default:
		return dimStyle.Render("waiting for an opponent…")
	}
}

func (bs *battleState) moveRow(mine api.Side) string {
	if bs.pickAttacker >= len(mine.Team) {
		return ""
	}
	attacker := mine.Team[bs.pickAttacker]
	moves := attacker.Moves
	parts := make([]string, 0, len(moves))
	for i, mv := range moves {
		label := fmt.Sprintf("%s %s", mv.Name, powerText(mv.Power))
		switch {
		case !battleclient.MoveUsable(attacker, i):
			label = disabledStyle.Render(label + " (disabled)")
		case bs.focus == focusMove && i == bs.pickMove:
			label = pickStyle.Render("▸" + label)
		case i == bs.pickMove:
			label = lipgloss.NewStyle().Underline(true).Render(label)
		default:
			label = dimStyle.Render(label)
		}
		parts = append(parts, label)
	}
	return "  " + strings.Join(parts, dimStyle.Render(" · "))
}

func powerText(p int) string {
	if p == 0 {
		return "(status)"
	}
	return fmt.Sprintf("(%d)", p)
}

// maxLogLines is how much of the battle log the screen shows when the
// terminal has room.
const maxLogLines = 5

// logView draws the last rows entries of the log, one line each.
func (bs *battleState) logView(rows int) string {
	log := bs.battle.Log
	n := min(max(rows, 0), len(log))
	var sb strings.Builder
	for _, ev := range log[len(log)-n:] {
		text := ev.Text
		// The same classification the icon below uses, so a row's
		// colour and its glyph cannot disagree. This was a fourth copy
		// of the effectiveness ladder, and it was the only one that
		// guarded the resisted case the way Classify does.
		switch battletext.Classify(ev) {
		case battletext.EventSuperEffective:
			text = superStyle.Render(text)
		case battletext.EventResisted:
			text = weakStyle.Render(text)
		case battletext.EventNoEffect:
			text = dimStyle.Render(text)
		}
		if icon := battletext.EventIcon(ev); icon != "" {
			sb.WriteString(" " + icon + " " + text + "\n")
			continue
		}
		sb.WriteString("    " + text + "\n")
	}
	return sb.String()
}

func (bs *battleState) help(b *api.Battle) string {
	if b.Status == api.BattleStatusFinished {
		return dimStyle.Render("  esc back to the lobby · q quit")
	}
	if !bs.client.MyTurn(b) {
		return dimStyle.Render("  waiting · esc back · q quit")
	}
	switch bs.focus {
	case focusAttacker:
		return dimStyle.Render("  ↑/↓ pick your pokemon · tab moves on · enter attack · esc back")
	case focusMove:
		return dimStyle.Render("  ←/→ pick a move · tab target · shift+tab back · enter attack")
	default:
		return dimStyle.Render("  ↑/↓ pick a target · shift+tab back · enter attack")
	}
}
