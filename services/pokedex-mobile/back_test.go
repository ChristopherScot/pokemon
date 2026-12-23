package main

import (
	"testing"

	"gioui.org/io/key"
)

func TestBackNavigatesRatherThanExiting(t *testing.T) {
	h := newHarness(t)
	h.ui.id.Name = "ash"
	h.ui.bc = testClient(t)

	h.ui.screen = screenLobby
	if consumed := h.ui.handleBack(h.gtx()); !consumed {
		t.Error("back from the lobby was not consumed; Android would close the app")
	}
	if h.ui.screen != screenBrowse {
		t.Errorf("back from the lobby went to %v, want browse", h.ui.screen)
	}

	// handleBack returns false at the root of the navigation stack.
	h.ui.screen = screenBrowse
	if consumed := h.ui.handleBack(h.gtx()); consumed {
		t.Error("back from the Pokedex was consumed; the app can never be closed")
	}
}

func TestBackConfirmsBeforeLeavingABattle(t *testing.T) {
	h := newHarness(t)
	h.ui.id.Name = "ash"
	h.ui.bc = testClient(t)
	h.ui.screen = screenBattle
	h.ui.battle = testBattle("ash", "misty")

	h.ui.handleBack(h.gtx())
	if h.ui.screen != screenBattle {
		t.Fatal("one back press left a live battle without confirming")
	}
	if h.ui.status == "" {
		t.Error("nothing told the player a second press would leave")
	}
	h.ui.handleBack(h.gtx())
	if h.ui.screen == screenBattle {
		t.Error("a second back press did not leave the battle")
	}
}

// Undo the last pick before asking the player to leave.
func TestBackUndoesASelectionFirst(t *testing.T) {
	h := newHarness(t)
	h.ui.id.Name = "ash"
	h.ui.bc = testClient(t)
	h.ui.screen = screenBattle
	h.ui.battle = testBattle("ash", "misty")
	h.ui.sel.haveAttacker = true

	h.ui.handleBack(h.gtx())
	if h.ui.sel.haveAttacker {
		t.Error("back did not undo the attacker selection")
	}
	if h.ui.screen != screenBattle {
		t.Error("back left the battle instead of undoing the selection")
	}
}

var _ = key.NameBack
