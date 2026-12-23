package main

import (
	"context"
	"errors"
	"image/color"
	"log"
	"log/slog"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"gioui.org/app"
	"gioui.org/font/gofont"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/christopherscot/pokemon/services/pokedex/api"
	"github.com/christopherscot/pokemon/services/pokedex/battleclient"
)

// APK builds set version with -ldflags.
var version = "dev"

func main() {
	go func() {
		w := new(app.Window)
		w.Option(app.Title("Pokedex"))
		if err := loop(w); err != nil {
			log.Fatal(err)
		}
		os.Exit(0)
	}()
	// Gio needs the main goroutine for the platform event loop.
	app.Main()
}

func loop(w *app.Window) error {
	th := material.NewTheme()
	th.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	applyScheme(th)

	a := newUI(w)
	a.start()

	var ops op.Ops
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
			close(a.done)
			return e.Err
		case app.FrameEvent:
			a.drain()
			gtx := app.NewContext(&ops, e)
			a.layout(gtx, th)
			e.Frame(gtx.Ops)
		}
	}
}

type ui struct {
	w       *app.Window
	results chan result

	// Closing done releases background senders when the window closes.
	done chan struct{}

	// confirmLeave asks for a second Back press to leave an active battle.
	confirmLeave bool

	sprites *spriteCache

	api *api.Client
	bc  *battleclient.Client
	id  battleclient.Identity

	screen screen
	busy   bool
	status string

	// browse
	dex       []api.Pokemon
	dexList   widget.List
	dexClicks []widget.Clickable
	filter    widget.Editor

	// register
	nameInput widget.Editor
	regBtn    widget.Clickable

	// team
	joining  string
	team     []string
	startBtn widget.Clickable
	teamBack widget.Clickable

	// lobby
	lobby      *api.WaitingList
	lobbyList  widget.List
	lobbyBtns  []widget.Clickable
	newBattle  widget.Clickable
	refreshBtn widget.Clickable

	// battle
	battle *api.Battle
	sel    pick
	// lastSent lets tests inspect the turn after the selection resets.
	lastSent pick
	monBtns  []widget.Clickable
	moveBtns []widget.Clickable
	tgtBtns  []widget.Clickable
	leaveBtn widget.Clickable
	backBtn  widget.Clickable
	logList  widget.List
	// watchingID identifies the battle whose updates we accept.
	// An earlier watch may still be running after a switch.
	watchingID string
	// watchTimeout limits how long we poll for a new version.
	watchTimeout time.Duration
	// lastVersion is the latest battle version on screen.
	lastVersion int

	// nav
	navBtns [4]widget.Clickable
}

func newUI(w *app.Window) *ui {
	a := &ui{w: w, results: make(chan result, 8), done: make(chan struct{}), watchTimeout: defaultWatchTimeout}
	a.dexList.Axis = layout.Vertical
	a.lobbyList.Axis = layout.Vertical
	a.logList.Axis = layout.Vertical
	a.filter.SingleLine = true
	a.nameInput.SingleLine = true
	a.monBtns = make([]widget.Clickable, 8)
	a.moveBtns = make([]widget.Clickable, 8)
	a.tgtBtns = make([]widget.Clickable, 8)
	a.sprites = newSpriteCache(a.invalidate)
	return a
}

// start restores a saved trainer or asks for a name.
func (a *ui) start() {
	id, err := battleclient.LoadIdentity()
	if err == nil {
		a.useIdentity(id)
		a.screen = screenBrowse
	} else {
		a.screen = screenRegister
	}
	c, err := api.New(apiBase(), "pokedex-mobile")
	if err != nil {
		a.status = statusFor(err)
		return
	}
	a.api = c
	a.loadDex()
}

func (a *ui) useIdentity(id battleclient.Identity) {
	a.id = id
	bc, err := battleclient.New(id, "pokedex-mobile")
	if err != nil {
		a.status = statusFor(err)
		return
	}
	a.bc = bc
}

// invalidate requests a redraw. Headless tests have no window.
func (a *ui) invalidate() {
	if a.w != nil {
		a.w.Invalidate()
	}
}

// drain applies pending results before each frame's layout.
func (a *ui) drain() {
	for {
		select {
		case r := <-a.results:
			a.apply(r)
		default:
			return
		}
	}
}

func (a *ui) apply(r result) {
	if r.kind == resWatch || r.kind == resWatchIdle {
		a.applyWatch(r)
		return
	}
	a.busy = false
	if r.err != nil {
		a.fail(r.err)
		return
	}
	a.status = ""
	switch r.kind {
	case resDex:
		a.dex = r.dex
		a.dexClicks = make([]widget.Clickable, len(r.dex))
	case resRegistered:
		a.useIdentity(r.ident)
		a.screen = screenBrowse
	case resLobby:
		a.lobby = r.lobby
		if r.lobby != nil {
			a.lobbyBtns = make([]widget.Clickable, len(r.lobby.Waiting))
		}
	case resBattle:
		a.show(r.battle)
	}
}

// applyWatch ignores late replies for other battles. Leave busy
// alone because a foreground request may still be running.
func (a *ui) applyWatch(r result) {
	if r.battleID != a.watchingID {
		return
	}
	// Let keepWatching retry even if this watch failed.
	a.watchingID = ""
	if a.battle == nil || a.battle.ID != r.battleID {
		return
	}
	if r.err != nil {
		a.fail(r.err)
		return
	}
	// An idle timeout also clears the previous error.
	a.status = ""
	if r.kind == resWatch {
		a.show(r.battle)
	}
}

// fail sends the player back to registration if the server rejects their token.
func (a *ui) fail(err error) {
	a.status = statusFor(err)
	if errors.Is(err, battleclient.ErrStaleIdentity) {
		if clearErr := battleclient.ClearIdentity(); clearErr != nil {
			slog.Warn("could not remove the stale identity", "err", clearErr)
		}
		a.bc = nil
		a.id = battleclient.Identity{}
		a.battle = nil
		a.watchingID = ""
		a.screen = screenRegister
	}
}

// show resets the player's choices for a new battle state.
func (a *ui) show(b *api.Battle) {
	a.battle = b
	a.sel.reset()
	if b == nil {
		return
	}
	a.screen = screenBattle
	// Watch compares versions. A single turn can add several log
	// entries, so using len(Log) here could hide the next update.
	a.lastVersion = b.Version
}

// statusFor turns an error into the one line the UI has room for.
func statusFor(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()

	// Prefer typed errors. A trainer name in another error can contain 401.
	if advice := battleclient.IdentityAdvice(err); advice != "" {
		return advice
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "No answer from the server. Check your connection."
	}

	switch {
	case strings.Contains(msg, "decode response"), strings.Contains(msg, "field required"):
		return "The server rejected that. Try a different name."
	case strings.Contains(msg, "context deadline exceeded"),
		strings.Contains(msg, "Client.Timeout"):
		// Some errors preserve only the timeout text.
		return "No answer from the server. Check your connection."
	case strings.Contains(msg, "401"), strings.Contains(msg, "403"):
		return "That trainer is not recognised. Register again."
	case strings.Contains(msg, "no such host"), strings.Contains(msg, "dial tcp"):
		return "Cannot reach the server."
	case strings.Contains(msg, "is taken"):
		// Keep the advice at the end of a long "name is taken" reply.
		return msg
	}

	// Keep the last complete rune within the byte limit.
	const limit = 100
	if len(msg) > limit {
		cut := msg[:limit]
		for len(cut) > 0 && !utf8.ValidString(cut) {
			cut = cut[:len(cut)-1]
		}
		msg = cut + "\u2026"
	}
	return msg
}

var (
	accent = color.NRGBA{R: 0xD3, G: 0x2F, B: 0x2F, A: 0xFF}
	dim    = color.NRGBA{R: 0x77, G: 0x77, B: 0x77, A: 0xFF}
)

// tapTarget sets the minimum height for buttons and navigation tabs.
const tapTarget = unit.Dp(48)

func (a *ui) layout(gtx layout.Context, th *material.Theme) layout.Dimensions {
	a.handleNav(gtx)
	// Keep polling across tabs so a join brings the host back to battle.
	if b := a.battle; b != nil && b.Status == api.BattleStatusWaiting {
		a.keepWatching(b)
	}
	paint.Fill(gtx.Ops, m3.surface)

	dims := layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		rigid(func(gtx layout.Context) layout.Dimensions {
			return a.header(gtx, th)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{
				Left: gapL, Right: gapL, Top: gapM,
			}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				switch a.screen {
				case screenRegister:
					return a.registerScreen(gtx, th)
				case screenLobby:
					return a.lobbyScreen(gtx, th)
				case screenTeam:
					return a.teamScreen(gtx, th)
				case screenBattle:
					return a.battleScreen(gtx, th)
				default:
					return a.browseScreen(gtx, th)
				}
			})
		}),
		rigid(func(gtx layout.Context) layout.Dimensions {
			return a.statusBar(gtx, th)
		}),
		rigid(func(gtx layout.Context) layout.Dimensions {
			if a.screen == screenRegister {
				return layout.Dimensions{}
			}
			return a.navBar(gtx, th)
		}),
	)
	// A tap can change screens during layout. Register Back for the final screen.
	a.claimBack(gtx)
	return dims
}

func (a *ui) header(gtx layout.Context, th *material.Theme) layout.Dimensions {
	sub := ""
	if a.id.Name != "" {
		sub = "Trainer " + a.id.Name
	}
	return topBar(gtx, th, "Pokedex", sub)
}

func (a *ui) statusBar(gtx layout.Context, th *material.Theme) layout.Dimensions {
	msg := a.status
	if msg == "" && a.busy {
		msg = "working…"
	}
	if msg == "" {
		return layout.Dimensions{}
	}
	return layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		l := material.Body2(th, msg)
		l.Color = accent
		return l.Layout(gtx)
	})
}
