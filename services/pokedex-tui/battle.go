package main

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/christopherscot/pokemon/services/pokedex/api"
	"github.com/christopherscot/pokemon/services/pokedex/battleclient"
	"github.com/christopherscot/pokemon/services/pokedex/battletext"
)

const frameRate = time.Second / 30

const drainPerFrame = 4

type frameMsg time.Time

type battleMsg struct {
	// Only a poll reply should schedule another poll. Attacks also return
	// battleMsg and would add a polling loop on each turn.
	polled bool

	// id lets Update discard late replies after a player switches battles.
	id string

	battle *api.Battle
	err    error
}

type lobbyMsg struct {
	polled bool
	list   *api.WaitingList
	err    error
}

type slot struct {
	side, index int
}

const maxPollMisses = 5

type battleState struct {
	client *battleclient.Client
	id     string
	battle *api.Battle
	err    error

	// misses counts failed polls since the server last returned the
	// battle, to a poll or a turn. Only a failed poll adds to it; a
	// turn that fails, refused or not, goes to the status line instead.
	misses int

	// shown holds the HP on screen while the bars drain to the server values.
	shown map[slot]int

	// floats show damage for a few frames after a hit.
	floats []damageFloat

	// impacts track how long each hit row should flash and shake.
	impacts map[slot]*impact

	bannerPulse int

	pickAttacker int
	pickMove     int
	pickTarget   int
	focus        pickFocus

	seen int
}

type pickFocus int

const (
	focusAttacker pickFocus = iota
	focusMove
	focusTarget
)

type damageFloat struct {
	slot   slot
	amount int
	// kind gives damage text and the hit animation the same classification.
	kind battletext.EventKind
	// life counts down the frames until the damage text disappears.
	life int
}

type impact struct {
	slot slot
	kind battletext.EventKind
	life int
}

const (
	floatLife  = 24
	impactLife = 7

	faintLife = 14
)

func tick() tea.Cmd {
	return tea.Tick(frameRate, func(t time.Time) tea.Msg { return frameMsg(t) })
}

func pollBattle(c *battleclient.Client, id string) tea.Cmd {
	return tea.Tick(battleclient.PollInterval, func(time.Time) tea.Msg {
		ctx, cancel := shortCtx()
		defer cancel()
		b, err := c.Get(ctx, id)
		return battleMsg{polled: true, id: id, battle: b, err: err}
	})
}

func pollLobby(c *battleclient.Client) tea.Cmd {
	return tea.Tick(battleclient.LobbyPollInterval, func(time.Time) tea.Msg {
		ctx, cancel := shortCtx()
		defer cancel()
		l, err := c.Lobby(ctx)
		return lobbyMsg{list: l, err: err, polled: true}
	})
}

func fetchLobby(c *battleclient.Client) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := shortCtx()
		defer cancel()
		l, err := c.Lobby(ctx)
		return lobbyMsg{list: l, err: err}
	}
}

func (bs *battleState) applyBattle(b *api.Battle) {
	if bs.shown == nil {
		bs.shown = map[slot]int{}
	}
	prev := bs.battle
	bs.battle = b

	for si, side := range b.Sides {
		for pi, p := range side.Team {
			k := slot{si, pi}
			if _, ok := bs.shown[k]; !ok {
				bs.shown[k] = p.Hp
			}
		}
	}

	if prev != nil && b.Version > prev.Version {
		for _, ev := range b.Log[min(len(prev.Log), len(b.Log)):] {
			dmg, ok := ev.Damage.Get()
			if !ok || dmg == 0 {
				continue
			}
			target, ok := ev.Target.Get()
			if !ok {
				continue
			}
			if k, found := bs.findSlot(target); found {
				// Faints get a longer flash, even on super-effective hits.
				kind := battletext.Classify(ev)
				bs.floats = append(bs.floats, damageFloat{
					slot:   k,
					amount: dmg,
					kind:   kind,
					life:   floatLife,
				})
				if bs.impacts == nil {
					bs.impacts = map[slot]*impact{}
				}
				life := impactLife
				if kind == battletext.EventFainted {
					life = faintLife
				}
				bs.impacts[k] = &impact{slot: k, kind: kind, life: life}
			}
		}
	}
	if prev != nil && bs.client.MyTurn(b) && !bs.client.MyTurn(prev) {
		bs.bannerPulse = 18
	}

	bs.seen = b.Version
	bs.clampCursors()
}

func (bs *battleState) findSlot(name string) (slot, bool) {
	if bs.battle == nil {
		return slot{}, false
	}
	for si, side := range bs.battle.Sides {
		for pi, p := range side.Team {
			if p.Name == name {
				return slot{si, pi}, true
			}
		}
	}
	return slot{}, false
}

func (bs *battleState) advance() bool {
	moving := false

	if bs.battle != nil {
		for si, side := range bs.battle.Sides {
			for pi, p := range side.Team {
				k := slot{si, pi}
				cur := bs.shown[k]
				if cur > p.Hp {
					cur -= drainPerFrame
					if cur < p.Hp {
						cur = p.Hp
					}
					bs.shown[k] = cur
					moving = true
				} else if cur < p.Hp {
					bs.shown[k] = p.Hp
					moving = true
				}
			}
		}
	}

	for k, im := range bs.impacts {
		im.life--
		if im.life <= 0 {
			delete(bs.impacts, k)
			continue
		}
		// An expired impact doesn't need another frame.
		moving = true
	}

	if bs.bannerPulse > 0 {
		bs.bannerPulse--
		moving = true
	}

	live := bs.floats[:0]
	for _, f := range bs.floats {
		f.life--
		if f.life > 0 {
			live = append(live, f)
			moving = true
		}
	}
	bs.floats = live

	return moving
}

func (bs *battleState) clampCursors() {
	b := bs.battle
	if b == nil || len(b.Sides) < 2 {
		return
	}
	mine, theirs, ok := bs.client.SideFor(b)
	if !ok {
		return
	}
	bs.pickAttacker = clampPick(mine.Team, bs.pickAttacker, battleclient.CanAct)
	bs.pickTarget = clampPick(theirs.Team, bs.pickTarget, battleclient.CanBeTargeted)
	if bs.pickAttacker < len(mine.Team) {
		if n := len(mine.Team[bs.pickAttacker].Moves); n > 0 && bs.pickMove >= n {
			bs.pickMove = n - 1
		}
	}
}

// clampPick keeps a valid selection or picks the first available slot.
// It returns zero if no slot qualifies.
func clampPick(team []api.BattlePokemon, i int, selectable func(api.BattlePokemon) bool) int {
	if len(team) == 0 {
		return 0
	}
	if i >= 0 && i < len(team) && selectable(team[i]) {
		return i
	}
	for j, p := range team {
		if selectable(p) {
			return j
		}
	}
	return 0
}

func (m model) startBattle() tea.Cmd {
	team := append([]string(nil), m.team...)
	id, bc := m.joining, m.bc
	return func() tea.Msg {
		ctx, cancel := shortCtx()
		defer cancel()
		var (
			b   *api.Battle
			err error
		)
		if id == "" {
			b, err = bc.Create(ctx, team)
		} else {
			b, err = bc.Join(ctx, id, team)
		}
		return startedMsg{battle: b, err: err}
	}
}

func (m model) resumeBattle() tea.Cmd {
	id, bc := m.lastBattle, m.bc
	return func() tea.Msg {
		ctx, cancel := shortCtx()
		defer cancel()
		b, err := bc.Get(ctx, id)
		return startedMsg{battle: b, err: err}
	}
}

type startedMsg struct {
	battle *api.Battle
	err    error
}

func (m model) attack() tea.Cmd {
	bs := m.battle
	bc := m.bc
	id, a, mv, t := bs.id, bs.pickAttacker, bs.pickMove, bs.pickTarget
	return func() tea.Msg {
		ctx, cancel := shortCtx()
		defer cancel()
		b, err := bc.Attack(ctx, id, a, mv, t)
		return battleMsg{id: id, battle: b, err: err}
	}
}
