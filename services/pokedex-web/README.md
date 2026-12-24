# pokedex-web

Browse the Pokédex and battle another trainer at
[pokemon.chrisscotmartin.com](https://pokemon.chrisscotmartin.com).
Select up to three Pokémon and click **Ready to battle**. The API fills
any empty slots at random. To join a waiting trainer, follow **Battle
lobby**, click **join**, pick your team and click **Join battle**.
Enter an unused trainer name if prompted.

## Run locally

Use Node 24+ for the front end and Go 1.27+ for the API. Start the API
in one terminal at the repository root.

```sh
cd services/pokedex
DATABASE_URL= PORT=3000 go run .
```

The in-memory API forgets trainers and battles when it stops.
[Local Postgres](../../README.md) keeps them across API restarts until
you stop the database container.

From `services/pokedex-web`, run

```sh
POKEDEX_URL=http://127.0.0.1:3000 PORT=3001 INSECURE_COOKIES=1 make run
```

Open <http://localhost:3001>. Both services default to port 3000, so
the front end needs its own port. `make run` builds the shared
TypeScript client, installs dependencies and runs `npm start`. That
script builds the browser assets before starting `node server.ts`.
Starting Node without those assets fails with `no asset manifest`.

Use `INSECURE_COOKIES` only for local HTTP. The trainer cookie carries
the API token and stays `HttpOnly`. Any nonempty value, including `0`,
removes `Secure` so browsers can accept the cookie over HTTP.

## Page rendering

Fastify serves the HTML shell and initial data in a JSON script with
`id="boot"`. React reads that data and renders into `#root`.

- [The Pokédex route](pokedex.ts) collects every page for the selected
  type. React filters by name and keeps team picks in `sessionStorage`.
- [The lobby route](battle.ts) includes the waiting list. The browser
  [refreshes it](client/useWaiting.ts) every three seconds while visible.
- The battle page starts with the ID and trainer name. It
  [polls for state](client/useBattle.ts) at one-second intervals while
  visible. [The board](client/Battle.tsx) checks a turn before posting it.

The browser sends game requests to Fastify, which calls the Pokédex API.
The browser fetches sprites and GitHub releases directly. Compare the
[htmx client](../pokedex-htmx) for server-rendered pages.

## Build and test

```sh
make test              # type-check and run Vitest
make build             # build dist/server.js and dist/assets/
```

`npm run dev` builds the browser assets and starts `server.ts`. It
rebuilds the assets when a file the browser imports changes, including
files in `client/` and shared modules such as `types.ts`. Reload the
page to get the new build. Node restarts the server when `server.ts` or
a module it imports changes.

Use `make run-dist` with the same environment as `make run` to check
the production image's file layout. It builds the app and runs a copy
of `dist/server.js` and `dist/assets/` in a temporary directory that it
removes on exit.

## Deployment

The [workflow](../../.github/workflows/pokedex-web.yaml) builds an image
for changes to this service, the shared client, the API spec or the
workflow itself. Matching pushes to `main` publish the image to GHCR.

KEDA can scale this front end to zero after 15 idle minutes. The
next visitor may see [the waking page](waking-page.html) while the
pod starts. The browser retries every five seconds.

After editing [config.yaml](config.yaml), [networkpolicy.yaml](networkpolicy.yaml)
or the waking page, run `homelabctl render` and `homelabctl check deploy`.
Commit the updated files in `deploy/` with their sources. CI checks for
stale manifests.
