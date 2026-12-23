package main

import (
	"errors"
	"fmt"
	"testing"

	"github.com/christopherscot/pokemon/services/pokedex/api"
	"github.com/christopherscot/pokemon/services/pokedex/battleclient"
)

// A stale token requires a fresh registration. This path also clears the
// saved trainer in the user's config directory.
func TestAStaleIdentitySendsYouBackToRegister(t *testing.T) {
	a := newUI(nil)
	a.screen = screenBrowse
	a.id = battleclient.Identity{Name: "ash", Token: "gone"}

	a.apply(result{kind: resBattle, err: fmt.Errorf("getting battle: %w",
		battleclient.ErrStaleIdentity)})

	if a.screen != screenRegister {
		t.Errorf("screen is %v after a stale identity, want screenRegister - the "+
			"status tells the player to register again, so there has to be a way",
			a.screen)
	}
	if a.id.Token != "" {
		t.Error("the dead token was kept; the next request repeats the failure")
	}
	if a.status == "" {
		t.Error("no status explaining why the player is back at register")
	}
}

func TestATimeoutDoesNotSendYouBackToRegister(t *testing.T) {
	a := newUI(nil)
	a.screen = screenBrowse
	a.id = battleclient.Identity{Name: "ash", Token: "good"}

	a.apply(result{kind: resBattle, err: errors.New("context deadline exceeded")})

	if a.screen == screenRegister {
		t.Error("a timeout sent the player back to register and discarded their " +
			"identity; only a stale identity should do that")
	}
	if a.id.Token != "good" {
		t.Error("a timeout discarded a perfectly good token")
	}
}

// Use different values for Version and len(Log) to catch a mix-up.
func TestTheWatchCursorIsTheVersion(t *testing.T) {
	a := newUI(nil)
	b := &api.Battle{
		ID: "abc", Status: api.BattleStatusActive, Version: 7,
		Turn: api.NewOptString("gary"),
		Log: []api.BattleEvent{
			{Text: "one"}, {Text: "two"}, {Text: "three"},
		},
	}
	a.apply(result{kind: resBattle, battle: b})

	if a.lastVersion != 7 {
		t.Errorf("watch cursor = %d, want 7 (the version); it was being set to "+
			"len(Log) = %d, which Watch compares against Version",
			a.lastVersion, len(b.Log))
	}
}

func TestTheMonogramSurvivesAnyName(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"pikachu", "P"},
		{"", "?"},      // Empty input needs a fallback.
		{"Ωmega", "Ω"}, // The first rune spans two bytes.
		{"élodie", "É"},
	} {
		if got := initial(tc.in); got != tc.want {
			t.Errorf("initial(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
