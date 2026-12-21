# pokedex-mobile
#
# Copied from homelabctl's go-mobile template and kept by hand since.
# Nothing regenerates it, so a template fix arrives only when someone
# carries it across: by hand, or by running `homelabctl init
# --overwrite Makefile` and reviewing the diff, since that replaces the
# whole file and drops what differs here. The API client it uses is
# generated in ../pokedex; regenerate it with `make regen` from the
# repository root.

SHELL := /bin/bash
.DEFAULT_GOAL := help

.PHONY: help
help:
	@echo "pokedex-mobile"
	@echo
	@echo "  make build      compile for the desktop (TARGET=apk for Android)"
	@echo "  make test       vet and tests (what CI runs)"
	@echo "  make run        run it in a window"
	@echo "  make apk        build an installable Android APK"
	@echo "  make apk-check  check the tools make apk needs, except the NDK"
	@echo "  make regen      tidy go.mod and go.sum"
	@echo "  make clean      remove build output"
ifneq (,$(wildcard Makefile.local))
	@$(MAKE) --no-print-directory help-local 2>/dev/null || true
endif

TARGET ?= desktop

# Changing APPID makes it a DIFFERENT app to Android, so an install sits
# beside the old one rather than upgrading it.
APPID   ?= com.github.christopherscot.pokemon.services.pokedex_mobile
APPNAME ?= Pokedex Mobile
MINSDK  ?= 31

# Android's integer versionCode must increase on every release or a phone
# refuses the upgrade as a downgrade.
VERSION_CODE ?= 1
VERSION      ?= $(shell head -n1 VERSION 2>/dev/null || echo v0.0.1)

# Newest build-tools installed; pinning here would break on a runner bump.
BUILD_TOOLS ?= $(shell ls -d "$(ANDROID_HOME)"/build-tools/* 2>/dev/null | sort -V | tail -1)
APKSIGNER   ?= $(BUILD_TOOLS)/apksigner
KEYSTORE    ?= $(HOME)/.android/debug.keystore

.PHONY: build
build: build-$(TARGET)

# `go build ./...` compiles every package and throws the binary away, so
# -o and the package are load-bearing.
.PHONY: build-desktop
build-desktop:
	go build -o pokedex-mobile .

# gogio wants major.minor.patch.versioncode - FOUR components. Three is
# rejected with an error that does not say which one is missing.
.PHONY: build-apk
build-apk: apk-tools
	@command -v gogio >/dev/null || go install gioui.org/cmd/gogio@latest
	gogio -target android -appid $(APPID) -name '$(APPNAME)' \
		-version "$(patsubst v%,%,$(VERSION)).$(VERSION_CODE)" \
		-minsdk $(MINSDK) -ldflags "-X main.version=$(VERSION)" \
		-o pokedex-mobile.raw.apk .
	@$(MAKE) --no-print-directory repack

# Rewrite native libraries as STORED and 16 KB aligned, then re-sign.
# gogio deflates them and Android mmaps a .so straight out of the APK, so
# a compressed one cannot be installed. `zipalign -p 16` alone does NOT
# fix it: it leaves compressed entries alone.
.PHONY: repack
repack:
	@python3 repack_apk.py pokedex-mobile.raw.apk pokedex-mobile.aligned.apk
	@if [ ! -f "$(KEYSTORE)" ]; then \
		mkdir -p "$(dir $(KEYSTORE))"; \
		keytool -genkeypair -keystore "$(KEYSTORE)" -storepass android \
			-keypass android -alias androiddebugkey -keyalg RSA \
			-keysize 2048 -validity 10000 \
			-dname "CN=Android Debug,O=Android,C=US"; \
	fi
	@"$(APKSIGNER)" sign \
		--ks "$(KEYSTORE)" --ks-pass pass:android --key-pass pass:android \
		--ks-key-alias androiddebugkey \
		--v1-signing-enabled true --v2-signing-enabled true \
		--v3-signing-enabled true --v4-signing-enabled false \
		--out pokedex-mobile.apk pokedex-mobile.aligned.apk
	@"$(APKSIGNER)" verify --print-certs pokedex-mobile.apk
	@rm -f pokedex-mobile.raw.apk pokedex-mobile.aligned.apk
	@python3 check_apk.py pokedex-mobile.apk
	@echo "built pokedex-mobile.apk ($(VERSION))"

# Report missing tools up front, or the build reaches apksigner and fails
# with "command not found" that says nothing about the Android SDK.
#
# build-tools' d8 is Java 11 bytecode, so the java it runs must be 11 or
# newer. `java -version` reports Java 8 and older as 1.x, so for those
# the major version is the second number.
#
# Each Java tool is checked where the build finds it: d8 and apksigner
# run the java on PATH; gogio compiles with $JAVA_HOME/bin/javac, or the
# javac on PATH when JAVA_HOME is unset. The NDK is not checked here:
# gogio looks for it in several places and reports a missing one before
# it compiles anything.
#
# The platform check follows gogio's rule: it compiles against the
# newest platforms/android-NN and skips any whose NN is not a number.
.PHONY: apk-tools
apk-tools:
	@fail=0; \
	[ -n "$(ANDROID_HOME)" ] || { \
		echo "ANDROID_HOME is unset - the Android SDK is needed to build an APK"; fail=1; }; \
	[ -n "$(BUILD_TOOLS)" ] || { \
		echo "no build-tools under $(ANDROID_HOME) - install them with sdkmanager"; fail=1; }; \
	ls -d "$(ANDROID_HOME)"/platforms/android-* 2>/dev/null | grep -Eq '/android-[0-9]+$$' || { \
		echo "no platforms/android-NN under $(ANDROID_HOME) - install a platform with sdkmanager"; fail=1; }; \
	jv=$$(java -version 2>&1 | awk -F'"' '/ version "/ {print $$2; exit}'); \
	jmajor=$${jv%%[!0-9]*}; [ "$$jmajor" = 1 ] && jmajor=$$(echo "$$jv" | cut -d. -f2); \
	if [ -z "$$jv" ]; then \
		echo "no working java - java is missing or a stub that cannot run; d8 needs Java 11+"; fail=1; \
	elif ! [ "$$jmajor" -ge 11 ] 2>/dev/null; then \
		echo "java is $$jv - d8 needs Java 11+"; fail=1; \
	fi; \
	javac="$${JAVA_HOME:+$$JAVA_HOME/bin/}javac"; \
	"$$javac" -version >/dev/null 2>&1 || { \
		echo "no working $$javac - gogio compiles with it, so a JDK is needed, not only a runtime"; fail=1; }; \
	command -v python3 >/dev/null || { echo "no python3 - needed to repack the APK"; fail=1; }; \
	[ $$fail = 0 ] || exit 1

# -race matches CI.
.PHONY: test
test:
	go vet ./...
	go test -race ./...

.PHONY: run
run:
	go run . $(ARGS)

.PHONY: apk
apk:
	@$(MAKE) --no-print-directory build TARGET=apk

# The checks make apk runs first, which leave the NDK to gogio. gogio
# itself is not required: make apk installs it.
.PHONY: apk-check
apk-check: apk-tools
	@command -v gogio >/dev/null && echo "gogio present" || echo "gogio missing (make apk installs it)"
	@echo "tools OK (gogio checks the NDK itself)"

.PHONY: regen
regen:
	go mod tidy

.PHONY: clean
clean:
	go clean
	rm -f pokedex-mobile pokedex-mobile*.apk

# Optional: a Makefile.local beside this file adds targets of your own;
# define help-local there to list them in `make help`.
-include Makefile.local
