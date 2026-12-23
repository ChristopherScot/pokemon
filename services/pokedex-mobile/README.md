# pokedex-mobile

The `me-myself-and-i` team maintains the Android app and its desktop build.

## Play on Android

Open [Releases](https://github.com/ChristopherScot/pokemon/releases)
on your phone and find the newest release with `pokedex-mobile.apk`.
The repository also publishes the CLI and TUI there. Download the APK,
open it and allow Android to install from that source if prompted.
The phone needs access to
`https://pokemon.home.chrisscotmartin.com/api`.

CI signs APKs with a debug key that can change between releases.
Android requires the same key for an in-place upgrade. If the keys
differ, uninstalling the old app lets you install the new one, but
**uninstalling deletes your trainer token**. The server issues it
only once. Register a new name or wait for the old one to expire.
The server can free a name after seven days of inactivity if no
battles still refer to it.

Register a trainer if the app asks for a name. On the **Pokedex** tab,
search by name or type and tap three Pokémon in team order. Tap a
pick again to remove it.

Open **Lobby** and choose a battle.

- To host, tap **Open a new battle**, then **Start battle**. You can
  browse other tabs while you wait. The app brings you back to the
  battle when someone joins, and you move first.
- To join, tap a waiting trainer and confirm with **Join battle**.

On your turn, tap a Pokémon, a move and a target. If there's only one
target, tapping the move sends the turn.

If Android sends the Back press to the app, Back takes you from the
lobby or team screen to the Pokédex. In battle, Back first undoes your
selection. With no selection left, press Back twice to leave an active
battle.

## Run on desktop

The [Gio](https://gioui.org/) desktop build uses
`http://127.0.0.1:3000`. To try it with an in-memory API, run
`DATABASE_URL= PORT=3000 go run .` in `services/pokedex`. In a second
terminal, run `make run` in `services/pokedex-mobile`.

For PostgreSQL, follow the [repository setup](../../README.md), then
run `make run-api` and `make run-mobile` in separate terminals at the
repository root. Use the same `PORT_API` for both commands.

`POKEDEX_URL` overrides the default for browsing and registration.
The lobby and battles use the API address saved with your trainer.
On desktop the app shares `pokedex/trainer.json` in your user config
directory with the CLI and TUI.

## Build and test

Run these commands in `services/pokedex-mobile`. The stale-token test
can delete your saved trainer, so give it a temporary config directory.

```sh
make build             # desktop binary
tmp=$(mktemp -d) && HOME="$tmp" XDG_CONFIG_HOME="$tmp" make test
```

`make test` runs `go vet` and `go test -race`. To regenerate the shared
API client in `../pokedex`, run `make regen` from the repository root.

## Build an APK

Set `ANDROID_HOME` to an Android SDK with build-tools, a numbered
platform such as `platforms/android-35` and the NDK. Install Python 3
and a JDK. The build checks for Java 11 or newer. Use JDK 17 for
`sdkmanager` and to match CI. Add the directory where `go install`
writes binaries to your `PATH`.

```sh
make apk-check         # check the SDK layout, Java compiler and runtime, and Python
make apk               # install gogio if needed and build pokedex-mobile.apk
```

`make apk-check` looks for `javac` in `$JAVA_HOME/bin` if set or on `PATH`
otherwise. It reports a missing `gogio` without failing. The build
installs `gogio`, which checks for the NDK.

Local builds create `~/.android/debug.keystore` if missing and reuse it
for later builds. Android rejects a downgrade even with the same key.
`VERSION_CODE` defaults to 1 locally. CI uses the workflow run number.
After tests pass, CI publishes the APK and its checksum if the tip
commit on `main` changes this directory's `VERSION`.
