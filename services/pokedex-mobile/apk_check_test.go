package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// javaHome is what JAVA_HOME holds in a case, which decides the javac
// gogio compiles with.
type javaHome int

const (
	noJavaHome  javaHome = iota // unset: gogio uses the javac on PATH
	jreJavaHome                 // a runtime with no bin/javac
	jdkJavaHome                 // a JDK whose bin/javac works
)

// sdkLayout is what the stand-in Android SDK holds.
type sdkLayout int

const (
	fullSDK          sdkLayout = iota // build-tools and a platform gogio uses
	noBuildTools                      // a platform, no build-tools
	noPlatform                        // build-tools, no platforms
	unusablePlatform                  // build-tools, and only a platform gogio skips
)

// `make apk-check` is judged by its exit status: a check that prints a
// problem and exits 0 passes in every script and CI step that runs it.
// It runs a copy of this directory's Makefile with stand-in tools first
// on PATH, so the machine's own JDK and Android SDK do not decide the
// result. The NDK is not covered: apk-check leaves it to gogio.
func TestAPKCheckFailsWhenAToolIsMissingOrTooOld(t *testing.T) {
	if _, err := exec.LookPath("make"); err != nil {
		t.Skipf("make not installed: %v", err)
	}
	// The Makefile names this path in SHELL; a bash elsewhere on PATH
	// would not be the one make runs.
	if _, err := os.Stat("/bin/bash"); err != nil {
		t.Skipf("no /bin/bash, which the Makefile's SHELL names: %v", err)
	}
	// Read by the test, not only by make: go test caches a result
	// against the files the test process opens, so this is what makes a
	// change to the Makefile alone run the test again.
	makefile, err := os.ReadFile("Makefile")
	if err != nil {
		t.Fatal(err)
	}
	const (
		jdk17     = `echo 'openjdk version "17.0.9" 2023-10-17' >&2`
		works     = `exit 0`
		cannotRun = `echo 'Unable to locate a Java Runtime.' >&2; exit 1`
	)
	cases := []struct {
		name     string
		java     string // body of the stand-in java on PATH
		javac    string // body of the stand-in javac on PATH
		javaHome javaHome
		sdk      sdkLayout
		wantOK   bool
	}{
		{
			// macOS ships /usr/bin/java and /usr/bin/javac whether or
			// not a JDK is installed.
			name:   "java and javac stubs without a JDK",
			java:   cannotRun,
			javac:  cannotRun,
			sdk:    fullSDK,
			wantOK: false,
		},
		{
			name:   "JDK 8",
			java:   `echo 'java version "1.8.0_392"' >&2`,
			javac:  works,
			sdk:    fullSDK,
			wantOK: false,
		},
		{
			// d8 is Java 11 bytecode, so 11 builds an APK.
			name:   "JDK 11",
			java:   `echo 'openjdk version "11.0.22" 2024-01-16' >&2`,
			javac:  works,
			sdk:    fullSDK,
			wantOK: true,
		},
		{
			name:   "SDK without build-tools",
			java:   jdk17,
			javac:  works,
			sdk:    noBuildTools,
			wantOK: false,
		},
		{
			// gogio compiles against platforms/android-NN; it stops
			// before building anything when there is none.
			name:   "SDK without a platform",
			java:   jdk17,
			javac:  works,
			sdk:    noPlatform,
			wantOK: false,
		},
		{
			// gogio skips a platform whose suffix is not a number.
			name:   "SDK whose only platform gogio skips",
			java:   jdk17,
			javac:  works,
			sdk:    unusablePlatform,
			wantOK: false,
		},
		{
			// gogio uses $JAVA_HOME/bin/javac when JAVA_HOME is set,
			// so a javac on PATH does not save it.
			name:     "JAVA_HOME is a runtime without javac",
			java:     jdk17,
			javac:    works,
			javaHome: jreJavaHome,
			sdk:      fullSDK,
			wantOK:   false,
		},
		{
			name:     "JAVA_HOME is a JDK, PATH has only a javac stub",
			java:     jdk17,
			javac:    cannotRun,
			javaHome: jdkJavaHome,
			sdk:      fullSDK,
			wantOK:   true,
		},
		{
			// A Java runtime without a compiler, and JAVA_HOME unset:
			// gogio falls back to the javac on PATH, which cannot run.
			name:   "Java runtime on PATH, javac a stub",
			java:   jdk17,
			javac:  cannotRun,
			sdk:    fullSDK,
			wantOK: false,
		},
		{
			name:   "JDK 17 and build-tools",
			java:   jdk17,
			javac:  works,
			sdk:    fullSDK,
			wantOK: true,
		},
		{
			name:   "JDK 21 behind a JAVA_TOOL_OPTIONS notice",
			java:   `echo 'Picked up JAVA_TOOL_OPTIONS: -Xmx1g' >&2; echo 'openjdk version "21-ea" 2023-09-19' >&2`,
			javac:  works,
			sdk:    fullSDK,
			wantOK: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bin := t.TempDir()
			writeStub(t, bin, "java", tc.java)
			writeStub(t, bin, "javac", tc.javac)
			writeStub(t, bin, "python3", "exit 0")
			sdk := t.TempDir()
			var sdkDirs []string
			switch tc.sdk {
			case fullSDK:
				sdkDirs = []string{"build-tools/34.0.0", "platforms/android-34"}
			case noBuildTools:
				sdkDirs = []string{"platforms/android-34"}
			case noPlatform:
				sdkDirs = []string{"build-tools/34.0.0"}
			case unusablePlatform:
				sdkDirs = []string{"build-tools/34.0.0", "platforms/android-preview"}
			default:
				t.Fatalf("unknown sdkLayout %d", tc.sdk)
			}
			for _, d := range sdkDirs {
				if err := os.MkdirAll(filepath.Join(sdk, filepath.FromSlash(d)), 0o755); err != nil {
					t.Fatal(err)
				}
			}

			// An empty directory, so a Makefile.local beside the real
			// Makefile cannot change what it checks.
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "Makefile"), makefile, 0o644); err != nil {
				t.Fatal(err)
			}

			cmd := exec.Command("make", "--no-print-directory", "apk-check")
			cmd.Dir = dir
			cmd.Env = append(envWithout("PATH", "ANDROID_HOME", "BUILD_TOOLS", "JAVA_HOME",
				"MAKEFLAGS", "MFLAGS", "GNUMAKEFLAGS", "MAKELEVEL", "MAKEFILES"),
				"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
				"ANDROID_HOME="+sdk,
			)
			if tc.javaHome != noJavaHome {
				home := t.TempDir()
				if tc.javaHome == jdkJavaHome {
					if err := os.MkdirAll(filepath.Join(home, "bin"), 0o755); err != nil {
						t.Fatal(err)
					}
					writeStub(t, filepath.Join(home, "bin"), "javac", works)
				}
				cmd.Env = append(cmd.Env, "JAVA_HOME="+home)
			}
			out, err := cmd.CombinedOutput()
			if gotOK := err == nil; gotOK != tc.wantOK {
				t.Errorf("make apk-check succeeded = %v, want %v (err: %v)\n%s", gotOK, tc.wantOK, err, out)
			}
		})
	}
}

func writeStub(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// envWithout is the test process's environment minus the named variables.
func envWithout(names ...string) []string {
	var env []string
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); !slices.Contains(names, name) {
			env = append(env, kv)
		}
	}
	return env
}
