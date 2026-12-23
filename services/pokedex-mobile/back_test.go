package main

import (
	"testing"

	"gioui.org/widget"
)

// These press back the way Android does, through the router, because what
// Android does next depends on Gio's answer, not on what the app's handler
// decides: see pressBack.

func backHarness(t *testing.T, on screen) *harness {
	t.Helper()
	h := newHarness(t)
	h.ui.id.Name = "ash"
	h.ui.bc = testClient(t)
	h.ui.screen = on
	h.frame()
	return h
}

// The Pokedex and the register screen are where the app starts, so back
// there is Android's and takes the app off screen, also while typing in
// their text field.
func TestBackOnAScreenTheAppStartsOnLeavesTheApp(t *testing.T) {
	for _, tc := range []struct {
		name  string
		on    screen
		field func(*ui) *widget.Editor // focused before the press, if set
		hint  string
	}{
		{"browse", screenBrowse, nil, ""},
		{"browse searching", screenBrowse, func(a *ui) *widget.Editor { return &a.filter }, "Search the Pokedex"},
		{"register", screenRegister, nil, ""},
		{"register typing", screenRegister, func(a *ui) *widget.Editor { return &a.nameInput }, "trainer name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := backHarness(t, tc.on)
			if tc.field != nil {
				h.tapOn(tc.hint)
				if !h.rtr.Source().Focused(tc.field(h.ui)) {
					t.Fatalf("tapping %q did not focus it", tc.hint)
				}
			}
			if h.pressBack() {
				t.Errorf("the app kept back on %v, so back can never take it off screen", tc.on)
			}
		})
	}
}

// Back from any other screen goes to the Pokedex rather than out of the
// app, and the press after it leaves.
func TestBackGoesToThePokedexAndThenLeaves(t *testing.T) {
	for _, from := range []screen{screenLobby, screenTeam} {
		t.Run(from.String(), func(t *testing.T) {
			h := backHarness(t, from)
			if !h.pressBack() {
				t.Fatalf("the app gave back on %v to Android, which takes it off screen", from)
			}
			if h.ui.screen != screenBrowse {
				t.Fatalf("back from %v went to %v, want the Pokedex", from, h.ui.screen)
			}
			if h.pressBack() {
				t.Error("the app kept back on the Pokedex it had just gone back to")
			}
		})
	}
}

// Reaching the Pokedex by a tap rather than by back leaves back there to
// Android just the same.
func TestBackLeavesTheAppOnThePokedexReachedByATap(t *testing.T) {
	for _, tc := range []struct {
		name string
		from screen
		tap  func(h *harness)
	}{
		{"Back to Pokedex button", screenTeam, func(h *harness) { h.tapOn("Back to Pokedex") }},
		{"Pokedex tab", screenLobby, func(h *harness) { h.tapTab("Pokedex") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := backHarness(t, tc.from)
			tc.tap(h)
			if h.ui.screen != screenBrowse {
				t.Fatalf("the %s went to %v, want %v", tc.name, h.ui.screen, screenBrowse)
			}
			if h.pressBack() {
				t.Errorf("the app kept back on the Pokedex after the %s", tc.name)
			}
		})
	}
}

func TestBackConfirmsBeforeLeavingABattle(t *testing.T) {
	h := backHarness(t, screenBattle)
	h.ui.battle = testBattle("ash", "misty")
	h.frame()

	if !h.pressBack() {
		t.Fatal("the app gave back in a live battle to Android, which takes it off screen")
	}
	if h.ui.screen != screenBattle {
		t.Fatal("one back press left a live battle without confirming")
	}
	if h.ui.status == "" {
		t.Error("nothing told the player a second press would leave")
	}
	if !h.pressBack() {
		t.Fatal("the app gave the confirming back press to Android")
	}
	if h.ui.screen != screenLobby {
		t.Errorf("a second back press went to %v, want the lobby", h.ui.screen)
	}
}

// Mid-turn, back undoes the selection so the gesture agrees with the on-screen Back button.
func TestBackUndoesASelectionFirst(t *testing.T) {
	h := backHarness(t, screenBattle)
	h.ui.battle = testBattle("ash", "misty")
	h.ui.sel.haveAttacker = true
	h.frame()

	if !h.pressBack() {
		t.Fatal("the app gave back mid-turn to Android, which takes it off screen")
	}
	if h.ui.sel.haveAttacker {
		t.Error("back did not undo the attacker selection")
	}
	if h.ui.screen != screenBattle {
		t.Error("back left the battle instead of undoing the selection")
	}
}

// handleBack is safe to call on any screen, not only from claimBack: where
// back is Android's it leaves the screen alone, so no caller can skip
// registration by sending the register screen to the Pokedex.
func TestHandleBackLeavesAScreenWhereBackIsAndroids(t *testing.T) {
	for _, on := range []screen{screenBrowse, screenRegister} {
		a := newUI(nil)
		a.screen = on
		a.handleBack()
		if a.screen != on {
			t.Errorf("handleBack on %v went to %v, want it left alone", on, a.screen)
		}
	}
}
