import { useEffect, useRef, useState } from 'react'

import type { WaitingBattle } from '@christopherscot/pokedex-client'

import { V } from './shared.ts'
import { useWaiting } from './useWaiting.ts'

type Waiting = WaitingBattle
// All the browser knows of a trainer: the token stays in an HttpOnly
// cookie that only the server reads.
export type Trainer = { name: string }

const POLL = 3000

export function Lobby({ me, initial }: { me: Trainer | null; initial: Waiting[] }) {
  const waiting = useWaiting(initial)
  const [renaming, setRenaming] = useState(false)
  const [error, setError] = useState('')

  return (
    <>
      <h1>Battle lobby</h1>
      <p className="sub">
        {me ? <>you are <strong>{me.name}</strong></> : 'pick a trainer name to start'}
        {' · '}<a href="/">back to the pokedex</a>
        {me && <> · <button type="button" className="linkish" onClick={() => setRenaming(true)}>not you?</button></>}
      </p>

      {/* With a cookie, one click away ("not you?") rather than hidden:
          to switch trainers, and because the cookie can name a trainer
          the API no longer has - an API running without DATABASE_URL
          keeps trainers in memory and loses them on restart. An action
          then gets a 401 that clears the cookie, and OpenRow reloads
          into this form; "not you?" gets there without failing an
          action first. */}
      {(!me || renaming) && <Register onError={setError} />}
      {error && <p className="sub" role="alert">{error}</p>}

      {me && <OpenRow />}

      <h2 style={{ fontSize: 14, color: 'var(--dim)', margin: '22px 0 8px' }}>waiting</h2>
      <div id="waiting">
        {waiting.length === 0
          ? <p className="sub">nobody is waiting. open one below and share the link.</p>
          : waiting.map((w) => (
              <div className="row" key={w.battleId}>
                <div>
                  <strong>{w.trainer}</strong>
                  <div className="sub" style={{ margin: 0 }}>{w.team.join(', ')}</div>
                </div>
                <a className="btn" href={`/?join=${encodeURIComponent(w.battleId)}`}>join</a>
              </div>
            ))}
      </div>
    </>
  )
}

function Register({ onError }: { onError: (m: string) => void }) {
  const [name, setName] = useState('')
  const input = useRef<HTMLInputElement>(null)

  useEffect(() => { input.current?.focus() }, [])

  async function submit() {
    const trimmed = name.trim()
    if (!trimmed) return
    const res = await fetch('/battle/register', {
      method: 'POST',
      headers: { 'content-type': 'application/json', ...V },
      body: JSON.stringify({ name: trimmed }),
    })
    if (res.ok) { location.reload(); return }
    const body = await res.json().catch(() => ({}))
    onError(String(body.message ?? 'that name is taken'))
  }

  return (
    <div className="row" id="reg-row">
      <input
        ref={input}
        id="name"
        aria-label="Trainer name"
        placeholder="trainer name"
        maxLength={32}
        value={name}
        onChange={(e) => setName(e.target.value)}
        onKeyDown={(e) => { if (e.key === 'Enter') void submit() }}
      />
      <button id="reg" type="button" onClick={submit}>register</button>
    </div>
  )
}

function OpenRow() {
  const [busy, setBusy] = useState(false)

  async function open() {
    setBusy(true)
    const res = await fetch('/battle/open', {
      method: 'POST',
      headers: { 'content-type': 'application/json', ...V },
      body: JSON.stringify({}),
    })
    const body = await res.json().catch(() => ({}))
    if (res.ok) { location.href = `/battle/${body.id}`; return }
    if (res.status === 401) { location.reload(); return }
    setBusy(false)
  }

  return (
    <>
      <div className="row">
        <div>
          <strong>your team</strong>
          <div className="sub" style={{ margin: 0 }}>
            pick from the pokedex, or start straight away and get a random team.
          </div>
        </div>
      </div>
      <div className="row">
        <a className="btn" href="/">pick a team →</a>
        <button id="open" type="button" onClick={open} disabled={busy}>
          {busy ? 'opening…' : 'open with a random team'}
        </button>
      </div>
    </>
  )
}
