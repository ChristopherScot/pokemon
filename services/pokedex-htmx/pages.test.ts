import test, { after } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

import { app } from './server.ts'
import { ANSWER_WITHIN_MS, board, battlePage, goneBoard, retryingBoard } from './battle.ts'
import { downloadsFooter, pickLinks } from './downloads.ts'
import { lobbyPage, waitingList } from './lobby.ts'
import { turnRadios } from './testing.ts'
import { card, filters, grid, page, readyAction, teamSlots, url, type Ctx } from './pokedex.ts'

const move = (name: string, type: string, power: number) => ({
  name, type, power, description: '', effect: '', pp: 15, damageClass: 'special',
})

after(() => app.close())

const mon = (name: string, id = 1) => ({
  id, name, description: '', genus: '', types: ['electric'],
  height: 4, weight: 60, sprite: `/${name}.png`,
  moves: [move('thunderbolt', 'electric', 90)],
})

const ctx = (over: Partial<Ctx> = {}): Ctx => ({
  pokemon: [mon('pikachu', 25), mon('onix', 95), mon('gengar', 94), mon('mew', 151)],
  types: [{ name: 'electric', count: 9 }],
  active: '', join: '', team: [], sprites: {}, resume: '',
  ...over,
})

test('the team is hidden inputs, not a session', () => {
  const html = teamSlots(ctx({ team: ['pikachu'] }))
  assert.match(html, /<input type="hidden" name="team" value="pikachu">/)
})

test('an empty slot offers a random pick', () => {
  const html = teamSlots(ctx())
  assert.equal(html.match(/slot-empty/g)?.length, 3)
})

test('a full team disables the cards that are not on it', () => {
  const full = ctx({ team: ['pikachu', 'onix', 'gengar'] })
  assert.match(card(mon('mew', 151), full), / disabled/)
  assert.doesNotMatch(card(mon('pikachu', 25), full), / disabled/)
})

test('a picked card says so, for a screen reader too', () => {
  const html = card(mon('pikachu', 25), ctx({ team: ['pikachu'] }))
  assert.match(html, /class="card picked"/)
  assert.match(html, /aria-pressed="true"/)
})

test('a filter link carries the join id and the team', () => {
  const link = url({ active: 'water', join: 'abc', team: ['pikachu', 'onix'] })
  assert.match(link, /type=water/)
  assert.match(link, /join=abc/)
  assert.match(link, /team=pikachu&team=onix/)
})

test('the page posts to join when joining, and to open otherwise', () => {
  assert.match(page(ctx({ join: 'abc' })), /hx-post="\/battle\/abc\/join"/)
  assert.match(page(ctx()), /hx-post="\/battle\/open"/)
  assert.match(page(ctx({ join: 'abc' })), /Join battle/)
  assert.match(page(ctx()), /Ready to battle/)
})

test('a battle in progress offers a way back to it', () => {
  assert.match(page(ctx({ resume: 'xyz' })), /href="\/battle\/xyz"/)
  assert.doesNotMatch(page(ctx({ resume: 'xyz', join: 'xyz' })), /back to it/)
})

test('the grid carries every pokemon the server returned', () => {
  assert.equal(grid(ctx()).match(/class="card/g)?.length, 4)
})

// Shaped like the API's answer, with the verdicts set the way toAPI sets
// them (services/pokedex/battle.go): only the side to move can act, only the
// other side can be targeted, and a fainted pokemon can do neither. A verdict
// a caller passes in is kept.
const battle = (over: Record<string, unknown> = {}) => {
  const b = ({
    id: 'b1', status: 'active', version: 1, turn: 'ash',
    sides: [
      { trainer: 'ash', team: [{ name: 'pikachu', types: ['electric'], hp: 8, maxHp: 10, fainted: false, sprite: '/p.png', moves: [move('thunderbolt', 'electric', 90), move('tackle', 'normal', 40)] }] },
      { trainer: 'misty', team: [{ name: 'staryu', types: ['water'], hp: 10, maxHp: 10, fainted: false, sprite: '/s.png', moves: [move('bubble', 'water', 40)] }] },
    ],
    log: [],
    ...over,
  }) as unknown as Parameters<typeof board>[0]['b']
  for (const s of b.sides) {
    const toMove = b.status === 'active' && s.trainer === b.turn
    for (const p of s.team) {
      p.canAct ??= toMove && !p.fainted
      p.canBeTargeted ??= !toMove && !p.fainted
      p.usableMoves ??= p.moves.map(() => true)
    }
  }
  return b
}

// Captured from GET /battles/{id} on the real API: ash's turn, after both
// leads (ash's rattata, misty's weedle) have fainted.
// testdata/capture-leads-fainted.mjs captures it again.
const leadsFainted = () => JSON.parse(readFileSync(
  new URL('./testdata/leads-fainted.json', import.meta.url), 'utf8')) as Parameters<typeof board>[0]['b']

const offered = (html: string, name: string) =>
  turnRadios(html).filter((r) => r.name === name).map((r) => r.value)
const checked = (html: string, name: string) =>
  turnRadios(html).filter((r) => r.name === name && r.checked).map((r) => r.value)

const ZERO = { attacker: 0, move: 0, target: 0 }

test('every element morph must match carries a stable id', () => {
  const html = board({ b: battle(), me: 'ash', sel: ZERO, rejected: '' })
  for (const id of ['id="board"', 'id="banner"', 'id="hp-me-0"', 'id="hp-them-0"',
                    'id="mon-me-0"', 'id="mon-them-0"', 'id="log"']) {
    assert.ok(html.includes(id), `missing ${id}`)
  }
})

test('the board polls with the morph swap, and pauses on a hidden tab', () => {
  const html = board({ b: battle(), me: 'ash', sel: ZERO, rejected: '' })
  assert.match(html, /hx-trigger="every 1s \[!document\.hidden\]"/)
  assert.match(html, /hx-swap="morph:\{ignoreActiveValue:true\}"/)
})

// The opening tag of the element with this id.
const tag = (html: string, id: string) => html.match(new RegExp(`<[^>]*\\sid="${id}"[^>]*>`))?.[0] ?? ''

// How long a requester's browser waits for an answer, in ms; 0 for never.
const givesUpAfter = (t: string) => Number(t.match(/hx-request='\{"timeout":(\d+)\}'/)?.[1] ?? 0)

// The races themselves are e2e/journey.js's; this pins the markup they need.
test('a choice replaces any board request in flight, and the poll yields to it', () => {
  const html = board({ b: battle(), me: 'ash', sel: ZERO, rejected: '' })
  const own = tag(html, 'board'), poll = tag(html, 'poll')
  assert.match(own, /hx-trigger="change"/)
  assert.match(own, /hx-sync="this:replace"/)
  assert.match(own, /hx-disabled-elt="#go"/, 'the button waits for the board to name the choice')
  assert.match(poll, /hx-trigger="every 1s \[!document\.hidden\]"/)
  assert.match(poll, /hx-sync="#board:drop"/)
  assert.match(own, /hx-disinherit="\*"/, 'the poll looks up none of the board\'s settings, so it does not disable the button')
  for (const [who, t] of [['the board', own], ['the poll', poll]]) {
    assert.match(t, /hx-target="#board"/, `${who} names its target`)
    assert.match(t, /hx-ext="morph"/, `${who} names the morph extension`)
    assert.match(t, /hx-include="#turn"/, `${who} sends the selection`)
  }
  for (const [who, t] of [['the board', own], ['the poll', poll]]) {
    assert.ok(givesUpAfter(t) > ANSWER_WITHIN_MS,
      `${who} gives up on an answer, but only after the server's deadline: ${givesUpAfter(t)}ms`)
  }
})

test('the turn replaces any board request in flight, and morphs the board', () => {
  const form = tag(battlePage({ id: 'b1', trainer: 'ash', first: '' }), 'turn')
  assert.match(form, /hx-sync="#board:replace"/)
  assert.match(form, /hx-disabled-elt="\[form=turn\]"/)
  assert.match(form, /hx-ext="morph"/, 'without it the swap falls back to innerHTML')
  assert.ok(givesUpAfter(form) > ANSWER_WITHIN_MS, `gives up after ${givesUpAfter(form)}ms`)
})

test('a finished battle stops polling by not rendering the trigger', () => {
  const html = board({ b: battle({ status: 'finished', winner: 'ash' }), me: 'ash', sel: ZERO, rejected: '' })
  assert.doesNotMatch(html, /hx-trigger/)
  assert.match(html, /you win/)
})

test('a move disabled this turn is omitted, and the reason stated', () => {
  const b = battle()
  b.sides[0].team[0].usableMoves = [false, true]
  const html = board({ b, me: 'ash', sel: ZERO, rejected: '' })
  assert.match(html, /disabled this turn/)
  assert.doesNotMatch(html, /<input type="radio" name="move" value="0"/)
  assert.match(html, /<input type="radio" name="move" value="1"/)
})

test('a disabled move is never the one pre-selected', () => {
  const b = battle()
  b.sides[0].team[0].usableMoves = [false, true]
  const html = board({ b, me: 'ash', sel: ZERO, rejected: '' })
  assert.deepEqual(checked(html, 'move'), [1])
})

test('every pokemon the server says can be targeted is offered as a target', () => {
  const html = board({ b: leadsFainted(), me: 'ash', sel: ZERO, rejected: '' })
  assert.deepEqual(offered(html, 'target'), [1, 2])
})

test('targets come from the server\'s verdict, not from fainted', () => {
  const b = battle()
  b.sides[1].team[0].canBeTargeted = false
  const html = board({ b, me: 'ash', sel: ZERO, rejected: '' })
  assert.deepEqual(offered(html, 'attacker'), [0], 'the board offers choices at all')
  assert.doesNotMatch(html, /name="target"/)
  assert.doesNotMatch(html, /id="go"/)
})

// The board offers only what the server's verdicts allow, so a battle with
// a verdict missing offers nothing that verdict would decide. This fails if a
// fallback (fainted, disabledMove) ever stands in for one again.
test('without the server\'s verdict, nothing is offered', () => {
  const noRoles = battle()
  for (const s of noRoles.sides) for (const p of s.team) { delete p.canAct; delete p.canBeTargeted }
  const html = board({ b: noRoles, me: 'ash', sel: ZERO, rejected: '' })
  assert.doesNotMatch(html, /name="attacker"/)
  assert.doesNotMatch(html, /name="target"/)
  assert.doesNotMatch(html, /id="go"/)

  const noMoves = battle()
  for (const s of noMoves.sides) for (const p of s.team) delete p.usableMoves
  const unmoved = board({ b: noMoves, me: 'ash', sel: ZERO, rejected: '' })
  assert.doesNotMatch(unmoved, /name="move"/)
  assert.doesNotMatch(unmoved, /id="go"/)
  assert.doesNotMatch(unmoved, /disabled this turn/, 'no reason is invented')
})

test('a fainted lead is never pre-selected, on either side', () => {
  const html = board({ b: leadsFainted(), me: 'ash', sel: ZERO, rejected: '' })
  assert.deepEqual(checked(html, 'attacker'), [1])
  assert.deepEqual(checked(html, 'target'), [1])
  assert.match(html, /id="pick-who">pikachu</)
  assert.match(html, />attack psyduck<\/button>/)
})

test('a chosen target the server allows stays chosen', () => {
  const html = board({ b: leadsFainted(), me: 'ash', sel: { attacker: 2, move: 1, target: 2 }, rejected: '' })
  assert.deepEqual(checked(html, 'attacker'), [2])
  assert.deepEqual(checked(html, 'target'), [2])
  assert.match(html, />attack caterpie<\/button>/)
})

// Unequal indices, so a board that put the attacker's index on the target
// side, or the target's on the attacker side, fails here.
test('the attacker and the target are each read from their own field', () => {
  const html = board({ b: leadsFainted(), me: 'ash', sel: { attacker: 1, move: 0, target: 2 }, rejected: '' })
  assert.deepEqual(checked(html, 'attacker'), [1])
  assert.deepEqual(checked(html, 'target'), [2])
  assert.match(html, /id="pick-who">pikachu</)
  assert.match(html, />attack caterpie<\/button>/)
})

test('it is not your turn, so no controls are rendered at all', () => {
  const html = board({ b: battle({ turn: 'misty' }), me: 'ash', sel: ZERO, rejected: '' })
  assert.doesNotMatch(html, /id="pick"/)
  assert.doesNotMatch(html, /name="move"/)
  assert.match(html, /waiting on misty/)
})

test('an onlooker watches, and is offered no moves', () => {
  const html = board({ b: battle(), me: 'brock', sel: ZERO, rejected: '' })
  assert.match(html, /watching ash vs misty/)
  assert.doesNotMatch(html, /name="move"/)
})

// The board an onlooker polls, with a hit on misty's staryu still floating.
const watched = () => {
  const b = battle({ log: [{ turnNumber: 1, text: 'pikachu hit staryu', target: 'staryu', damage: 4 }] })
  return board({ b, me: 'brock', sel: ZERO, rejected: '', now: Date.now() })
}

test('an onlooker\'s board repeats no id, so morph can match every element', () => {
  const ids = [...watched().matchAll(/\sid="([^"]*)"/g)].map((m) => m[1])
  assert.deepEqual(ids.filter((x, i) => ids.indexOf(x) !== i), [])
})

test('an onlooker sees a hit on the side that took it, not in the same slot opposite', () => {
  const [ash, misty] = watched().split('<div class="side">').slice(1)
  assert.match(misty, /class="float/, 'the float is on staryu')
  assert.doesNotMatch(ash, /class="float/, 'and not on the pokemon opposite it')
  assert.doesNotMatch(ash, /class="mon[^"]* hit/, 'which does not shake either')
})

// A trainer whose battle has no opponent yet sees it as an onlooker does
// (sideFor finds no two sides), so a float must name their side that way too.
// A waiting battle has no damage today; the side names must agree regardless.
test('floats and the board name a side the same way, even for a trainer still waiting', () => {
  const b = battle({
    status: 'waiting', sides: [battle().sides[0]],
    log: [{ turnNumber: 1, text: 'pikachu was hit', target: 'pikachu', damage: 4 }],
  })
  const html = board({ b, me: 'ash', sel: ZERO, rejected: '', now: Date.now() })
  assert.match(html, /id="mon-side0-0"[^>]*>\s*<div class="float/)
})

test('an onlooker sees the battle log', () => {
  assert.match(watched(), /id="log"[^>]*>.*pikachu hit staryu/)
})

test('an open battle invites an onlooker to pick a team', () => {
  const b = battle({ status: 'waiting', sides: [battle().sides[0]] })
  const html = board({ b, me: 'brock', sel: ZERO, rejected: '' })
  assert.match(html, /\/\?join=b1/)
})

test('the selection the server rendered is the one that is checked', () => {
  const html = board({ b: battle(), me: 'ash', sel: { attacker: 0, move: 1, target: 0 }, rejected: '' })
  assert.match(html, /value="1"[^>]*checked/)
})

test('every board has the same status line, so a screen reader is told of each change', () => {
  const boards = {
    "a player's": board({ b: battle(), me: 'ash', sel: ZERO, rejected: '' }),
    "an onlooker's": board({ b: battle(), me: '', sel: ZERO, rejected: '' }),
    'a retrying': retryingBoard({ id: 'b1', message: 'retrying', sel: ZERO, rejected: '' }),
    'a gone': goneBoard('gone'),
  }
  for (const [which, html] of Object.entries(boards)) {
    for (const attr of ['role="status"', 'aria-live="polite"', 'aria-atomic="true"']) {
      assert.ok(tag(html, 'banner').includes(attr), `${which} board's status line has ${attr}`)
    }
  }
})

test('the turn form sits outside the polled region', () => {
  const html = battlePage({ id: 'b1', trainer: 'ash', first: '<div id="board"></div>' })
  assert.ok(html.indexOf('id="turn"') < html.indexOf('id="board"'))
})

test('a trainer name cannot break out of the markup', () => {
  const html = battlePage({ id: 'b1', trainer: '<script>alert(1)</script>', first: '' })
  assert.doesNotMatch(html, /<script>alert/)
  assert.match(html, /&lt;script&gt;/)
})

test('the waiting list keys its rows so unchanged ones are left alone', () => {
  const html = waitingList([{ battleId: 'abc', trainer: 'ash', team: ['pikachu'], createdAt: '2026-01-01T00:00:00Z' }])
  assert.match(html, /id="w-abc"/)
  assert.match(html, /hx-trigger="every 3s \[!document\.hidden\]"/)
})

test('the lobby always offers a way to re-register', () => {
  assert.match(lobbyPage({ me: { name: 'ash', token: 't' }, waiting: [] }), /not you\?/)
  assert.match(lobbyPage({ me: null, waiting: [] }), /id="reg-row"/)
})

test('downloads pick the newest release carrying an asset for this platform', () => {
  const releases = [
    { tag_name: 'v9', draft: true, assets: [{ name: 'pokedex-tui_darwin_arm64.tar.gz', browser_download_url: 'https://gh/draft' }] },
    { tag_name: 'v2', assets: [{ name: 'pokedex-tui_darwin_arm64.tar.gz', browser_download_url: 'https://gh/u2' }] },
    { tag_name: 'v1', assets: [{ name: 'pokedex-cli_darwin_arm64.tar.gz', browser_download_url: 'https://gh/u1' }] },
  ]
  const links = pickLinks(releases, 'darwin', 'arm64')
  assert.deepEqual(links.map((l) => l.url), ['https://gh/u2', 'https://gh/u1'])
  assert.deepEqual(links.map((l) => l.tag), ['v2', 'v1'])
})

test('an unknown platform gets no footer rather than a wrong one', async () => {
  assert.equal(await downloadsFooter('windows', 'amd64'), '')
  assert.equal(await downloadsFooter('darwin', 'sparc'), '')
})

test('github being unreachable hides the footer instead of failing the page', async () => {
  const boom = (() => Promise.reject(new Error('offline'))) as unknown as typeof fetch
  assert.equal(await downloadsFooter('darwin', 'arm64', boom), '')
})

test('the release list is fetched by the server, and HTML comes back', async () => {
  const stub = (async () => new Response(JSON.stringify([
    { tag_name: 'v3', assets: [{ name: 'pokedex-tui_linux_amd64.tar.gz', browser_download_url: 'https://example/t' }] },
  ]), { status: 200 })) as unknown as typeof fetch
  const html = await downloadsFooter('linux', 'amd64', stub)
  assert.match(html, /id="downloads"/)
  assert.match(html, /https:\/\/example\/t/)
  assert.match(html, /Linux · Intel \/ AMD/)
})

test('a tool released under its own tag shows its version, and the full list is one click away', async () => {
  const stub = (async () => new Response(JSON.stringify([
    { tag_name: 'pokedex-mobile/v0.3.5', assets: [{ name: 'pokedex-mobile.apk', browser_download_url: 'https://example/m' }] },
    { tag_name: 'pokedex-cli/v0.1.3', assets: [{ name: 'pokedex-cli_darwin_arm64.tar.gz', browser_download_url: 'https://example/c' }] },
  ]), { status: 200 })) as unknown as typeof fetch
  const html = await downloadsFooter('darwin', 'arm64', stub)
  assert.match(html, /href="https:\/\/example\/c"/)
  assert.match(html, / · v0\.1\.3</)
  assert.doesNotMatch(html, /pokedex-cli\/v/)
  // Latest here would be the mobile release, which has no CLI at all.
  assert.match(html, /<a href="https:\/\/github\.com\/ChristopherScot\/pokemon\/releases"/)
  assert.doesNotMatch(html, /releases\/latest/)
})

test('a download url that is not https never reaches an href', () => {
  const bad = [{ tag_name: 'v1', assets: [
    { name: 'pokedex-tui_darwin_arm64.tar.gz', browser_download_url: 'javascript:alert(1)' },
  ] }]
  assert.deepEqual(pickLinks(bad, 'darwin', 'arm64'), [])
  const good = [{ tag_name: 'v1', assets: [
    { name: 'pokedex-tui_darwin_arm64.tar.gz', browser_download_url: 'https://example/t' },
  ] }]
  assert.equal(pickLinks(good, 'darwin', 'arm64').length, 1)
})

// Asserts a deadline is ASKED FOR (an AbortSignal reaches fetch), not that a
// real 3s timer fires — waiting the real timeout hangs node --test.
test('a github fetch that never answers gives up rather than hanging', async () => {
  let deadlineRequested = false
  const slow = ((_u: string, opts: { signal?: AbortSignal }) => {
    deadlineRequested = opts?.signal !== undefined
    return new Promise<Response>((_resolve, reject) => {
      opts?.signal?.addEventListener('abort', () =>
        reject(new Error('aborted')), { once: true })
      reject(Object.assign(new Error('aborted'), { name: 'TimeoutError' }))
    })
  }) as unknown as typeof fetch

  assert.equal(await downloadsFooter('darwin', 'arm64', slow), '')
  assert.ok(deadlineRequested, 'fetch was given a signal, so it has a deadline')
})

test('a picked pokemon keeps its sprite after filtering it out of the grid', () => {
  const filtered = ctx({
    pokemon: [mon('squirtle', 7)],
    active: 'water',
    team: ['pikachu'],
    sprites: { pikachu: '/pikachu.png' },
  })
  assert.match(teamSlots(filtered), /src="\/pikachu\.png"/)
  assert.doesNotMatch(teamSlots(filtered), /src=""/)
})

test('the filter links are re-rendered with the team after a pick', () => {
  const picked = ctx({ team: ['pikachu'], types: [{ name: 'water', count: 18 }] })
  const nav = filters(picked, true)
  assert.match(nav, /hx-swap-oob="morph"/)
  assert.match(nav, /href="\/\?type=water&team=pikachu"/)
  assert.match(grid(picked, true), /id="grid" hx-swap-oob="morph"/)
  assert.doesNotMatch(grid(picked), /hx-swap-oob/)
})

test('committing a team is an htmx request, not a native submit', () => {
  const html = page(ctx({ team: ['pikachu'] }))
  assert.match(html, /<form id="team-form" hx-post="\/battle\/open"/)
  assert.match(html, /hx-target="#dialog"/)
  assert.match(html, /id="dialog"/)
  assert.doesNotMatch(html, /formaction=/)
  assert.equal(readyAction(ctx({ join: 'abc' })), '/battle/abc/join')
  assert.equal(readyAction(ctx()), '/battle/open')
})

test('the move picker keeps ids so a poll cannot detach the attack button', () => {
  const html = board({ b: battle(), me: 'ash', sel: ZERO, rejected: '' })
  for (const id of ['id="pick"', 'id="moves"', 'id="commit"', 'id="go"', 'id="pick-who"']) {
    assert.ok(html.includes(id), `missing ${id}`)
  }
})

// htmx discards a 4xx body, so a rejected name must come back 200 or the page
// does not move at all.
test('a rejected name comes back as something htmx will actually swap', async () => {
  const res = await app.inject({
    method: 'POST', url: '/battle/register',
    payload: { name: '' },
    headers: { 'content-type': 'application/x-www-form-urlencoded' },
  })
  assert.equal(res.statusCode, 200, 'htmx ignores the body of a 4xx')
  assert.match(res.body, /role="alert"/)
  assert.match(res.body, /name is required/)
})

test('a rejected name keeps the shape its caller asked for', async () => {
  const fromDialog = await app.inject({
    method: 'POST', url: '/battle/register',
    payload: 'name=&commit=1&team=pikachu&team=onix',
    headers: { 'content-type': 'application/x-www-form-urlencoded' },
  })
  assert.match(fromDialog.body, /id="name-dialog"/, 'the dialog must come back as a dialog')
  assert.match(fromDialog.body, /name="team" value="pikachu"/, 'and keep the picks')
  assert.match(fromDialog.body, /name="team" value="onix"/)

  const fromLobby = await app.inject({
    method: 'POST', url: '/battle/register',
    payload: 'name=',
    headers: { 'content-type': 'application/x-www-form-urlencoded' },
  })
  assert.match(fromLobby.body, /id="reg-row"/)
  assert.doesNotMatch(fromLobby.body, /id="name-dialog"/)
})

test('picking cards in a hurry cannot lose a pick', () => {
  const html = page(ctx({ team: ['pikachu'] }))
  const syncs = html.match(/hx-sync="#team-form:queue all"/g) ?? []
  assert.ok(syncs.length >= 2,
    'every control that posts the team needs to queue against the form')
  assert.match(html, /class="remove"[^>]*hx-sync="#team-form:queue all"|hx-sync="#team-form:queue all"[^>]*class="remove"/s)
})

// A plain oob swap REPLACES its target and destroys queued clicks against
// the elements it removed; morph mutates in place instead.
test('an out-of-band grid swap does not destroy the cards it swaps', () => {
  const html = grid(ctx({ team: ['pikachu'] }), true)
  assert.match(html, /hx-swap-oob="morph"/)
  assert.doesNotMatch(html, /hx-swap-oob="true"/,
    'a plain oob swap replaces the element and loses queued clicks')
  assert.match(filters(ctx(), true), /hx-swap-oob="morph"/)
})

// hx-swap-oob does not share hx-swap's grammar: htmx splits on the first
// colon and reads the REMAINDER as a CSS selector naming the target. So
// "morph:outerHTML" asks it to morph into an element called outerHTML,
// which matches nothing - htmx fires oobErrorNoTarget and drops the
// fragment. Checking the shape rather than the spelling, because the
// spelling is what the broken version got right.
test('no out-of-band swap carries a colon', () => {
  for (const [what, html] of [
    ['grid', grid(ctx({ team: ['pikachu'] }), true)],
    ['filters', filters(ctx(), true)],
  ] as const) {
    for (const m of html.matchAll(/hx-swap-oob="([^"]*)"/g)) {
      assert.doesNotMatch(m[1], /:/,
        `${what}: hx-swap-oob="${m[1]}" reads everything after the colon as a selector`)
    }
  }
})
