import type { Battle, BattlePokemon, Side } from '@christopherscot/pokedex-client'

import { HTMX, MORPH, PAGE_JS } from './assets.ts'
import { BATTLE_CSS } from './css.ts'
import { colour, esc } from './types.ts'


// Must match `animation:floatUp 2.4s` in the CSS: morph preserves a float
// with a stable id, so the animation runs uninterrupted across polls.
export const LIFE_MS = 2400

export const effectBand = (e: number | null | undefined): string => {
  if (e === undefined || e === null) return 'normal'
  if (e === 0) return 'immune'
  if (e >= 2) return 'super'
  if (e < 1) return 'weak'
  return 'normal'
}

export type Float = { id: string; slot: string; text: string; band: string }

// Log entries carry no timestamp, so birth time is derived from the earliest
// poll that saw the log at length i+1. Observing is write-once and idempotent:
// two viewers polling must not cut each other's floats short.
type Seen = { at: number; logLength: number }

const seen = new Map<string, Seen[]>()

export function observe(b: Battle, now = Date.now()): void {
  let history = seen.get(b.id) ?? []

  // A shrunk log means the battle id was reused; keeping old timestamps
  // would make every entry read as older than LIFE_MS.
  if (history.length && history[history.length - 1].logLength > b.log.length) {
    history = []
  }

  if (!history.some((h) => h.logLength >= b.log.length)) {
    history.push({ at: now, logLength: b.log.length })
    // Bounded by time, not count: dropping a still-needed entry pushes its
    // birth time forward and leaves the float on screen past its animation.
    while (history.length > 1 && now - history[0].at > LIFE_MS) history.shift()
    seen.set(b.id, history)
  }
  if (seen.size > 500) {
    for (const [id, h] of seen) {
      if (now - h[h.length - 1].at > LIFE_MS * 10) seen.delete(id)
    }
  }
}

function bornAt(battleId: string, i: number, now: number): number {
  const history = seen.get(battleId) ?? []
  for (const h of history) if (h.logLength >= i + 1) return h.at
  return now
}

// Where a side sits on this viewer's board, which names its elements' ids.
// `viewer` is the index of the viewer's own side, or -1 for anyone watching.
// A trainer sees `me` and `them`; an onlooker has neither, so each side is
// named by its place in the battle, and no two sides share an id.
const slotPrefix = (si: number, viewer: number): string =>
  viewer === -1 ? `side${si}` : si === viewer ? 'me' : 'them'

export function floatsFor(b: Battle, viewer: number, now = Date.now()): Float[] {
  const out: Float[] = []
  b.log.forEach((e, i) => {
    if (e.damage === undefined || e.damage === null || !e.target) return
    if (now - bornAt(b.id, i, now) >= LIFE_MS) return
    for (const [si, side] of b.sides.entries()) {
      const at = side.team.findIndex((p) => p.name === e.target)
      if (at < 0) continue
      const band = effectBand(e.effectiveness)
      const slot = `${slotPrefix(si, viewer)}-${at}`
      out.push({
        id: `f-${i}-${slot}`,
        slot,
        text: band === 'immune' ? 'no effect' : `-${e.damage}${band === 'super' ? ' !!' : ''}`,
        band,
      })
    }
  })
  return out
}

const hpColour = (hp: number, max: number): string => {
  const f = max > 0 ? hp / max : 0
  return f <= 0.2 ? 'var(--danger)' : f <= 0.5 ? 'var(--warn)' : 'var(--good)'
}

// The turn fields a pokemon is chosen for, and the server's verdict on
// whether it may fill each: your side supplies the attacker, theirs the
// target. A missing verdict means no. Guessing one from `fainted` would be a
// second copy of the rules, and would let a fixture without verdicts pass for
// a battle the API could send.
const MAY_FILL = {
  attacker: (p: BattlePokemon) => p.canAct === true,
  target: (p: BattlePokemon) => p.canBeTargeted === true,
} as const satisfies Partial<Record<keyof Turn, (p: BattlePokemon) => boolean>>

type Field = keyof typeof MAY_FILL

// A pokemon the trainer may choose, for which field, and whether the board
// has it chosen. Present only when it may be chosen.
type Choice = { as: Field; selected: boolean }

// The server's verdict on each move, read the same way: missing means no.
const moveUsable = (p: BattlePokemon, i: number): boolean =>
  i < p.moves.length && p.usableMoves?.[i] === true

// Every element that animates or holds state carries a stable id, so idiomorph
// matches it across a swap and mutates in place rather than replacing.
export function mon(
  p: BattlePokemon, prefix: string, i: number,
  { floats, name, choice }:
  { floats: Float[]; name?: string; choice?: Choice },
): string {
  const slot = `${prefix}-${i}`
  const pct = p.maxHp > 0 ? Math.max(0, (p.hp / p.maxHp) * 100) : 0
  const mine = floats.filter((f) => f.slot === slot)

  // Morph only touches `class` when the value changes, so the shake fires
  // once on arrival and does not re-trigger while the float persists.
  const hit = mine.some((f) => f.band !== 'immune')
  const hard = mine.some((f) => f.band === 'super')

  const types = p.types
    .map((t) => `<span class="type" style="background:${colour(t)}">${esc(t)}</span>`).join('')

  const inner =
    mine.map((f) => `<div class="float ${f.band}" id="${f.id}">${esc(f.text)}</div>`).join('') +
    `<img src="${esc(p.sprite)}" alt="" loading="lazy">` +
    `<div><div class="name">${esc(p.name)}</div>` +
    `<div class="types">${types}</div>` +
    `<div class="hpwrap"><div class="hp" id="hp-${slot}"` +
    ` style="width:${pct}%;background:${hpColour(p.hp, p.maxHp)}"></div></div></div>` +
    `<div class="hpnum" id="hpnum-${slot}">${p.hp}/${p.maxHp}</div>`

  const cls = 'mon' + (p.fainted ? ' fainted' : '') + (hard ? ' hit-hard' : hit ? ' hit' : '')

  if (!choice) {
    return `<div class="${cls}" id="mon-${slot}" data-slot="${slot}">${inner}</div>`
  }
  // Server-rendered `checked`: idiomorph forces a live checked property to
  // match markup, so a client-only selection would be clobbered each poll.
  // form="turn" points at the form in battlePage(), outside the polled region.
  const { as, selected } = choice
  return `<label class="${cls}" id="mon-${slot}" data-slot="${slot}"` +
    `${selected ? ' style="outline:2px solid #6d5ae0"' : ''}>` +
    `<input type="radio" name="${as}" value="${i}" id="pick-${slot}" class="sr-only"` +
    ` form="turn"${selected ? ' checked' : ''}` +
    `${name ? ` aria-label="${esc(name)}"` : ''}>${inner}</label>`
}

// Every board's one line of status. Stable id so morph mutates it in place:
// a replaced live region announces nothing.
const statusLine = (cls: string, text: string): string =>
  `<div class="banner ${cls}" id="banner" role="status" aria-live="polite"` +
  ` aria-atomic="true">${esc(text)}</div>`

function banner(b: Battle, me: string, myTurn: boolean): string {
  let text: string, cls: string
  if (b.status === 'finished') {
    text = b.winner === me ? '★ you win!' : b.winner ? `${b.winner} wins` : 'a draw'
    cls = 'over'
  } else if (b.status === 'waiting') {
    text = 'waiting for an opponent — share the battle id'
    cls = 'theirs'
  } else {
    text = myTurn ? 'your turn' : `waiting on ${b.turn}…`
    cls = myTurn ? 'mine' : 'theirs'
  }
  return statusLine(cls, text)
}

// Why the trainer's last turn did not go, at the foot of the log.
const rejection = (rejected: string): string =>
  rejected ? `<div class="weak">${esc(rejected)}</div>` : ''

function log(b: Battle, rejected: string): string {
  const lines = b.log.slice(-8).map((e) => {
    const band = effectBand(e.effectiveness)
    return `<div${band === 'normal' ? '' : ` class="${band}"`}>${esc(e.text)}</div>`
  }).join('')
  return `<div class="log" id="log">${lines}${rejection(rejected)}</div>`
}

// `choosing` is the turn field this side fills and which of its pokemon the
// board has chosen for it; only a trainer whose turn it is has one.
const sideBlock = (
  title: string, team: BattlePokemon[], prefix: string, floats: Float[],
  choosing?: { as: Field; at: number },
): string =>
  `<div class="side"><h2>${esc(title)}</h2>` +
  team.map((p, i) => mon(p, prefix, i, {
    floats,
    name: p.name,
    choice: choosing && MAY_FILL[choosing.as](p)
      ? { as: choosing.as, selected: choosing.at === i }
      : undefined,
  })).join('') +
  `</div>`

// HATEOAS: the server does not render a control the trainer may not use, so
// there is no client-side copy of the turn rules to drift from them.
function pick(b: Battle, mine: Side, theirs: Side, sel: Turn): string {
  const attacker = mine.team[sel.attacker]
  if (!attacker || !MAY_FILL.attacker(attacker)) return ''

  const moves = attacker.moves.map((m, i) => {
    // A move the server disabled is omitted with the reason stated, not
    // greyed: "disabled this turn" is information a tooltip would hide. A move
    // it gave no verdict on is not offered, and no reason is invented for it.
    if (!moveUsable(attacker, i)) {
      return attacker.usableMoves?.[i] === false
        ? `<span class="move-off">${esc(m.name)} <small>disabled this turn</small></span>`
        : ''
    }
    return `<label class="movebtn${sel.move === i ? ' sel' : ''}" id="move-${i}">` +
      `<input type="radio" name="move" value="${i}" form="turn" class="sr-only"` +
      `${sel.move === i ? ' checked' : ''}>` +
      `${esc(m.name)} <span style="opacity:.6">${m.power || '—'}</span></label>`
  }).join('')

  // The button sends the turn as selected, so it is rendered only when the
  // server allows every part of it; otherwise the board says what is missing.
  const target = theirs.team[sel.target]
  let commit: string
  if (!target || !MAY_FILL.target(target)) {
    commit = `<span class="move-off">nothing can be attacked</span>`
  } else if (!moveUsable(attacker, sel.move)) {
    commit = `<span class="move-off">no move can be used</span>`
  } else {
    commit = `<button id="go" type="submit" form="turn">attack ${esc(target.name)}</button>`
  }

  // Every wrapper needs an id or morph rebuilds the subtree and detaches the
  // attack button; a click landing mid-poll would then be lost.
  return `<div class="pick" id="pick">` +
    `<strong id="pick-who">${esc(attacker.name)}</strong> uses…` +
    `<div class="moves" id="moves">${moves}</div>` +
    `<div class="commit" id="commit">${commit}</div>` +
    `</div>`
}

export type Turn = { attacker: number; move: number; target: number }

// The board pre-selects only a turn the server would accept. A choice the
// server no longer allows (fainted, disabled, or the 0 a fresh page starts
// from) gives way to the first it does, so attacking without choosing works.
function legalTurn(sel: Turn, mine: Side, theirs: Side): Turn {
  // `at` if it is allowed, else the first index that is. If none is, `at`
  // stands, and pick() renders nothing for an attacker that may not act.
  const keepOrFirst = (at: number, n: number, ok: (i: number) => boolean) => {
    if (ok(at)) return at
    for (let i = 0; i < n; i++) if (ok(i)) return i
    return at
  }
  const allowedOrFirst = (team: BattlePokemon[], field: Field, at: number) =>
    keepOrFirst(at, team.length, (i) => team[i] !== undefined && MAY_FILL[field](team[i]))

  const attacker = allowedOrFirst(mine.team, 'attacker', sel.attacker)
  const target = allowedOrFirst(theirs.team, 'target', sel.target)
  const a = mine.team[attacker]
  const move = a ? keepOrFirst(sel.move, a.moves.length, (i) => moveUsable(a, i)) : sel.move
  return { attacker, move, target }
}

export const sideFor = (b: Battle, me: string): { mine: Side; theirs: Side } | null => {
  const i = b.sides.findIndex((s) => s.trainer === me)
  if (i === -1 || b.sides.length < 2) return null
  return { mine: b.sides[i], theirs: b.sides[1 - i] }
}

function spectating(b: Battle, floats: Float[], prefix: (si: number) => string): string {
  const joinable = b.status === 'waiting' && b.sides.length < 2
  const head = joinable
    ? 'this battle is waiting for an opponent'
    : `watching ${b.sides.map((s) => s.trainer).join(' vs ')}`

  return statusLine('theirs', head) +
    b.sides.map((side, si) =>
      sideBlock(side.trainer, side.team, prefix(si), floats)).join('') +
    log(b, '') +
    (joinable
      ? `<div class="pick" id="pick"><a class="btn" href="/?join=${encodeURIComponent(b.id)}">` +
        `pick your team →</a></div>`
      : '')
}

// Three requests redraw the board, and all three sync on #board, so none of
// them can land after one sent later and morph an older board back in:
//  - Choosing (`change`, on the board itself) fetches the board with the new
//    choice and replaces whatever is in flight. Until it answers, the attack
//    button still names the old choice, so it is disabled meanwhile. If that
//    request fails, htmx enables the button again, still naming the old
//    choice: an attack then sends the radio's new one, and the next poll
//    brings the label up to date.
//  - The poll sits on its own element so it can yield: a tick while anything
//    is in flight is dropped. It never cancels a choice or a turn, and an
//    answer slower than the interval still lands.
//  - The turn (the form in battlePage) replaces whatever is in flight.
// Each of them says for itself how its answer becomes the board (INTO_BOARD).
// hx-disinherit on the board stops htmx's closest-attribute lookups there,
// for the board's settings and for any above it (target, swap, sync, include,
// disabled-elt, confirm and the like), so a setting meant for choosing, such
// as disabling the button, cannot reach a request sent every second. It does
// not stop hx-ext, hx-request, hx-vals, hx-vars or hx-headers, which htmx
// merges from every ancestor: one of those put on the board is sent by the
// poll too. The board and the poll send the turn form, and
// the form sends itself, so the selection round-trips: morph forces `checked`
// to match server markup, so client-only state would be reset.
// ignoreActiveValue keeps morph from clobbering the value the user is typing
// into a focused input. Polling control lives inside the fragment it swaps,
// so a board that should stop polling simply comes back without it.

// How long the server may spend answering for the board or a turn, every API
// call and retry included: routes.ts gives each request this deadline, then
// renders a board that says it is retrying. Long enough for the API client's
// retries against an API that refuses connections, which take about 3s.
export const ANSWER_WITHIN_MS = 10_000

// Because the poll yields to whatever is in flight, a request that is never
// answered would hold back every poll after it. So each gives up, though not
// before the server's answer: the browser waits out the server's deadline and
// a margin for the answer to arrive.
const GIVE_UP = ` hx-request='{"timeout":${ANSWER_WITHIN_MS + 5_000}}'`

// How an answer becomes the board. Each requester names all of it, so each
// reads whole on its own element; the turn form, outside the board, would
// otherwise find no morph extension.
const INTO_BOARD =
  ` hx-target="#board" hx-ext="morph" hx-swap="morph:{ignoreActiveValue:true}"${GIVE_UP}`

const redrawOnChoice = (url: string): string =>
  ` hx-get="${url}" hx-trigger="change" hx-sync="this:replace" hx-include="#turn"` +
  ` hx-disabled-elt="#go"${INTO_BOARD}`

const poll = (url: string): string =>
  `<i id="poll" hidden hx-get="${url}" hx-trigger="every 1s [!document.hidden]"` +
  ` hx-sync="#board:drop" hx-include="#turn"${INTO_BOARD}></i>`

const boardUrl = (id: string): string => `/battle/${encodeURIComponent(id)}/board`

// A board that is still being played or watched: it carries every request
// that redraws it, the poll among them.
const liveBoard = (id: string, inside: string): string =>
  `<div class="board" id="board" hx-disinherit="*"${redrawOnChoice(boardUrl(id))}>` +
  `${poll(boardUrl(id))}${inside}</div>`

export function board(
  { b, me, sel, rejected, now }:
  { b: Battle; me: string; sel: Turn; rejected: string; now?: number },
): string {
  observe(b, now)
  // One decision names every side on this board, its floats included: the
  // viewer's side, or -1 whenever the board is a watching one.
  const sides = sideFor(b, me)
  const viewer = sides ? b.sides.indexOf(sides.mine) : -1
  const prefix = (si: number) => slotPrefix(si, viewer)
  const floats = floatsFor(b, viewer, now)

  const won = b.status === 'finished' && b.winner === me
  const around = (inside: string) => b.status !== 'finished'
    ? liveBoard(b.id, inside)
    : `<div class="board${won ? ' won' : ''}" id="board">${inside}</div>`

  if (!sides) return around(spectating(b, floats, prefix))

  const { mine, theirs } = sides
  const myTurn = b.status === 'active' && b.turn === me
  const turn = myTurn ? legalTurn(sel, mine, theirs) : sel

  return around(
    banner(b, me, myTurn) +
    sideBlock(theirs.trainer, theirs.team, prefix(b.sides.indexOf(theirs)), floats,
      myTurn ? { as: 'target', at: turn.target } : undefined) +
    sideBlock('you', mine.team, prefix(viewer), floats,
      myTurn ? { as: 'attacker', at: turn.attacker } : undefined) +
    (myTurn ? pick(b, mine, theirs, turn) : '') +
    log(b, rejected))
}

// The turn form lives in the page, not the polled board fragment. The radios
// inside the board reference it by `form="turn"` (HTML allows cross-document).
// The turn replaces any board request in flight, so nothing sent before it
// lands after it. Its controls are disabled while it is in flight: a choice
// would replace it in turn, and a second attack would be refused. Without
// INTO_BOARD's morph the swap would fall back to innerHTML and put a second
// board inside the first.
export function battlePage(
  { id, trainer, first }: { id: string; trainer: string; first: string },
): string {
  return `<!doctype html>
<html lang="en"><head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Battle · Pokedex</title>
<style>${BATTLE_CSS}</style>
</head>
<body>
  <h1>Battle</h1>
  <p class="sub">you are <strong>${esc(trainer)}</strong> · battle <code>${esc(id)}</code> ·
     <a href="/">back to the pokedex</a></p>
  <form id="turn" hx-post="/battle/${encodeURIComponent(id)}/turn"
        hx-sync="#board:replace" hx-disabled-elt="[form=turn]"${INTO_BOARD}></form>
  ${first}
<script src="${HTMX.url}"></script>
<script src="${MORPH.url}"></script>
<script src="${PAGE_JS.url}"></script>
</body></html>`
}

// The board while the server cannot get the battle from the API. It keeps
// polling, so it comes back by itself once the API answers again. It shows
// no sides, so no radios hold the trainer's choice: it carries the choice
// for the turn form instead, and the poll sends it back. Answering a turn,
// it also says why the turn did not go.
export const retryingBoard = (
  { id, message, sel, rejected }: { id: string; message: string; sel: Turn; rejected: string },
): string =>
  liveBoard(id, statusLine('theirs', message) + keptChoice(sel) +
    (rejected ? `<div class="log" id="log">${rejection(rejected)}</div>` : ''))

const keptChoice = (sel: Turn): string =>
  Object.entries(sel).map(([field, at]) =>
    `<input type="hidden" form="turn" name="${field}" value="${at}">`).join('')

// No hx-trigger, so polling stops via absence-of-control, not a client counter.
export const goneBoard = (message: string): string =>
  `<div class="board" id="board">` +
  statusLine('over', message) +
  `<p class="sub"><a href="/battle">back to the lobby</a></p></div>`
