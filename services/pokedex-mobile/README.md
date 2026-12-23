# pokedex-mobile

Owned by me-myself-and-i.

## Usage

The pokédex and a full battle, as an Android app. Go and
[Gio](https://gioui.org/) — one codebase, no Java or Kotlin.

Five screens: register, browse, lobby, team picker, battle.

The Android build talks to the deployed API (`api_android.go`), so a
phone needs nothing running alongside it. The desktop build is for
development and talks to a local API at `http://127.0.0.1:3000`
(`api_desktop.go`): start one from the repository root with `make run`,
or `make run-api` for the API alone. `POKEDEX_URL` overrides either
default; from the repository root, `make run-mobile` points it at
`PORT_API` unless you have set it.

On first launch it looks for a saved trainer. On a desktop that is the
same identity file the CLI writes, so a terminal and a window share a
trainer; on Android each app has its own storage, so it asks for a name
instead — which is what the register screen is for. Browsing uses the
API above, while the lobby and battles use the server the trainer
registered with.

`make run` opens it in a window on your desktop, which is the fast way
to work on it. `make apk` builds something a phone can install.

## Install

On your phone, open https://github.com/ChristopherScot/pokemon/releases
and take the newest release that has `pokedex-mobile.apk` — this
repository releases several tools, so the one GitHub marks Latest may be
another's. Download the APK and open it. Android asks permission to
install from that source the first time. Uninstall any earlier version
first: each release is signed with a new debug key (see Build).
Uninstalling deletes the saved trainer, and the server hands out its token
only once, so you register again. Pick a new name: the server keeps the old
one until it has gone unused for a while.

## Build

```sh
make run              # on your desktop, in a window
make apk              # an installable Android APK
make apk-check        # checks the tools make apk needs, except the NDK
```

`make apk` needs the Android SDK in `ANDROID_HOME`, with build-tools, a
platform (`platforms/android-NN`) and an NDK; a JDK 11 or newer, because
build-tools' `d8` is Java 11 bytecode (`sdkmanager`, which installs the
SDK, needs 17, and CI uses 17); and `python3`.
`make apk-check` runs the checks
`make apk` runs first. They cover all of these except the NDK, which
gogio reports itself before it compiles anything, and they check the
`javac` gogio uses (`$JAVA_HOME/bin/javac` when `JAVA_HOME` is set), so
a Java runtime without a compiler fails them. gogio is installed on
first use.

The APK is signed with a debug key, which is enough for a phone to
install after allowing unknown sources. Locally that is the Android
debug key in `~/.android/debug.keystore`, which `make apk` creates if it
is missing and then reuses, so your own builds upgrade one another. CI
makes a new key on every run. Android identifies an app by (app id,
signing key) and refuses an upgrade signed with a different key, so a
release cannot replace an earlier release or a local build, nor a local
build a release: uninstall first. A local build is also versionCode 1
(`VERSION_CODE`) and CI uses its run number, so a local build over a
release is refused as a downgrade too.

## Testing

```sh
make test             # go vet and go test -race. CI runs this and make build.
```

The API client this uses is generated in `../pokedex`. Regenerate it with
`make regen` from the repository root; this directory has no spec of its
own.

## Deploy

CI builds a signed APK and attaches it to a GitHub Release when the
version in `VERSION` changes. There is no store listing; people install
the APK directly.
