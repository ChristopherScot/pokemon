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

// version is set at build time via ldflags; "dev" for a local build.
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
	// app.Main blocks forever on the main goroutine — on Android it IS the platform's UI thread.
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

// ui holds every piece of state the layout draws from.
type ui struct {
	w       *app.Window
	results chan result

	// done is closed when the window dies so background senders exit rather than leak.
	done chan struct{}

	// confirmLeave arms a two-tap-to-forfeit gesture.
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
	// lastSent is the turn most recently dispatched, so tests can assert which turn went out.
	lastSent pick
	monBtns  []widget.Clickable
	moveBtns []widget.Clickable
	tgtBtns  []widget.Clickable
	leaveBtn widget.Clickable
	backBtn  widget.Clickable
	logList  widget.List
	// watchingID is the battle whose watch answer apply will take, and ""
	// takes none. An answer about any other battle is dropped: after a
	// switch, the old battle's watch may still be running until it ends.
	watchingID string
	// watchTimeout is how long one long poll waits before keepWatching starts another.
	watchTimeout time.Duration
	// lastVersion is the battle version the watch has already seen.
	// Named for the quantity it holds: it was lastSeen, and a log
	// length was assigned to it.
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

// start restores a saved trainer, or asks for a name.
func (a *ui) start() {
	// No saved identity is the normal first run, not a failure.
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
		// bc must not stay nil — the lobby would say "register a trainer first" to someone who just did.
		a.status = statusFor(err)
		return
	}
	a.bc = bc
}

// invalidate asks for a redraw; tolerates a nil window so headless tests can drive the same code.
func (a *ui) invalidate() {
	if a.w != nil {
		a.w.Invalidate()
	}
}

// drain applies everything background goroutines finished, once per frame before layout.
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

// applyWatch takes a long poll's answer. An answer about a battle the
// player has left, or from a watch a newer one has replaced, is dropped:
// it must not put that battle back on screen, nor end the current
// battle's watch. A watch never sets busy, so its answer leaves busy alone.
func (a *ui) applyWatch(r result) {
	if r.battleID != a.watchingID {
		return
	}
	// Cleared first, so keepWatching re-arms after any answer, a failure
	// included; a failed watch must not leave the battle frozen.
	a.watchingID = ""
	if a.battle == nil || a.battle.ID != r.battleID {
		return
	}
	if r.err != nil {
		a.fail(r.err)
		return
	}
	// The server answered, even if nothing changed, so an earlier error no longer stands.
	a.status = ""
	if r.kind == resWatch {
		a.show(r.battle)
	}
}

// fail reports err, and sends a trainer the server no longer knows back to register.
func (a *ui) fail(err error) {
	a.status = statusFor(err)
	// A stale identity has to lead somewhere.
	//
	// The status said "register again", but screenRegister was set
	// in exactly one place, first launch, and ClearIdentity was
	// never called at all. So the app told the player to do
	// something it gave them no way to do, and on a phone the only
	// way out was reinstalling. The CLI has handled this correctly
	// all along.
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

// show puts a battle the server sent on screen.
func (a *ui) show(b *api.Battle) {
	a.battle = b
	a.sel.reset()
	if b == nil {
		return
	}
	a.screen = screenBattle
	// The VERSION, not the log length. Watch compares
	// b.Version > seen, so passing a log length compared two
	// different quantities: at battle start len(Log) is 0
	// while Version is already 1, so the long poll returned
	// immediately, keepWatching re-armed it the next frame,
	// and the phone hammered GET /battles/{id} at frame rate
	// for the whole of the opponent's turn. The CLI keeps the
	// two deliberately separate.
	a.lastVersion = b.Version
}

// statusFor turns an error into the one line the UI has room for.
func statusFor(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()

	// Typed errors first. battleclient publishes sentinels for the
	// identity cases and IdentityAdvice for their wording, which the
	// CLI and TUI both use - matching "401" as a substring also fires
	// on a battle id or an HP value that happens to contain those
	// digits.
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
		// The sentinel check above catches a properly wrapped
		// deadline. This still catches one that reached us as text -
		// an error built with errors.New, or wrapped by something that
		// did not preserve the chain.
		return "No answer from the server. Check your connection."
	case strings.Contains(msg, "401"), strings.Contains(msg, "403"):
		// IdentityAdvice above handles a typed identity error. This is
		// the fallback for a bare status that never became one; it is
		// deliberately LAST so a real sentinel is preferred.
		return "That trainer is not recognised. Register again."
	case strings.Contains(msg, "no such host"), strings.Contains(msg, "dial tcp"):
		return "Cannot reach the server."
	case strings.Contains(msg, "is taken"):
		// Server message is already player-facing; pass through.
		return msg
	}

	// Trim on a rune boundary so a multi-byte char isn't cut to U+FFFD.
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

// tapTarget: 48dp is Android's accessibility floor for a reliable hit.
const tapTarget = unit.Dp(48)

func (a *ui) layout(gtx layout.Context, th *material.Theme) layout.Dimensions {
	a.handleNav(gtx)
	// A battle nobody has joined is kept when the opener leaves its screen,
	// so it is watched from every screen: the join takes them to it,
	// however long they waited and wherever they waited.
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
	// Last, once every tap in this frame has moved the screen it is going to.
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
