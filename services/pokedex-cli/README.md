# pokedex-cli

Owned by me-myself-and-i.

## Usage

Look up Pokémon and play battles from the shell. The CLI uses the
deployed `pokedex` API by default. For a local API, run
`export POKEDEX_URL=http://127.0.0.1:3000` in each shell you use,
including the one where you register.

```sh
pokedex-cli show pikachu
pokedex-cli pokemon --type water
pokedex-cli pokemon --limit 10
pokedex-cli types                    # count Pokémon by type
```

### Open or join a battle

Pick an unused trainer name. The CLI saves your trainer and token in
`pokedex/trainer.json` under your user config directory. Registering
again replaces that file.

```sh
pokedex-cli register ash
pokedex-cli open pikachu onix gengar
```

Share the battle ID that `open` prints. A second trainer can find it
in the lobby and join from their own account. Replace `abc123` with
the battle ID in these examples.

```sh
pokedex-cli lobby
pokedex-cli join abc123 charizard blastoise venusaur
```

Both `open` and `join` accept up to three Pokémon. Leave out any or
all of the names and the server fills the empty slots at random.

### Take a turn

```sh
pokedex-cli watch abc123
pokedex-cli battle abc123
pokedex-cli attack abc123 1 2 3
```

`watch` prints events until your turn or the end of the battle, with
a 30-minute timeout. `battle` shows the current state. Use the numbers
it prints, starting at 1. The example attack uses your first Pokémon's
second move on the opponent's third Pokémon. A move marked
`(disabled)` is unavailable this turn.

## Build and test

Run these commands in `services/pokedex-cli`.

```sh
make build
make run ARGS='show pikachu'   # run without installing
```

The stale-token tests can delete your saved trainer. Run `go vet` and
`go test -race` with a temporary config directory.

```sh
tmp=$(mktemp -d) && HOME="$tmp" XDG_CONFIG_HOME="$tmp" make test
```

Use `Makefile.local` for local targets. To regenerate the shared API
client in `../pokedex`, run `make regen` from the repository root.

## Releases

A change to this directory's `VERSION` on `main` triggers a release
after tests pass. CI publishes archives for macOS and Linux on
[GitHub Releases](https://github.com/ChristopherScot/pokemon/releases).

Use `pokedex-cli update --check` to check for an update and
`pokedex-cli update` to install it. Local `dev` builds skip updates.
