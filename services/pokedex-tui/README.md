# pokedex-tui

Owned by me-myself-and-i.

## Install

> **Installed v0.1.1 or earlier? Reinstall it by hand once, as below.**
> `pokedex-tui update` in v0.1.1 asks GitHub for this repository's
> Latest release, which may be another tool's, and cannot read a tag
> that starts with a tool's name, as releases here now do. So it says
> "already up to date" even when a newer TUI is out. v0.1.0 and earlier
> look for a `pokedex-tui` repository, which does not exist. v0.1.2 and
> later find their own releases.

Open https://github.com/ChristopherScot/pokemon/releases and take the
newest release that has `pokedex-tui_<os>_<arch>.tar.gz` assets — this
repository releases several tools, so the one GitHub marks Latest may
be another's. Download the one for your machine — `darwin` or `linux`,
`amd64` or `arm64` — then:

```sh
tar -xzf pokedex-tui_darwin_arm64.tar.gz
mv pokedex-tui ~/bin/        # anywhere on your PATH
```

On macOS, a file downloaded with a browser is quarantined, `tar` passes
that on to the binary, and a quarantined binary will not run. Clear it
once:

```sh
xattr -d com.apple.quarantine ~/bin/pokedex-tui
```

## Usage

The whole pokédex and a full battle, full-screen in a terminal.

```sh
pokedex-tui
```

Four screens: browse, lobby, team picker, battle.

| screen | key | does |
|---|---|---|
| any | `q` | quit, unless you are typing a filter |
| any | `ctrl+c` | quit, even while typing a filter |
| browse | `↑` `↓` / `k` `j` | move |
| browse | `enter` | add the pokemon to your team of three, or drop it if it is already there |
| browse | `backspace` | drop the last pokemon added |
| browse | `/` | filter by name or type: `enter` applies it, `esc` cancels it |
| browse | `esc` | clear the filter |
| browse | `ctrl+r` | open a battle with that team |
| browse | `b` | the battle lobby |
| browse | `g` | back to the last battle you were in |
| lobby | `↑` `↓` / `k` `j` | choose a waiting battle |
| lobby | `enter` | join it: pick a team first |
| lobby | `n` | open a new battle: pick a team first |
| lobby | `r` | refresh now; it also refreshes itself |
| lobby | `g` | back to the last battle you were in |
| lobby | `esc` | back to browse |
| team picker | `↑` `↓` / `k` `j` | move |
| team picker | `enter` | add the pokemon; the third one starts the battle |
| team picker | `backspace` | drop the last pokemon added |
| team picker | `/` | filter, as on browse |
| team picker | `tab` | start with the pokemon picked so far |
| team picker | `esc` | back to the lobby, dropping the picks |
| battle | `tab` / `shift+tab` | move between your pokemon, its move and the target |
| battle | `↑` `↓` / `k` `j` | change your pokemon or the target, whichever is selected |
| battle | `←` `→` / `h` `l` | change the move |
| battle | `enter` | attack |
| battle | `esc` | back to the lobby; `g` returns to the battle |

The battle keys other than `esc` and `q` only work on your turn. A team
with fewer than three pokemon is filled at random by the server.

### Battles need a trainer

`pokedex-tui` cannot register a trainer. Browsing works without one,
but `b` and `ctrl+r` need one, so register with the CLI first and then
start the TUI:

```sh
pokedex-cli register <trainer-name>
pokedex-tui
```

The TUI reads the trainer once, when it starts, from
`pokedex/trainer.json` in your user config directory. Register against
the same API the TUI talks to: both read `POKEDEX_URL`.

It talks to the deployed API by default. Point it at a local one with
`POKEDEX_URL`:

```sh
POKEDEX_URL=http://127.0.0.1:3000 pokedex-tui
```

`pokedex-tui update` replaces the binary with the newest release.

## Build

```sh
make build            # compile
make run ARGS='...'   # run without installing
```

Releases are built by CI and published to GitHub Releases;
`pokedex-tui update` pulls the newest one.

## Testing

```sh
make test             # go vet and go test -race. What CI runs.
```

The API client this uses is generated in `../pokedex`. Regenerate it with
`make regen` from the repository root; this directory has no spec of its
own.

## Deploy

Not deployed — this is a binary people install, not a service. CI
attaches one per platform to a GitHub Release when the version in
`VERSION` changes.
