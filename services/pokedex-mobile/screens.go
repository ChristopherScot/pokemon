package main

// Every tappable thing is at least tapTarget high (Android's 48dp accessibility floor); on the battle screen a missed tap costs a turn.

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

// rigid wraps a flex child so it sizes to its content; without clearing Min.Y a nested Flex claims the whole column.
func rigid(w layout.Widget) layout.FlexChild {
	return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = 0
		return w(gtx)
	})
}

func spacer(h int) layout.FlexChild {
	return layout.Rigid(layout.Spacer{Height: unit.Dp(h)}.Layout)
}

// registerScreen creates a trainer; a phone has no `pokedex-cli register`.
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
	// Enter submits: a phone keyboard's Go key is pressed rather than dismissed to reach a button.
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

// title capitalises a name for display; the API returns lowercase ids.

// initial is the monogram letter for a name, which the server may send
// empty and may send starting with a multi-byte rune.
//
// Three call sites did strings.ToUpper(name[:1]) directly, next to a
// title() that guards the empty case - so an empty name was a panic
// inside layout, on the UI goroutine, taking the app down mid-battle.
// In the lobby that name comes from ANOTHER player, so one empty
// registration could stop everyone opening the Lobby tab.
//
// DecodeRuneInString rather than [:1] because the slice takes a BYTE:
// a name starting with a non-Latin letter rendered as a replacement
// box. The spec puts no pattern on a trainer name, and the CLI can
// register any UTF-8.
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

// teamScreen confirms the picked team and starts or joins; separate from browse so Start is never off a long list.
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

// navBar is the bottom tab bar; Battle is only offered when one exists so the tab never leads to an empty screen.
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

// handleNav switches screens and refreshes the lobby on arrival so it is never showing a stale list.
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

// backLeavesApp reports whether back on this screen belongs to Android,
// which takes the app off screen, as it does for any app's first screen.
func (a *ui) backLeavesApp() bool {
	return a.screen == screenBrowse || a.screen == screenRegister
}

// handleBack takes one step back inside the app, and does nothing where
// back belongs to Android.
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
		// A live battle needs one back to arm and a second to leave. A
		// waiting one is kept when you leave it, so there is nothing to confirm.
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

// claimBack takes the back key from Android on every screen that keeps it
// in the app, and handles its presses. Call it after everything else in the
// frame, so it claims back for the screen the frame ends on.
func (a *ui) claimBack(gtx layout.Context) {
	// Gio answers Android's "was back handled?" before the app sees the
	// press, from whether the previous frame asked for the key, so asking
	// here would keep the app open for good. For the same reason, a press
	// arriving within a frame of any move here, whether by back, a tap or
	// a server's answer, was already kept for the screen before, and is
	// lost: nothing reads it here. Gio's answer reaches Android only while
	// it calls GioActivity.onBackPressed: an app targeting SDK 36 gets
	// predictive back on Android 16, which no longer calls it.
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
			// Another frame draws where back went and, if back now belongs
			// to Android, stops asking for it.
			gtx.Execute(op.InvalidateCmd{})
		}
	}
}
