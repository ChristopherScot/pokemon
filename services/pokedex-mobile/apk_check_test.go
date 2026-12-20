package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// `make apk-check` is judged by its exit status: a check that prints a
// problem and exits 0 passes in every script and CI step that runs it.
// It runs against this directory's Makefile with stand-in tools first on
// PATH, so the machine's own JDK and Android SDK do not decide the result.
func TestAPKCheckFailsOnWhatWouldFailTheBuild(t *testing.T) {
	for _, tool := range []string{"make", "bash"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed: %v", tool, err)
		}
	}
	const jdk17 = `echo 'openjdk version "17.0.9" 2023-10-17' >&2`
	cases := []struct {
		name       string
		java       string // body of the stand-in java
		buildTools bool
		wantOK     bool
	}{
		{
			// macOS ships /usr/bin/java whether or not a JDK is installed.
			name:       "java stub without a JDK",
			java:       `echo 'Unable to locate a Java Runtime.' >&2; exit 1`,
			buildTools: true,
		},
		{
			name:       "JDK 8",
			java:       `echo 'java version "1.8.0_392"' >&2`,
			buildTools: true,
		},
		{
			// d8 is Java 11 bytecode, so 11 builds an APK.
			name:       "JDK 11",
			java:       `echo 'openjdk version "11.0.22" 2024-01-16' >&2`,
			buildTools: true,
			wantOK:     true,
		},
		{
			name: "SDK without build-tools",
			java: jdk17,
		},
		{
			name:       "JDK 17 and build-tools",
			java:       jdk17,
			buildTools: true,
			wantOK:     true,
		},
		{
			name:       "JDK 21 behind a JAVA_TOOL_OPTIONS notice",
			java:       `echo 'Picked up JAVA_TOOL_OPTIONS: -Xmx1g' >&2; echo 'openjdk version "21-ea" 2023-09-19' >&2`,
			buildTools: true,
			wantOK:     true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bin := t.TempDir()
			writeStub(t, bin, "java", tc.java)
			writeStub(t, bin, "python3", "exit 0")
			sdk := t.TempDir()
			if tc.buildTools {
				if err := os.MkdirAll(filepath.Join(sdk, "build-tools", "34.0.0"), 0o755); err != nil {
					t.Fatal(err)
				}
			}

			cmd := exec.Command("make", "--no-print-directory", "apk-check")
			cmd.Env = append(envWithout("PATH", "ANDROID_HOME", "BUILD_TOOLS", "MAKEFLAGS", "MFLAGS", "MAKELEVEL"),
				"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
				"ANDROID_HOME="+sdk,
			)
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
next:
	for _, kv := range os.Environ() {
		for _, n := range names {
			if strings.HasPrefix(kv, n+"=") {
				continue next
			}
		}
		env = append(env, kv)
	}
	return env
}
