# pokedex-htmx

Browse the Pokédex and battle another trainer on the LAN at
[pokedex-htmx.home.chrisscotmartin.com](https://pokedex-htmx.home.chrisscotmartin.com).
Pick up to three Pokémon and click **Ready to battle**. The API fills
empty slots at random. To join someone else's battle, open **Battle
lobby**, click **join**, pick your team and click **Join battle**.
Enter an unused trainer name if prompted.

## Run locally

Use Node 24 or later for the front end and Go 1.27 or later for the API.
Start an in-memory API from the repository root in a separate terminal.

```sh
cd services/pokedex
DATABASE_URL= PORT=3000 go run .
```

Restarting this API clears trainers and battles. For PostgreSQL, see
the [repository setup](../../README.md).

Start the front end from `services/pokedex-htmx`.

```sh
POKEDEX_URL=http://127.0.0.1:3000 PORT=3002 INSECURE_COOKIES=1 make run
```

Open <http://localhost:3002>. `make run` builds the shared TypeScript
client, installs dependencies and runs `npm start` (`node server.ts`).
If Node reports `ERR_MODULE_NOT_FOUND` for `pokedex-client/dist/index.js`,
run `make client` to rebuild the API client.

Use `INSECURE_COOKIES` only for local HTTP. Any nonempty value removes
`Secure` from the trainer and battle cookies. Both stay `HttpOnly`.
The trainer cookie contains the API token.

## How the pages update

[Fastify routes](routes.ts) call the Pokédex API and return HTML.
htmx swaps the updated parts of each page. Compare the
[React client](../pokedex-web) to see the same screens built in the browser.

- [The Pokédex](pokedex.ts) keeps picks in hidden inputs. Each change
  updates the URL so you can reload or share a team. The form queues
  quick clicks, and idiomorph updates the cards in place so the grid
  keeps those clicks.
- [The lobby](lobby.ts) refreshes the waiting list every three seconds
  while the tab is visible. If registration fails, the server returns
  the form and error with HTTP 200 so htmx displays them.
- [The board](battle.ts) polls every second while visible. Each poll
  includes the selected attacker, move and target. The server keeps
  choices the API allows and picks the first available replacement for
  any that have become invalid. Finished boards omit the poll trigger.

A disabled move appears as text. If the API omits the move's
`usableMoves` entry, the board leaves it out. Stable element IDs let
idiomorph update HP bars and damage numbers without restarting each
animation on every poll.

[The page script](client/page.js) filters cards by name, measures the
sticky header and detects the platform for the downloads footer. It
also tracks pending htmx requests for the browser test.

## Build and test

Run these commands in `services/pokedex-htmx`.

```sh
make test             # type-check, check the embedded page script and run node --test
make build            # bundle the server and scripts in dist/server.js
```

After changing `client/page.js` or either library in `vendor/`, run
`npm run vendor` to regenerate `vendor/sources.ts`. Both development
and production serve those embedded copies. `make run-dist` starts
the server from a temporary directory with just the bundle. Use the
same environment variables as for `make run`.

### Play a full game in Chromium

With the local API and front end running, open another terminal in
`services/pokedex-htmx`. The [journey job](../../.github/workflows/pokedex-htmx.yaml)
installs Playwright separately. These commands do the same locally.

```sh
npm install --no-save playwright
npx playwright install chromium-headless-shell
B=http://127.0.0.1:3002 node e2e/journey.js
```

[The test](e2e/journey.js) checks rapid team picks, registration and
joining from the lobby. The host changes the first target, attacks,
then leaves the board and returns through the Pokédex. Each turn checks
where the hit landed. Both boards must show the winner and stop polling.

A stale poll can undo a click. The test retries if the board hasn't
shown the choice within three seconds and logs the repeats. It exits
with a nonzero status for failed checks, page errors, HTTP 5xx replies
or missing out-of-band swap targets. If it stops early, look for
`FAILED at` and the last few battle events.

## Deployment

The [workflow](../../.github/workflows/pokedex-htmx.yaml) builds an image
when the service, shared client, API spec or workflow changes. Matching pushes
to `main` publish to GHCR. Pull requests build without pushing.

KEDA can scale this front end to zero after 15 idle minutes. The
next visitor may see [the waking page](waking-page.html) while the
pod starts. The browser retries every five seconds.

Edit [config.yaml](config.yaml), [networkpolicy.yaml](networkpolicy.yaml)
or the waking page here. Run `homelabctl render` and
`homelabctl check deploy`, then commit the updated files in `deploy/`
with your changes. CI checks for stale manifests.
