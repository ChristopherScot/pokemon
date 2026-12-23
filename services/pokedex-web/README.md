# pokedex-web

Browse the Pokédex and battle another trainer at
[pokemon.chrisscotmartin.com](https://pokemon.chrisscotmartin.com).
Select up to three Pokémon and click **Ready to battle**. The API fills
any empty slots at random. To join a waiting trainer, follow **Battle
lobby**, click **join**, pick your team and click **Join battle**.
Enter an unused trainer name if prompted.

## Run locally

Use Node 24 or later for the front end and Go 1.27 or later for the API.
Start an in-memory API from the repository root in a separate terminal.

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
TypeScript client, installs dependencies and runs `npm start`. That
script builds the browser assets before starting `node server.ts`.
Starting Node without those assets fails with `no asset manifest`.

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

`npm run dev:fast` builds browser assets once and watches the server.
Restart it after changing anything the browser imports, including
files in `client/` and shared modules such as `types.ts`.

To try the production image’s file layout, use the same environment
as above and replace `make run` with `make run-dist`. It builds the
app, copies `dist/server.js` and `dist/assets/` into a temporary
directory, runs the server there and removes the directory on exit.
`npm run start:dist` runs an existing build in place.

## Deployment

The [workflow](../../.github/workflows/pokedex-web.yaml) builds an image
when the service, shared client, API spec or workflow changes. It publishes to
GHCR on matching pushes to `main`. Pull requests build without pushing.

KEDA can scale this front end to zero after 15 idle minutes. The
next visitor may see [the waking page](waking-page.html) while the
pod starts. The browser retries every five seconds.

Edit [config.yaml](config.yaml), [networkpolicy.yaml](networkpolicy.yaml)
or the waking page here. Run `homelabctl render` and
`homelabctl check deploy`, then commit the updated files in `deploy/`
with your changes. CI checks for stale manifests.
