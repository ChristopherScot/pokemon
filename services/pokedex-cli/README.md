# pokedex-cli

Look up Pokémon and play battles from the shell.
The `me-myself-and-i` team maintains this CLI.

## Install

If you have v0.1.2, install the next CLI release by hand. That
updater checks the repository's latest release and cannot read tags
such as `pokedex-cli/v0.1.3`. It can report that you're up to date
even when a newer CLI exists.

Open [Releases](https://github.com/ChristopherScot/pokemon/releases)
and find the newest release with `pokedex-cli_<os>_<arch>.tar.gz`.
The latest release may belong to another tool. Choose `darwin` or
`linux` and `arm64` or `amd64`. Compare the archive's SHA-256 digest
with the matching entry in that release's `checksums.txt`.

On an Apple Silicon Mac, unpack the archive in your downloads directory
and move the binary into `~/bin`. Add that directory to your `PATH` if needed.

```sh
tar -xzf pokedex-cli_darwin_arm64.tar.gz
mkdir -p ~/bin
mv pokedex-cli ~/bin/
```

If macOS can't verify the developer, follow
[Apple's instructions for opening a trusted download](https://support.apple.com/en-us/102445).

## Usage

The CLI uses the deployed `pokedex` API by default. For a local API, set
`POKEDEX_URL` in each shell, including the one where you register.
For example, run `export POKEDEX_URL=http://127.0.0.1:3000`.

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

Pass up to three Pokémon to `open` or `join`. The server fills empty
slots at random.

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

CI publishes macOS and Linux archives to [GitHub Releases](https://github.com/ChristopherScot/pokemon/releases)
when tests pass and the tip commit on `main` changes this directory's `VERSION`.

Once you have a release that recognizes `pokedex-cli/` tags, use
`pokedex-cli update --check` to check for an update and
`pokedex-cli update` to install it. Local `dev` builds skip updates.
