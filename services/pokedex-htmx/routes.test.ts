import { after, test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'

import formbody from '@fastify/formbody'
import Fastify from 'fastify'
import { createClient, noRetry, type Battle } from '@christopherscot/pokedex-client'

import { app } from './server.ts'
import { readTeam, readTrainer, readTurn, register } from './routes.ts'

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
  const sent: { attacker: number; move: number; target: number }[] = []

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
  for (const m of page.body.matchAll(/<input type="radio" name="(\w+)" value="(\d+)"[^>]*>/g)) {
    if (/\schecked\b/.test(m[0])) form.append(m[1], m[2])
  }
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
