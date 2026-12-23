package main

import (
	"image"
	"image/color"
	"strconv"

	"strings"
	"unicode/utf8"

	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/christopherscot/pokemon/services/pokedex/api"
)

func tapBtn(gtx layout.Context, th *material.Theme, c *widget.Clickable, label string) layout.Dimensions {
	return m3Button(gtx, th, c, label, btnFilled, true)
}

func tonalBtn(gtx layout.Context, th *material.Theme, c *widget.Clickable, label string) layout.Dimensions {
	return m3Button(gtx, th, c, label, btnTonal, true)
}

// rigid clears Min.Y so a nested Flex only takes the height it needs.
func rigid(w layout.Widget) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = 0
		return w(gtx)
	})
}

func spacer(h int) layout.FlexChild {
	return layout.Rigid(layout.Spacer{Height: unit.Dp(h)}.Layout)
}

func (a *ui) registerScreen(gtx layout.Context, th *material.Theme) layout.Dimensions {
	submit := func() {
		name := strings.TrimSpace(a.nameInput.Text())
		if why := badTrainerName(name); why != "" {
			a.status = why
			return
		}
		a.register(name)
	}
	if a.regBtn.Clicked(gtx) {
		submit()
	}
	// Send any editor submission through the same checks as a button tap.
	for {
		ev, ok := a.nameInput.Update(gtx)
		if !ok {
			break
		}
		if _, isSubmit := ev.(widget.SubmitEvent); isSubmit {
			submit()
		}
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		rigid(material.Body1(th, "Pick a trainer name to battle with.").Layout),
		spacer(16),
		rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min.Y = gtx.Dp(tapTarget)
			return material.Editor(th, &a.nameInput, "trainer name").Layout(gtx)
		}),
		spacer(16),
		rigid(func(gtx layout.Context) layout.Dimensions {
			return tapBtn(gtx, th, &a.regBtn, "Register")
		}),
	)
}

func (a *ui) browseScreen(gtx layout.Context, th *material.Theme) layout.Dimensions {
	rows := a.filteredDex()

	for i := range rows {
		if i < len(a.dexClicks) && a.dexClicks[i].Clicked(gtx) {
			a.team = toggleTeam(a.team, rows[i].Name)
		}
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		rigid(func(gtx layout.Context) layout.Dimensions {
			return searchField(gtx, th, &a.filter, "Search the Pokedex")
		}),
		rigid(layout.Spacer{Height: gapM}.Layout),
		rigid(func(gtx layout.Context) layout.Dimensions {
			return a.teamChip(gtx, th)
		}),
		rigid(layout.Spacer{Height: gapM}.Layout),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return material.List(th, &a.dexList).Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
				gtx.Constraints.Min.X = gtx.Constraints.Max.X
				return a.dexRow(gtx, th, rows[i], i)
			})
		}),
	)
}

func searchField(gtx layout.Context, th *material.Theme, e *widget.Editor, hint string) layout.Dimensions {
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	macro := op.Record(gtx.Ops)
	dims := layout.Inset{
		Left: gapL, Right: gapL, Top: gapM, Bottom: gapM,
	}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		ed := material.Editor(th, e, hint)
		ed.Color = m3.onSurface
		ed.HintColor = m3.onSurfaceVariant
		return ed.Layout(gtx)
	})
	call := macro.Stop()
	fillRRect(gtx, m3.surfaceVariant, cornerFull, dims.Size)
	call.Add(gtx.Ops)
	return dims
}

func (a *ui) teamChip(gtx layout.Context, th *material.Theme) layout.Dimensions {
	txt := "No team picked — tap three"
	bg, fg := m3.surfaceVariant, m3.onSurfaceVariant
	if len(a.team) > 0 {
		names := make([]string, len(a.team))
		for i, n := range a.team {
			names[i] = title(n)
		}
		txt = strings.Join(names, " · ")
	}
	if teamReady(a.team) {
		bg, fg = m3.primaryContainer, m3.onPrimaryContainer
		txt = "Ready: " + txt
	}
	gtx.Constraints.Min.X = gtx.Constraints.Max.X
	macro := op.Record(gtx.Ops)
	dims := layout.Inset{
		Left: gapM, Right: gapM, Top: gapS, Bottom: gapS,
	}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		l := material.Label(th, unit.Sp(14), txt)
		l.Color = fg
		l.MaxLines = 1
		return l.Layout(gtx)
	})
	call := macro.Stop()
	fillRRect(gtx, bg, cornerSmall, dims.Size)
	call.Add(gtx.Ops)
	return dims
}

func (a *ui) dexRow(gtx layout.Context, th *material.Theme, p api.Pokemon, i int) layout.Dimensions {
	if i >= len(a.dexClicks) {
		return layout.Dimensions{}
	}
	pos := teamPosition(a.team, p.Name)
	trailing := "#" + strconv.Itoa(p.ID)
	if pos > 0 {
		trailing = "#" + strconv.Itoa(pos) + " on team"
	}
	lead := func(gtx layout.Context) layout.Dimensions {
		return a.spriteOrMonogram(gtx, th, p.Sprite, initial(p.Name), unit.Dp(48), pos > 0)
	}
	return layout.Inset{Bottom: gapXS}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return listItemTyped(gtx, th, &a.dexClicks[i], lead, title(p.Name), p.Types, trailing, pos > 0)
	})
}

// initial reads a full rune so a multibyte name keeps its first letter.
// Use ? for missing or invalid initials.
func initial(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if size == 0 || r == utf8.RuneError {
		return "?"
	}
	return strings.ToUpper(string(r))
}

func title(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// teamScreen keeps the start and join buttons separate from the scrolling Pokédex.
func (a *ui) teamScreen(gtx layout.Context, th *material.Theme) layout.Dimensions {
	if a.startBtn.Clicked(gtx) && teamReady(a.team) {
		if a.joining != "" {
			a.joinBattle(a.joining, a.team)
		} else {
			a.createBattle(a.team)
		}
	}
	if a.teamBack.Clicked(gtx) {
		a.screen = screenBrowse
	}

	heading := "Start a battle"
	if a.joining != "" {
		heading = "Join battle"
	}

	children := []layout.FlexChild{
		rigid(material.H6(th, heading).Layout),
		spacer(12),
	}
	for i, n := range a.team {
		n := n
		i := i
		children = append(children, rigid(func(gtx layout.Context) layout.Dimensions {
			return material.Body1(th, strconv.Itoa(i+1)+".  "+title(n)).Layout(gtx)
		}), spacer(4))
	}
	if !teamReady(a.team) {
		children = append(children, rigid(func(gtx layout.Context) layout.Dimensions {
			l := material.Body2(th, "Pick "+strconv.Itoa(teamSize-len(a.team))+" more on the Pokedex tab.")
			l.Color = dim
			return l.Layout(gtx)
		}))
	}
	children = append(children,
		spacer(16),
		rigid(func(gtx layout.Context) layout.Dimensions {
			if !teamReady(a.team) {
				gtx = gtx.Disabled()
			}
			lbl := "Start battle"
			if a.joining != "" {
				lbl = "Join battle"
			}
			return tapBtn(gtx, th, &a.startBtn, lbl)
		}),
		spacer(8),
		rigid(func(gtx layout.Context) layout.Dimensions {
			return tonalBtn(gtx, th, &a.teamBack, "Back to Pokedex")
		}),
	)
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
}

func (a *ui) lobbyScreen(gtx layout.Context, th *material.Theme) layout.Dimensions {
	if a.refreshBtn.Clicked(gtx) {
		a.loadLobby()
	}
	if a.newBattle.Clicked(gtx) {
		a.joining = ""
		a.screen = screenTeam
	}
	var waiting []waitingItem
	if a.lobby != nil {
		for _, b := range a.lobby.Waiting {
			waiting = append(waiting, waitingItem{ID: b.BattleId, Trainer: b.Trainer, Team: b.Team})
		}
	}
	for i := range waiting {
		if i < len(a.lobbyBtns) && a.lobbyBtns[i].Clicked(gtx) {
			a.joining = waiting[i].ID
			a.screen = screenTeam
		}
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		rigid(func(gtx layout.Context) layout.Dimensions {
			return tapBtn(gtx, th, &a.newBattle, "Open a new battle")
		}),
		spacer(8),
		rigid(func(gtx layout.Context) layout.Dimensions {
			return tonalBtn(gtx, th, &a.refreshBtn, "Refresh")
		}),
		spacer(12),
		rigid(func(gtx layout.Context) layout.Dimensions {
			t := "Waiting for an opponent"
			if len(waiting) == 0 {
				t = "Nobody is waiting. Open one and someone can join."
			}
			l := material.Body2(th, t)
			l.Color = dim
			return l.Layout(gtx)
		}),
		spacer(8),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return material.List(th, &a.lobbyList).Layout(gtx, len(waiting), func(gtx layout.Context, i int) layout.Dimensions {
				if i >= len(a.lobbyBtns) {
					return layout.Dimensions{}
				}
				return layout.Inset{Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					sup := "tap to join"
					if len(waiting[i].Team) > 0 {
						names := make([]string, len(waiting[i].Team))
						for k, n := range waiting[i].Team {
							names[k] = title(n)
						}
						sup = "bringing " + strings.Join(names, ", ")
					}
					initial := initial(waiting[i].Trainer)
					return listItem(gtx, th, &a.lobbyBtns[i], initial,
						title(waiting[i].Trainer), sup, "", false)
				})
			})
		}),
	)
}

type waitingItem struct {
	ID, Trainer string
	Team        []string
}

// navBar disables the Battle tab until the app has a battle.
func (a *ui) navBar(gtx layout.Context, th *material.Theme) layout.Dimensions {
	tabs := []struct {
		label string
		to    screen
		on    bool
	}{
		{"Pokedex", screenBrowse, true},
		{"Team", screenTeam, true},
		{"Lobby", screenLobby, true},
		{"Battle", screenBattle, a.battle != nil},
	}
	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Top: gapS, Bottom: gapS}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		var children []layout.FlexChild
		for i, t := range tabs {
			i, t := i, t
			children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return a.navItem(gtx, th, &a.navBtns[i], t.label, a.screen == t.to, t.on)
			}))
		}
		return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, children...)
	})
	call := macro.Stop()
	paint.FillShape(gtx.Ops, m3.surfaceContainer,
		clip.Rect(image.Rectangle{Max: dims.Size}).Op())
	call.Add(gtx.Ops)
	return dims
}

func (a *ui) navItem(gtx layout.Context, th *material.Theme, c *widget.Clickable, label string, active, enabled bool) layout.Dimensions {
	fg := m3.onSurfaceVariant
	if active {
		fg = m3.onSecondaryContainer
	}
	if !enabled {
		fg = withAlpha(m3.onSurface, 0x61)
		gtx = gtx.Disabled()
	}
	return material.ButtonLayoutStyle{
		Background:   color.NRGBA{},
		CornerRadius: cornerFull,
		Button:       c,
	}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = gtx.Dp(tapTarget)
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			macro := op.Record(gtx.Ops)
			d := layout.Inset{
				Left: gapL, Right: gapL, Top: gapXS, Bottom: gapXS,
			}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				l := material.Label(th, unit.Sp(12), label)
				l.Color = fg
				l.MaxLines = 1
				return l.Layout(gtx)
			})
			call := macro.Stop()
			if active {
				fillRRect(gtx, m3.secondaryContainer, cornerFull, d.Size)
			}
			call.Add(gtx.Ops)
			return d
		})
	})
}

// handleNav requests a fresh list when the player opens the lobby.
func (a *ui) handleNav(gtx layout.Context) {
	dest := []screen{screenBrowse, screenTeam, screenLobby, screenBattle}
	for i := range a.navBtns {
		if a.navBtns[i].Clicked(gtx) {
			a.screen = dest[i]
			if dest[i] == screenLobby {
				a.loadLobby()
			}
		}
	}
}

// backLeavesApp identifies the two screens where Android handles Back.
func (a *ui) backLeavesApp() bool {
	return a.screen == screenBrowse || a.screen == screenRegister
}

// handleBack undoes a pick or moves back one screen inside the app.
func (a *ui) handleBack() {
	if a.backLeavesApp() {
		return
	}
	if a.screen == screenBattle && a.sel.canGoBack() {
		a.sel.back()
		return
	}
	switch a.screen {
	case screenBattle:
		// Confirm before leaving an active battle. A waiting battle
		// stays on the Battle tab, so it needs no confirmation.
		if a.battle != nil && a.battle.Status == api.BattleStatusActive && !a.confirmLeave {
			a.confirmLeave = true
			a.status = "Press back again to leave the battle"
			return
		}
		a.leaveBattle()
	default:
		a.screen = screenBrowse
	}
}

// claimBack handles Back inside the app. Call it after layout so Gio
// registers the key filter for the screen where the frame ends.
func (a *ui) claimBack(gtx layout.Context) {
	// Gio tells Android whether it handled Back using the previous frame's
	// key filters. Leave the key unclaimed on the two start screens. A
	// press during a transition to either screen can still be lost if
	// Gio claimed it for the previous screen and we return before reading it.
	//
	// This depends on GioActivity.onBackPressed. On Android 16 and later,
	// apps targeting SDK 36 or higher skip that callback by default.
	// https://developer.android.com/about/versions/16/behavior-changes-16
	if a.backLeavesApp() {
		return
	}
	for {
		ev, ok := gtx.Event(key.Filter{Name: key.NameBack})
		if !ok {
			return
		}
		if ke, isKey := ev.(key.Event); isKey && ke.State == key.Press {
			a.handleBack()
			// Draw the destination and refresh its Back filter.
			gtx.Execute(op.InvalidateCmd{})
		}
	}
}
