# pokedex-tui

Browse the Pokédex and play battles in a full-screen terminal.
The `me-myself-and-i` team maintains this TUI.

## Install

Install v0.1.2 or later by hand if you're upgrading from an older
TUI. The v0.1.1 updater checks the repository's latest release and
cannot read tags such as `pokedex-tui/v0.1.2`. Earlier builds look
for a separate `pokedex-tui` repository.

Open [Releases](https://github.com/ChristopherScot/pokemon/releases)
and find the newest release with `pokedex-tui_<os>_<arch>.tar.gz`.
The latest release may belong to another tool. Choose `darwin` or
`linux` and `arm64` or `amd64`. Compare the archive's SHA-256 digest
with the matching entry in that release's `checksums.txt`.

On an Apple Silicon Mac, unpack the archive in your downloads directory
and move the binary into `~/bin`. Add that directory to your `PATH` if needed.

```sh
tar -xzf pokedex-tui_darwin_arm64.tar.gz
mkdir -p ~/bin
mv pokedex-tui ~/bin/
```

If macOS can't verify the developer, follow
[Apple's instructions for opening a trusted download](https://support.apple.com/en-us/102445).

## Usage

Run `pokedex-tui` to browse the Pokédex without a trainer. To use the
lobby or start a battle, register with [pokedex-cli](../pokedex-cli)
first. At startup the TUI reads `pokedex/trainer.json` from your user
config directory.

Both programs default to the deployed API and share a trainer with
the desktop app. To play locally without replacing that trainer, start
the API on port 3000 and run both commands in a temporary profile.
Choose an unused name.

```sh
(
  tmp=$(mktemp -d) || exit 1
  export HOME="$tmp" XDG_CONFIG_HOME="$tmp"
  export POKEDEX_URL=http://127.0.0.1:3000
  pokedex-cli register ash && pokedex-tui
)
```

### Controls

Use the up and down arrows or `k` and `j` to move through a list.
Press `/` while browsing or picking a team to filter by name or type.
`Enter` applies the filter and `Esc` cancels the search. On the browse
screen, `Esc` also clears an applied filter.

| Screen | Keys | Action |
| --- | --- | --- |
| Browse | `Enter` | Add or remove the selected Pokémon |
| Browse | `Ctrl+R` | Open a battle with your current team |
| Browse | `b` | Open the lobby |
| Browse or lobby | `g` | Return to your last battle in this session |
| Lobby | `r` | Refresh the waiting list before the next automatic refresh |
| Lobby | `Enter` | Pick a team to join the selected battle |
| Lobby | `n` | Pick a team for a new battle |
| Browse or team picker | `Backspace` | Remove the last pick |
| Team picker | `Enter` | Add a Pokémon and start the battle on the third pick |
| Team picker | `Tab` | Start with your picks so far |
| Battle | `Tab` or `Shift+Tab` | Cycle between attacker, move and target |
| Battle | Up or down (`k` or `j`) | Change the attacker or target when selected |
| Battle | Left or right (`h` or `l`) | Change the move |
| Battle | `Enter` | Attack |

The server fills any empty team slots at random. Battle controls work
on your turn. Press `Esc` to leave a battle or discard your picks in
the team picker. Both take you to the lobby, where `Esc` returns you
to the Pokédex.

If the server rejects a turn, the status line shows why. A failed
turn doesn't count as a failed poll. After five failed polls without
a successful battle response, the TUI returns to the lobby and shows
the last error.

`Ctrl+C` quits from any screen. So does `q` unless you're typing a filter.

## Build and test

Run these commands in `services/pokedex-tui`.

```sh
make build
make run ARGS='--api http://127.0.0.1:3000'
make test                      # go vet and go test -race
```

Use `Makefile.local` for local targets. To regenerate the shared API
client in `../pokedex`, run `make regen` from the repository root.

## Releases

CI publishes macOS and Linux archives to [GitHub Releases](https://github.com/ChristopherScot/pokemon/releases)
when tests pass and the tip commit on `main` changes this directory's `VERSION`.

Use `pokedex-tui update --check` to check for an update and
`pokedex-tui update` to install it. Local `dev` builds skip updates.
