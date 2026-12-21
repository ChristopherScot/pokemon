// Recaptures leads-fainted.json from a running API: ash (rattata, pikachu,
// onix) against misty (weedle, psyduck, caterpie), stopped on ash's turn once
// both leads have fainted and nobody else has. Run it against a fresh API,
// where the names ash and misty are free:
//   API=http://127.0.0.1:3000 node testdata/capture-leads-fainted.mjs > testdata/leads-fainted.json
const API = process.env.API ?? 'http://127.0.0.1:3000'

const call = async (method, path, token, body) => {
  const r = await fetch(API + path, {
    method,
    headers: { 'content-type': 'application/json', ...(token ? { 'X-Trainer-Token': token } : {}) },
    body: body && JSON.stringify(body),
  })
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${await r.text()}`)
  return r.json()
}

const tokens = {
  ash: (await call('POST', '/trainers', '', { name: 'ash' })).token,
  misty: (await call('POST', '/trainers', '', { name: 'misty' })).token,
}
const { id } = await call('POST', '/battles', tokens.ash, { team: ['rattata', 'pikachu', 'onix'] })
await call('POST', `/battles/${id}/join`, tokens.misty, { team: ['weedle', 'psyduck', 'caterpie'] })

// Each side attacks the other's lead with its strongest move while the lead
// stands, and otherwise the last pokemon it may target.
for (let turn = 0; turn < 40; turn++) {
  const b = await call('GET', `/battles/${id}`)
  if (b.status !== 'active') break
  if (b.turn === 'ash' && b.sides.every((s) => s.team[0].fainted)) {
    const others = b.sides.flatMap((s) => s.team.slice(1))
    if (others.some((p) => p.fainted)) break
    process.stdout.write(JSON.stringify(b, null, 2) + '\n')
    process.exit(0)
  }
  const mine = b.sides.find((s) => s.trainer === b.turn)
  const theirs = b.sides.find((s) => s.trainer !== b.turn)
  const attacker = mine.team.findIndex((p) => p.canAct)
  const target = theirs.team[0].canBeTargeted ? 0 : theirs.team.findLastIndex((p) => p.canBeTargeted)
  const moves = mine.team[attacker].moves
  const move = moves.reduce((best, m, i) => (m.power > moves[best].power ? i : best), 0)
  await call('POST', `/battles/${id}/turn`, tokens[b.turn], { attacker, move, target })
}
console.error('the rolls went another way; restart the API and run this again')
process.exit(1)
