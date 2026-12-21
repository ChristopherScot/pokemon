package main

import (
	"context"
	"errors"
	"io"
	"os"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

const ctrlC = "\x03"

// typeInto runs the TUI as a real program on screen s, types keys into
// its input, and returns the model it exited with. quit is false when
// no key quit it before the deadline.
func typeInto(t *testing.T, s screen, keys string) (final model, quit bool) {
	t.Helper()

	in, typing, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	defer typing.Close()
	if _, err := typing.WriteString(keys); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	p := tea.NewProgram(onScreen(t, s),
		tea.WithContext(ctx),
		tea.WithInput(in),
		tea.WithOutput(io.Discard),
		tea.WithoutSignals(),
		tea.WithWindowSize(120, 40),
	)
	end, err := p.Run()
	if errors.Is(err, context.DeadlineExceeded) {
		return end.(model), false
	}
	if err != nil {
		// A panic or an input error, not a key: Run reports those as
		// ErrProgramKilled too, and after a panic there is no model.
		t.Fatalf("the program stopped on an error, not a key: %v", err)
	}
	return end.(model), true
}

// pressQuits presses one key through Update and reports whether the
// command it returns quits.
//
// A running program cannot show that a key did NOT quit: tea.Quit
// often comes back inside a batch, which the program runs
// concurrently, so keys typed after it are handled before it lands.
// Update's return value has no such race.
func pressQuits(t *testing.T, s screen, k tea.KeyPressMsg) bool {
	t.Helper()
	_, cmd := onScreen(t, s).Update(k)
	return quits(cmd)
}

// onScreen is a loaded, sized model showing screen s. The battle
// screen gets an empty battle, since it renders one.
func onScreen(t *testing.T, s screen) model {
	t.Helper()
	got, _ := loaded(t).Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m := got.(model)
	m.screen = s
	if s == screenBattle {
		m.battle = &battleState{}
	}
	return m
}

// quits runs cmd, and the commands of any batch it returns, and
// reports whether one of them quits. It runs them synchronously, so
// it suits keys whose commands return at once, and it cannot see
// inside a tea.Sequence, whose message type is unexported.
func quits(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	switch msg := cmd().(type) {
	case tea.QuitMsg:
		return true
	case tea.BatchMsg:
		for _, c := range msg {
			if quits(c) {
				return true
			}
		}
	}
	return false
}

func TestQQuitsFromEveryScreen(t *testing.T) {
	for _, s := range []screen{screenBrowse, screenLobby, screenTeam, screenBattle} {
		end, quit := typeInto(t, s, "q")
		if !quit {
			t.Errorf("q did not quit from the %v screen", s)
			continue
		}
		if end.screen != s {
			t.Errorf("q quit from the %v screen, not from %v where it was pressed", end.screen, s)
		}
	}
}

func TestCtrlCQuitsFromEveryScreen(t *testing.T) {
	for _, s := range []screen{screenBrowse, screenLobby, screenTeam, screenBattle} {
		if _, quit := typeInto(t, s, ctrlC); !quit {
			t.Errorf("ctrl+c did not quit from the %v screen", s)
		}
	}
}

func TestQuitKeysAreTypedIntoTheFilter(t *testing.T) {
	for _, s := range []screen{screenBrowse, screenTeam} {
		end, quit := typeInto(t, s, "/qv"+ctrlC)
		if !quit {
			t.Errorf("%v: ctrl+c did not quit while a filter was being typed", s)
			continue
		}
		if got := end.list.FilterInput.Value(); got != "qv" {
			t.Errorf("%v: filter is %q, want %q: a quit key was taken as a command", s, got, "qv")
		}
	}
}

// These screens pass every key they do not handle to the list, so a
// quit binding of the list's would quit from here.
func TestVDoesNotQuitTheScreensWithAList(t *testing.T) {
	for _, s := range []screen{screenBrowse, screenTeam} {
		if pressQuits(t, s, tea.KeyPressMsg{Code: 'v', Text: "v"}) {
			t.Errorf("v quit the TUI from the %v screen", s)
		}
	}
}

// esc is "back" in this TUI, and on the browse screen it reaches the list.
func TestEscapeOnTheBrowseScreenDoesNotQuit(t *testing.T) {
	if pressQuits(t, screenBrowse, tea.KeyPressMsg{Code: tea.KeyEscape}) {
		t.Error("esc quit the TUI from the browse screen")
	}
}
