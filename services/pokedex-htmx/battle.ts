import type { Battle, BattlePokemon, Side } from '@christopherscot/pokedex-client'

import { HTMX, MORPH, PAGE_JS } from './assets.ts'
import { BATTLE_CSS } from './css.ts'
import { colour, esc } from './types.ts'


// Match the 2.4s floatUp animation in css.ts. A stable ID keeps each
// damage number moving across polls.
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
    // Keep timestamps for the full animation. Discarding one early
    // can make an older damage number look new.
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

export function floatsFor(b: Battle, mineIdx: number, now = Date.now()): Float[] {
  const out: Float[] = []
  b.log.forEach((e, i) => {
    if (e.damage === undefined || e.damage === null || !e.target) return
    if (now - bornAt(b.id, i, now) >= LIFE_MS) return
    for (const [si, side] of b.sides.entries()) {
      const at = side.team.findIndex((p) => p.name === e.target)
      if (at < 0) continue
      const band = effectBand(e.effectiveness)
      const slot = `${si === mineIdx ? 'me' : 'them'}-${at}`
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

// Use the API's flags for each role. Omit the choice if the flag
// is missing. A Pokémon that hasn't fainted can still be ineligible.
const ROLE = {
  me: { field: 'attacker', allows: (p: BattlePokemon) => p.canAct === true },
  them: { field: 'target', allows: (p: BattlePokemon) => p.canBeTargeted === true },
} as const satisfies Record<string, { field: keyof Turn; allows: (p: BattlePokemon) => boolean }>

type SideKey = keyof typeof ROLE

// A missing usableMoves entry also rules out that move.
const moveUsable = (p: BattlePokemon, i: number): boolean =>
  i < p.moves.length && p.usableMoves?.[i] === true

// Stable IDs let idiomorph reuse the HP bar and damage numbers across polls.
export function mon(
  p: BattlePokemon, side: SideKey, i: number,
  { floats, selectable, selected, name }:
  { floats: Float[]; selectable: boolean; selected: boolean; name?: string },
): string {
  const slot = `${side}-${i}`
  const pct = p.maxHp > 0 ? Math.max(0, (p.hp / p.maxHp) * 100) : 0
  const mine = floats.filter((f) => f.slot === slot)

  // Keep the hit class unchanged during the animation so a poll
  // doesn't restart the shake.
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

  if (!selectable) {
    return `<div class="${cls}" id="mon-${slot}" data-slot="${slot}">${inner}</div>`
  }
  // Idiomorph can reset the live radio selection to match the markup.
  // Render checked on each poll and link the radio to the outer turn form.
  const field = ROLE[side].field
  return `<label class="${cls}" id="mon-${slot}" data-slot="${slot}"` +
    `${selected ? ' style="outline:2px solid #6d5ae0"' : ''}>` +
    `<input type="radio" name="${field}" value="${i}" id="pick-${slot}" class="sr-only"` +
    ` form="turn"${selected ? ' checked' : ''}` +
    `${name ? ` aria-label="${esc(name)}"` : ''}>${inner}</label>`
}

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
  // Preserve the live region when the turn changes.
  return `<div class="banner ${cls}" id="banner" role="status" aria-live="polite"` +
    ` aria-atomic="true">${esc(text)}</div>`
}

function log(b: Battle, rejected: string): string {
  const lines = b.log.slice(-8).map((e) => {
    const band = effectBand(e.effectiveness)
    return `<div${band === 'normal' ? '' : ` class="${band}"`}>${esc(e.text)}</div>`
  }).join('')
  return `<div class="log" id="log">${lines}` +
    `${rejected ? `<div class="weak">${esc(rejected)}</div>` : ''}</div>`
}

const sideBlock = (
  title: string, team: BattlePokemon[], side: SideKey,
  floats: Float[], selectable: boolean, selectedAt: number,
): string =>
  `<div class="side"><h2>${esc(title)}</h2>` +
  team.map((p, i) => mon(p, side, i, {
    floats,
    selectable: selectable && ROLE[side].allows(p),
    selected: selectedAt === i,
    name: p.name,
  })).join('') +
  `</div>`

// Render move controls for the selected attacker on the player's turn.
function pick(b: Battle, mine: Side, theirs: Side, sel: Turn): string {
  const attacker = mine.team[sel.attacker]
  if (!attacker || !ROLE.me.allows(attacker)) return ''

  const moves = attacker.moves.map((m, i) => {
    // Show "disabled this turn" only when the API says false.
    // Omit moves with no usableMoves entry.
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

  // Offer the attack button only when the move and target are valid.
  const target = theirs.team[sel.target]
  let commit: string
  if (!target || !ROLE.them.allows(target)) {
    commit = `<span class="move-off">nothing can be attacked</span>`
  } else if (!moveUsable(attacker, sel.move)) {
    commit = `<span class="move-off">no move can be used</span>`
  } else {
    commit = `<button id="go" type="submit" form="turn">attack ${esc(target.name)}</button>`
  }

  // Keep IDs on the wrappers so a poll can reuse the attack button
  // and preserve a click in progress.
  return `<div class="pick" id="pick">` +
    `<strong id="pick-who">${esc(attacker.name)}</strong> uses…` +
    `<div class="moves" id="moves">${moves}</div>` +
    `<div class="commit" id="commit">${commit}</div>` +
    `</div>`
}

export type Turn = { attacker: number; move: number; target: number }

// Keep valid choices across polls. Replace each invalid choice with
// the first option the API allows, even if the lead has fainted.
function legalTurn(sel: Turn, mine: Side, theirs: Side): Turn {
  // Leave the index alone when nothing qualifies. pick hides the
  // attack button if any choice is unavailable.
  const keepOrFirst = (at: number, n: number, ok: (i: number) => boolean) => {
    if (ok(at)) return at
    for (let i = 0; i < n; i++) if (ok(i)) return i
    return at
  }
  const choice = (team: BattlePokemon[], side: SideKey, at: number) =>
    keepOrFirst(at, team.length, (i) => team[i] !== undefined && ROLE[side].allows(team[i]))

  const attacker = choice(mine.team, 'me', sel.attacker)
  const target = choice(theirs.team, 'them', sel.target)
  const a = mine.team[attacker]
  const move = a ? keepOrFirst(sel.move, a.moves.length, (i) => moveUsable(a, i)) : sel.move
  return { attacker, move, target }
}

export const sideFor = (b: Battle, me: string): { mine: Side; theirs: Side } | null => {
  const i = b.sides.findIndex((s) => s.trainer === me)
  if (i === -1 || b.sides.length < 2) return null
  return { mine: b.sides[i], theirs: b.sides[1 - i] }
}

function spectating(b: Battle, floats: Float[]): string {
  const joinable = b.status === 'waiting' && b.sides.length < 2
  const head = joinable
    ? 'this battle is waiting for an opponent'
    : `watching ${b.sides.map((s) => s.trainer).join(' vs ')}`

  return `<div class="banner theirs" id="banner" role="status" aria-live="polite">${esc(head)}</div>` +
    b.sides.map((side) =>
      sideBlock(side.trainer, side.team, 'them', floats, false, -1)).join('') +
    (joinable
      ? `<div class="pick" id="pick"><a class="btn" href="/?join=${encodeURIComponent(b.id)}">` +
        `pick your team →</a></div>`
      : '')
}

// The board carries its own trigger. Finished boards omit it.
// Include the turn form so polls preserve the selected radio buttons.
// A new poll replaces any unfinished one to keep requests from piling up.
const POLL =
  ` hx-get="{url}" hx-trigger="every 1s [!document.hidden]"` +
  ` hx-sync="this:replace" hx-swap="morph:{ignoreActiveValue:true}"` +
  ` hx-include="#turn" hx-target="this"`

export function board(
  { b, me, sel, rejected, now }:
  { b: Battle; me: string; sel: Turn; rejected: string; now?: number },
): string {
  observe(b, now)
  const mineIdx = b.sides.findIndex((s) => s.trainer === me)
  const floats = floatsFor(b, mineIdx, now)
  const sides = sideFor(b, me)

  const poll = b.status === 'finished'
    ? ''
    : POLL.replace('{url}', `/battle/${encodeURIComponent(b.id)}/board`)

  const won = b.status === 'finished' && b.winner === me
  const open = `<div class="board${won ? ' won' : ''}" id="board" hx-ext="morph"${poll}>`

  if (!sides) return open + spectating(b, floats) + `</div>`

  const { mine, theirs } = sides
  const myTurn = b.status === 'active' && b.turn === me
  const turn = myTurn ? legalTurn(sel, mine, theirs) : sel

  return open +
    banner(b, me, myTurn) +
    sideBlock(theirs.trainer, theirs.team, 'them', floats, myTurn, turn.target) +
    sideBlock('you', mine.team, 'me', floats, myTurn, turn.attacker) +
    (myTurn ? pick(b, mine, theirs, turn) : '') +
    log(b, rejected) +
    `</div>`
}

// Keep the form outside the polled board. Its radio buttons and submit
// button link to it with form="turn".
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
        hx-target="#board" hx-swap="morph:{ignoreActiveValue:true}"></form>
  ${first}
<script src="${HTMX.url}"></script>
<script src="${MORPH.url}"></script>
<script src="${PAGE_JS.url}"></script>
</body></html>`
}

// Omit the trigger to stop polling after an error.
export const goneBoard = (message: string): string =>
  `<div class="board" id="board">` +
  `<div class="banner over" id="banner" role="status">${esc(message)}</div>` +
  `<p class="sub"><a href="/battle">back to the lobby</a></p></div>`
