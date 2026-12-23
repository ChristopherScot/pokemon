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

// typeInto feeds keys to a running TUI. It returns the final model
// and reports whether the program quit before the deadline.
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
		// Run can return ErrProgramKilled for a panic or input error.
		// A panic also leaves us without a model.
		t.Fatalf("the program stopped on an error, not a key: %v", err)
	}
	return end.(model), true
}

// pressQuits checks the command Update returns for one key.
// A running TUI can process more input before a batched tea.Quit
// takes effect, so a follow-up key can't prove the first key was safe.
func pressQuits(t *testing.T, s screen, k tea.KeyPressMsg) bool {
	t.Helper()
	_, cmd := onScreen(t, s).Update(k)
	return quits(cmd)
}

// onScreen sizes the model and supplies the state each view needs.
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

// quits runs commands one at a time until one returns tea.QuitMsg.
// Use it for commands that return at once. It handles tea.Batch,
// but tea.Sequence hides its commands in an unexported message.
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

// The list receives unhandled keys. Its shortcuts mustn't quit the TUI.
func TestVDoesNotQuitTheScreensWithAList(t *testing.T) {
	for _, s := range []screen{screenBrowse, screenTeam} {
		if pressQuits(t, s, tea.KeyPressMsg{Code: 'v', Text: "v"}) {
			t.Errorf("v quit the TUI from the %v screen", s)
		}
	}
}

// Esc reaches the list on the browse screen to clear an applied filter.
func TestEscapeOnTheBrowseScreenDoesNotQuit(t *testing.T) {
	if pressQuits(t, screenBrowse, tea.KeyPressMsg{Code: tea.KeyEscape}) {
		t.Error("esc quit the TUI from the browse screen")
	}
}
