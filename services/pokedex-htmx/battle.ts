import type { Battle, BattlePokemon, Side } from '@christopherscot/pokedex-client'

import { HTMX, MORPH, PAGE_JS } from './assets.ts'
import { BATTLE_CSS } from './css.ts'
import { colour, esc } from './types.ts'


// Match the floatUp duration in css.ts.
export const LIFE_MS = 2400

export const effectBand = (e: number | null | undefined): string => {
  if (e === undefined || e === null) return 'normal'
  if (e === 0) return 'immune'
  if (e >= 2) return 'super'
  if (e < 1) return 'weak'
  return 'normal'
}

export type Float = { id: string; slot: string; text: string; band: string }

// Log entries have no timestamp. Record when this process first sees
// each log length so viewers share the same animation timing.
type Seen = { at: number; logLength: number }

const seen = new Map<string, Seen[]>()

export function observe(b: Battle, now = Date.now()): void {
  let history = seen.get(b.id) ?? []

  // A shorter log may belong to a new battle with the same ID.
  if (history.length && history[history.length - 1].logLength > b.log.length) {
    history = []
  }

  if (!history.some((h) => h.logLength >= b.log.length)) {
    history.push({ at: now, logLength: b.log.length })
    // Expiring a timestamp too soon can replay an old hit.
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

// Trainers see me/them. A spectator (viewer = -1) needs a distinct
// prefix for each side so idiomorph can match the cards and damage numbers.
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

// Require an explicit role flag. A conscious Pokémon can still be ineligible.
const MAY_FILL = {
  attacker: (p: BattlePokemon) => p.canAct === true,
  target: (p: BattlePokemon) => p.canBeTargeted === true,
} as const satisfies Partial<Record<keyof Turn, (p: BattlePokemon) => boolean>>

type Field = keyof typeof MAY_FILL

// Omit choice to render a card without a radio button.
type Choice = { as: Field; selected: boolean }

const moveUsable = (p: BattlePokemon, i: number): boolean =>
  i < p.moves.length && p.usableMoves?.[i] === true

// Stable IDs let idiomorph reuse the HP bar and damage numbers across polls.
export function mon(
  p: BattlePokemon, prefix: string, i: number,
  { floats, name, choice }:
  { floats: Float[]; name?: string; choice?: Choice },
): string {
  const slot = `${prefix}-${i}`
  const pct = p.maxHp > 0 ? Math.max(0, (p.hp / p.maxHp) * 100) : 0
  const mine = floats.filter((f) => f.slot === slot)

  // Changing the hit class during a poll would restart the shake.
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
  // Idiomorph resets each radio to match the markup, so render checked
  // on every poll.
  const { as, selected } = choice
  return `<label class="${cls}" id="mon-${slot}" data-slot="${slot}"` +
    `${selected ? ' style="outline:2px solid #6d5ae0"' : ''}>` +
    `<input type="radio" name="${as}" value="${i}" id="pick-${slot}" class="sr-only"` +
    ` form="turn"${selected ? ' checked' : ''}` +
    `${name ? ` aria-label="${esc(name)}"` : ''}>${inner}</label>`
}

// Keep the same live region across updates so screen readers can announce
// the new status.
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

const rejection = (rejected: string): string =>
  rejected ? `<div class="weak">${esc(rejected)}</div>` : ''

function log(b: Battle, rejected: string): string {
  const lines = b.log.slice(-8).map((e) => {
    const band = effectBand(e.effectiveness)
    return `<div${band === 'normal' ? '' : ` class="${band}"`}>${esc(e.text)}</div>`
  }).join('')
  return `<div class="log" id="log">${lines}${rejection(rejected)}</div>`
}

// Only the trainer taking a turn gets a choice of attackers and targets.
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

function pick(b: Battle, mine: Side, theirs: Side, sel: Turn): string {
  const attacker = mine.team[sel.attacker]
  if (!attacker || !MAY_FILL.attacker(attacker)) return ''

  const moves = attacker.moves.map((m, i) => {
    // An absent entry hides the move. Explicit false displays it as disabled.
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

  const target = theirs.team[sel.target]
  let commit: string
  if (!target || !MAY_FILL.target(target)) {
    commit = `<span class="move-off">nothing can be attacked</span>`
  } else if (!moveUsable(attacker, sel.move)) {
    commit = `<span class="move-off">no move can be used</span>`
  } else {
    commit = `<button id="go" type="submit" form="turn">attack ${esc(target.name)}</button>`
  }

  // Stable wrapper IDs keep the attack button under a pending click.
  return `<div class="pick" id="pick">` +
    `<strong id="pick-who">${esc(attacker.name)}</strong> uses…` +
    `<div class="moves" id="moves">${moves}</div>` +
    `<div class="commit" id="commit">${commit}</div>` +
    `</div>`
}

export type Turn = { attacker: number; move: number; target: number }

// Keep valid picks across polls. The first eligible slot can change after a
// knockout.
function legalTurn(sel: Turn, mine: Side, theirs: Side): Turn {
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

// Choices and turns replace pending requests on #board. Polls skip busy
// ticks, so even a poll slower than one second can finish.
// A choice disables the attack button while htmx updates its label. If
// the request fails, the label can still name the old target until the
// next poll. An attack sends the newly checked radio in either case.
//
// hx-disinherit stops the poll from inheriting hx-disabled-elt and other
// attributes htmx looks up on the nearest ancestor. htmx still merges
// hx-ext, hx-request, hx-vals, hx-vars and hx-headers across ancestors.
//
// Share one deadline across API calls and retries for each board request
// or turn.
export const ANSWER_WITHIN_MS = 10_000

// A hung request blocks later polls. Allow five seconds for the server's
// response to arrive after its deadline, then let polling resume.
const GIVE_UP = ` hx-request='{"timeout":${ANSWER_WITHIN_MS + 5_000}}'`

// The turn form sits outside #board and needs its own morph extension.
// Without it htmx nests a second board inside the first. ignoreActiveValue
// preserves edits to the focused input.
const INTO_BOARD =
  ` hx-target="#board" hx-ext="morph" hx-swap="morph:{ignoreActiveValue:true}"${GIVE_UP}`

const redrawOnChoice = (url: string): string =>
  ` hx-get="${url}" hx-trigger="change" hx-sync="this:replace" hx-include="#turn"` +
  ` hx-disabled-elt="#go"${INTO_BOARD}`

const poll = (url: string): string =>
  `<i id="poll" hidden hx-get="${url}" hx-trigger="every 1s [!document.hidden]"` +
  ` hx-sync="#board:drop" hx-include="#turn"${INTO_BOARD}></i>`

const boardUrl = (id: string): string => `/battle/${encodeURIComponent(id)}/board`

// Finished and missing battles omit the poll element.
const liveBoard = (id: string, inside: string): string =>
  `<div class="board" id="board" hx-disinherit="*"${redrawOnChoice(boardUrl(id))}>` +
  `${poll(boardUrl(id))}${inside}</div>`

export function board(
  { b, me, sel, rejected, now }:
  { b: Battle; me: string; sel: Turn; rejected: string; now?: number },
): string {
  observe(b, now)
  // A waiting host also sees the spectator layout until the opponent joins.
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

// Keep the form outside the board so a poll cannot replace it mid-submit.
// Disable its controls during a turn to prevent a new choice from cancelling
// the request or a second click from submitting it again.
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

// Without the teams there are no radios to carry the selection. Hidden
// inputs preserve it for the next poll while the API is unavailable.
export const retryingBoard = (
  { id, message, sel, rejected }: { id: string; message: string; sel: Turn; rejected: string },
): string =>
  liveBoard(id, statusLine('theirs', message) + keptChoice(sel) +
    (rejected ? `<div class="log" id="log">${rejection(rejected)}</div>` : ''))

const keptChoice = (sel: Turn): string =>
  Object.entries(sel).map(([field, at]) =>
    `<input type="hidden" form="turn" name="${field}" value="${at}">`).join('')

export const goneBoard = (message: string): string =>
  `<div class="board" id="board">` +
  statusLine('over', message) +
  `<p class="sub"><a href="/battle">back to the lobby</a></p></div>`
