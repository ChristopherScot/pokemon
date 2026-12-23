# pokedex-web

Browse the Pokédex and battle another trainer at
[pokemon.chrisscotmartin.com](https://pokemon.chrisscotmartin.com).
Select up to three Pokémon and click **Ready to battle**. The API fills
any empty slots at random. To join a waiting trainer, follow **Battle
lobby**, click **join**, then pick your team.

## Run locally

Use Node 24 or later. To try the app without PostgreSQL, start an
in-memory API from the repository root in a separate terminal.

```sh
cd services/pokedex
DATABASE_URL= PORT=3000 go run .
```

The API forgets trainers and battles when it stops. For a persistent
database, see the [repository setup](../../README.md).

From `services/pokedex-web`, run

```sh
POKEDEX_URL=http://127.0.0.1:3000 PORT=3001 INSECURE_COOKIES=1 make run
```

Open <http://localhost:3001>. Both services default to port 3000, so
the front end needs its own port. `make run` builds the shared
TypeScript client, installs dependencies and runs `npm start`.

Use `INSECURE_COOKIES` only for local HTTP. The trainer cookie carries
the API token and stays `HttpOnly`. Any nonempty value, including `0`,
removes `Secure` so browsers can accept the cookie over HTTP.

## How a page loads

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

`npm run dev:fast` builds the browser assets once and watches the Node
server. After changing React code, restart it to rebuild the assets.

To run a production build locally, use the same environment as above
and replace `make run` with `npm run start:dist`. The server reads
`assets/.vite/manifest.json` on startup. `make run-dist` copies only the
server bundle, so it can't start this app on its own.

## Deployment

The [workflow](../../.github/workflows/pokedex-web.yaml) builds an image
when the service, shared client or API spec changes. It publishes to
GHCR on matching pushes to `main`. Pull requests build without pushing.

Run `homelabctl check deploy` here to check the manifests. Review the
diff after `homelabctl render`. [The checked-in manifests](deploy/pokedex-web)
route traffic through the KEDA HTTP interceptor and let it reach the
pod. The source `networkpolicy.yaml` omits the `keda` namespace.
A fresh render can remove those changes.
