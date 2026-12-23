import { after, test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

import formbody from '@fastify/formbody'
import Fastify from 'fastify'
import { createClient, noRetry, type Battle } from '@christopherscot/pokedex-client'

import { app } from './server.ts'
import { type Turn } from './battle.ts'
import { readTeam, readTrainer, readTurn, register } from './routes.ts'
import { turnFormData, turnRadios } from './testing.ts'

after(() => app.close())

const req = (cookie: string) => ({ headers: { cookie } }) as never

// A cookie ships on every request, so a parse failure sticks until cleared.
test('a malformed resume cookie does not break the page', async () => {
  const res = await app.inject({ method: 'GET', url: '/', headers: { cookie: 'battle=%zz' } })
  assert.notEqual(res.statusCode, 500)
})

test('a trainer cookie that is not a trainer is no trainer', () => {
  for (const raw of ['5', '"hi"', '[]', 'null', '{}', '{"name":"ash"}']) {
    assert.equal(readTrainer(req(`trainer=${encodeURIComponent(raw)}`)), null, raw)
  }
  const ok = readTrainer(req(`trainer=${encodeURIComponent('{"name":"ash","token":"t"}')}`))
  assert.deepEqual(ok, { name: 'ash', token: 't' })
})

// The API accepts three-of-a-kind, so dedupe has to happen here.
test('a team cannot be three of the same pokemon', () => {
  assert.deepEqual(readTeam(['pikachu', 'pikachu', 'pikachu']), ['pikachu'])
  // Dedupe BEFORE the cap, or a,a,b,c silently loses c.
  assert.deepEqual(readTeam(['a', 'a', 'b', 'c']), ['a', 'b', 'c'])
  assert.deepEqual(readTeam(['a', 'b', 'c', 'd']), ['a', 'b', 'c'])
  assert.deepEqual(readTeam(undefined), [])
  assert.deepEqual(readTeam('solo'), ['solo'])
})

test('a turn index is always one the board could have produced', () => {
  assert.deepEqual(readTurn({}), { attacker: 0, move: 0, target: 0 })
  assert.deepEqual(readTurn({ attacker: '9' }).attacker, 0)
  assert.deepEqual(readTurn({ move: 'abc' }).move, 0)
  assert.deepEqual(readTurn({ attacker: '-1' }).attacker, 0)
  assert.deepEqual(readTurn({ attacker: '2.5' }).attacker, 0)
  assert.deepEqual(readTurn({ attacker: '2', move: '3', target: '1' }),
    { attacker: 2, move: 3, target: 1 })
})

// The routes against a stand-in API that answers with a battle captured from
// the real one (ash's turn, both leads fainted). The board is read the way a
// browser reads it, its checked radios are submitted as the turn form, and
// what reaches the API is checked against the API's own verdicts.
test('submitting the board as rendered sends a turn the API accepts', async () => {
  const captured = readFileSync(new URL('./testdata/leads-fainted.json', import.meta.url), 'utf8')
  const b = JSON.parse(captured) as Battle
  const sent: Turn[] = []

  const api = async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
    const req = new Request(input, init)
    const path = new URL(req.url).pathname
    const json = { 'content-type': 'application/json' }
    if (req.method === 'GET' && path === `/battles/${b.id}`) return new Response(captured, { headers: json })
    if (req.method === 'POST' && path === `/battles/${b.id}/turn`) {
      sent.push(await req.json())
      return new Response(captured, { headers: json })
    }
    return new Response('{"message":"not stubbed"}', { status: 500, headers: json })
  }

  const web = Fastify()
  await web.register(formbody)
  register(web, createClient({ baseUrl: 'http://pokedex.test', name: 'test', policy: noRetry, fetch: api }))
  after(() => web.close())

  const cookie = 'trainer=' + encodeURIComponent(JSON.stringify({ name: 'ash', token: 't' }))
  const page = await web.inject({ method: 'GET', url: `/battle/${b.id}/board`, headers: { cookie } })
  const form = new URLSearchParams()
  for (const r of turnRadios(page.body)) if (r.checked) form.append(r.name, String(r.value))
  await web.inject({
    method: 'POST', url: `/battle/${b.id}/turn`, payload: form.toString(),
    headers: { cookie, 'content-type': 'application/x-www-form-urlencoded' },
  })

  assert.equal(sent.length, 1, 'the turn reached the API')
  const [{ attacker, move, target }] = sent
  const [ash, misty] = b.sides
  assert.deepEqual({
    target: misty.team[target]?.canBeTargeted,
    attacker: ash.team[attacker]?.canAct,
    move: ash.team[attacker]?.usableMoves?.[move],
  }, { target: true, attacker: true, move: true }, `sent ${JSON.stringify(sent[0])}`)
})

// What the service renders for a battle the API answers for with `api`.
const ASH = 'trainer=' + encodeURIComponent(JSON.stringify({ name: 'ash', token: 't' }))
async function servedWhile(
  api: typeof fetch, method: 'GET' | 'POST', url: string, turn = 'attacker=0&move=0&target=0',
): Promise<string> {
  const web = Fastify()
  await web.register(formbody)
  register(web, createClient({ baseUrl: 'http://pokedex.test', name: 'test', policy: noRetry, fetch: api }))
  try {
    const res = await web.inject({
      method, url, payload: method === 'POST' ? turn : undefined,
      headers: { cookie: ASH, 'content-type': 'application/x-www-form-urlencoded' },
    })
    return res.body
  } finally {
    await web.close()
  }
}
const unreachable = async (): Promise<Response> => { throw new TypeError('fetch failed') }
const answering = (status: number) => async (): Promise<Response> =>
  new Response('{"message":"no"}', { status, headers: { 'content-type': 'application/json' } })

// An API that cannot answer now may answer a second later, so the board
// keeps the poll that brings it back. Only a battle the API says is gone
// ends it.
test('a board the API cannot be reached for keeps polling, on every route', async () => {
  for (const [method, url] of [['GET', '/battle/b1/board'], ['GET', '/battle/b1'], ['POST', '/battle/b1/turn']] as const) {
    assert.match(await servedWhile(unreachable, method, url), /id="poll"/, `${method} ${url}`)
  }
})

// A board with no sides has no radios to hold the trainer's choice, so it
// carries the choice itself, and the poll that brings the board back sends it.
test('a board the API cannot be reached for keeps the trainer\'s choice', async () => {
  const choice = { attacker: '1', move: '2', target: '3' }
  const turn = new URLSearchParams(choice).toString()
  for (const [method, url] of [['GET', `/battle/b1/board?${turn}`], ['POST', '/battle/b1/turn']] as const) {
    assert.deepEqual(turnFormData(await servedWhile(unreachable, method, url, turn)), choice, `${method} ${url}`)
  }
})

// The turn's own answer may be lost with the API, so the board that answers
// it says the attack was not confirmed rather than only that it is retrying.
test('a turn the API cannot be reached for is answered with why', async () => {
  const rejection = /<div class="weak">/
  assert.match(await servedWhile(unreachable, 'POST', '/battle/b1/turn'), rejection)
  assert.doesNotMatch(await servedWhile(unreachable, 'GET', '/battle/b1/board'), rejection,
    'a poll has no turn to explain')
})

test('a board the API answers with an error for keeps polling', async () => {
  for (const status of [500, 502, 503, 429]) {
    assert.match(await servedWhile(answering(status), 'GET', '/battle/b1/board'), /id="poll"/, `HTTP ${status}`)
  }
})

test('a battle the API no longer has ends the board', async () => {
  const html = await servedWhile(answering(404), 'GET', '/battle/b1/board')
  assert.match(html, /id="board"/)
  assert.doesNotMatch(html, /id="poll"|hx-get/)
})
