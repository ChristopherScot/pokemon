# pokedex-htmx

Owned by me-myself-and-i.

New here? Start at the [repo README](../../README.md) and get the API
running first; nothing below works without it.

## Usage

The same application as [`pokedex-web`](../pokedex-web) — browse the
pokédex, pick a team of three, open or join a battle, play it out —
with the same screens and the same behaviour. A pixel diff of the
battle board between the two is zero.

The difference is how: the server sends HTML, htmx swaps it in, and
there is no client-side model of the game. It is LAN only, at
`pokedex-htmx.home.chrisscotmartin.com`, because it exists to be read
next to the React version rather than to be a second front door.

### What is worth looking at

**The battle board is zero lines of JavaScript.** It repaints every
second and still animates HP bars, damage numbers and hit-shakes,
because `hx-swap="morph:..."` mutates the existing nodes instead of
replacing them. That only works if everything that animates carries a
stable `id` — see `battle.ts`.

**The server does not render controls you may not use.** A move that is
disabled this turn is absent, not greyed out. A finished battle comes
back with no `hx-trigger`, so polling stops because the control is gone
rather than because a script counted failures. A spectator gets a
different board, not the same one with the buttons switched off. That
deleted an 18-line copy of the server's turn rules that the React
version still has to keep.

**The team is a form, not a session.** Your picks are hidden inputs
posted with the form that submits them, and pushed into the URL — so
they survive a reload, and the link is shareable, which the React
version's `sessionStorage` cannot do.

The JavaScript that remains is deliberate, and `client/page.js` says
why: a search filter over cards already on the page, a `ResizeObserver`
for the sticky header, and a WebGL probe that detects Apple Silicon
because the server cannot. The browser never receives JSON.

## Build

```sh
make deps
POKEDEX_URL=http://127.0.0.1:3000 PORT=3002 INSECURE_COOKIES=1 make run
```

<http://localhost:3002>.

`INSECURE_COOKIES=1` is for local work only. The trainer cookie carries
an API token, so it is `Secure` by default, and whether a browser keeps a
`Secure` cookie sent over plain HTTP depends on the browser: Chromium
(Chrome) keeps one from `localhost` and `127.0.0.1`, while WebKit, the
engine Safari uses, drops it. Without this flag, in WebKit you can
register and nothing happens.

`make run` builds the generated API client and installs dependencies,
then runs `npm start`, which is `node server.ts`. Started before the
client is built, the server exits with `ERR_MODULE_NOT_FOUND` naming
`pokedex-client/dist/index.js`. `make run-dist` runs the built bundle
from an empty directory, which is how the image lays it out.

### Layout

| | |
|---|---|
| `routes.ts` | every endpoint |
| `pokedex.ts` | the grid, the team form, the page shell |
| `battle.ts` | the board fragment and its stable ids |
| `lobby.ts` | the lobby and the 3s waiting list |
| `css.ts` | the stylesheets, lifted verbatim from pokedex-web |
| `client/page.js` | the three scripts that remain |
| `vendor/` | htmx and idiomorph, vendored, no build step |

## Testing

```sh
make test         # typecheck, then node --test
```

### The browser journey

The `journey` job in `.github/workflows/pokedex-htmx.yaml` runs this,
against a stack it starts itself. `make test` does not: it needs a
browser, and Playwright is installed in that job rather than in this
service's dependencies, so a browser is not downloaded on every `npm ci`.

`e2e/journey.js` drives two players through a whole game in a real
browser. The host picks a team and registers when asked; the guest
registers in the lobby and joins from it. The host takes the first turn,
choosing a target other than the one the board pre-selects, wanders back
to the pokedex and returns to the battle, and then the two play on until
one of them wins. After the first turn each side aims at the first target
offered, so each lead falls early and most of the game is played with a
fainted lead.

Each turn is taken the way a player takes it: click an attacker, a move
and a target, wait until the server's own markup shows them chosen, then
attack, and check that the attack landed on the chosen target. It uses
only damaging moves and cycles through them, so a target immune to one
move costs a turn rather than stalling the game. At
the end both boards must name the winner and stop polling. A run takes
under a minute locally.

It exists because the bugs that reached production got past the unit
tests AND a zero-pixel diff against the React version. A name that was
already taken did nothing at all — htmx discards the body of a 4xx, so
the page never moved — and clicking three cards quickly left ONE
pokemon picked, because the out-of-band grid swap replaced the cards
mid-click and took the queued clicks with them. Neither reproduces with
a wait between clicks, which is why the scripted tests all passed.

The whole stack, no database needed — the API keeps state in memory
when `DATABASE_URL` is unset:

```sh
(cd ../pokedex && PORT=3000 go run .) &
POKEDEX_URL=http://127.0.0.1:3000 PORT=3001 INSECURE_COOKIES=1 npm start &

# from a directory that has playwright installed
B=http://127.0.0.1:3001 node e2e/journey.js
```

It prints PASS or FAIL for each check and carries on past a FAIL.
During the game it prints one line per turn: who attacked whom with
which move for how much damage. A click the board does not show within
3s is a FAIL; the journey clicks again so the game can go on, and the
turn's line says how many clicks it repeated. After the game it makes
each race between the board's requests happen on purpose, by holding a
request in flight, and checks that the newest request wins.
Anything that stops it early, such as a turn that cannot be played or a
page that never reaches the state a step waits for, prints `FAILED at`
with the step, and the turn number during the game. It exits non-zero if
any check failed, it stopped early, or a page threw, got a 5xx or dropped
an out-of-band swap.

If you bump htmx or idiomorph in `vendor/`, run `npm run vendor` to
regenerate `vendor/sources.ts`. They are compiled into the bundle as
strings on purpose: the image ships `dist/server.js` and nothing else,
so a file read from disk at runtime works locally and 500s in
production.

## Deploy

CI builds and pushes an image on each push to `main` that matches the
paths in `.github/workflows/pokedex-htmx.yaml`;
argocd-image-updater rolls it out. Manifests are generated from
`config.yaml` by `homelabctl render` — change the config, not `deploy/`.

There is deliberately no `public: true` host: this service is reachable
on the LAN only.
