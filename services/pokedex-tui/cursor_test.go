package main

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/christopherscot/pokemon/services/pokedex/api"
	"github.com/christopherscot/pokemon/services/pokedex/battleclient"
	"github.com/christopherscot/pokemon/services/pokedex/battletext"
)

// serverMon sets the turn flags the API sends. The mon helper omits
// both flags, so battleclient falls back to !Fainted for both cursors
// and a test could miss a mix-up between attackers and targets.
func serverMon(name string, hp int, fainted, sideActive bool) api.BattlePokemon {
	p := mon(name, hp, 100, fainted)
	p.SetCanAct(api.NewOptBool(sideActive && !fainted))
	p.SetCanBeTargeted(api.NewOptBool(!sideActive && !fainted))
	return p
}

// On the opponent's side, CanAct is false even for valid targets.
func TestTheTargetCursorCanReachEveryLiveOpponent(t *testing.T) {
	theirs := []api.BattlePokemon{
		serverMon("onix", 95, false, false),
		serverMon("gengar", 120, false, false),
		serverMon("mew", 100, false, false),
	}

	seen := map[int]bool{0: true}
	at := 0
	for i := 0; i < len(theirs); i++ {
		at = nextPick(theirs, at, battleclient.CanBeTargeted)
		seen[at] = true
	}
	if len(seen) != len(theirs) {
		t.Errorf("the target cursor reached %d of %d opponents; gating it on "+
			"CanAct freezes it on the first, because the server publishes "+
			"CanAct false for the whole opposing side", len(seen), len(theirs))
	}
}

func TestTheTargetCursorSkipsTheFainted(t *testing.T) {
	theirs := []api.BattlePokemon{
		serverMon("onix", 95, false, false),
		serverMon("gengar", 0, true, false),
		serverMon("mew", 100, false, false),
	}
	if got := nextPick(theirs, 0, battleclient.CanBeTargeted); got != 2 {
		t.Errorf("target cursor moved to %d, want 2 - slot 1 has fainted", got)
	}
}

func TestTheAttackerCursorUsesCanAct(t *testing.T) {
	mine := []api.BattlePokemon{
		serverMon("pikachu", 0, true, true),
		serverMon("charmander", 99, false, true),
	}
	if got := nextPick(mine, 0, battleclient.CanAct); got != 1 {
		t.Errorf("attacker cursor moved to %d, want 1 - slot 0 has fainted", got)
	}
	// CanBeTargeted is false for both team members on the active side.
	if got := nextPick(mine, 0, battleclient.CanBeTargeted); got != 0 {
		t.Logf("sanity: CanBeTargeted is false on your own side, so it would "+
			"freeze the attacker cursor at %d", got)
	}
}

// Combine damage and fainting in one synthetic event to check which
// style wins. The server sends them as separate events.
func TestAKillingBlowIsStyledAsAFaintNotAsSuperEffective(t *testing.T) {
	ev := api.BattleEvent{
		Text:          "Charmander used Ember on Bulbasaur!",
		Target:        api.NewOptString("bulbasaur"),
		Damage:        api.NewOptInt(60),
		Effectiveness: api.NewOptFloat64(2),
		Fainted:       api.NewOptBool(true),
	}
	if got, want := battletext.Classify(ev), battletext.EventFainted; got != want {
		t.Fatalf("Classify = %v, want %v - the rest of this test assumes "+
			"fainting outranks effectiveness", got, want)
	}

	faint := impactStyle(battletext.EventFainted)
	super := impactStyle(battletext.EventSuperEffective)
	if faint.Render("x") == super.Render("x") {
		t.Error("a faint and a super-effective hit render identically; the " +
			"skull icon and the colour would be describing different events")
	}
}

func TestResistedIsClassifiedOnceForEveryPartOfTheRow(t *testing.T) {
	for _, e := range []float64{0.25, 0.5} {
		ev := api.BattleEvent{
			Text: "hit", Target: api.NewOptString("x"),
			Damage: api.NewOptInt(3), Effectiveness: api.NewOptFloat64(e),
		}
		if got := battletext.Classify(ev); got != battletext.EventResisted {
			t.Errorf("Classify(%v) = %v, want EventResisted", e, got)
		}
	}
}

// Exercise the key handler too. Passing a predicate to nextPick in a
// test can't catch battleKey passing the wrong one.
func TestPressingDownMovesTheTargetCursorOffTheFirstOpponent(t *testing.T) {
	mine := []api.BattlePokemon{
		serverMon("pikachu", 100, false, true),
		serverMon("eevee", 100, false, true),
	}
	theirs := []api.BattlePokemon{
		serverMon("onix", 95, false, false),
		serverMon("gengar", 120, false, false),
	}

	bs := testBattleState(t)
	bs.applyBattle(twoSided(1, mine, theirs))
	bs.focus = focusTarget
	bs.pickTarget = 0

	// battleKey needs the player's identity to choose a side.
	m := model{screen: screenBattle, battle: bs, bc: bs.client}
	if _, _ = m.battleKey(tea.KeyPressMsg{Code: 'j', Text: "j"}); bs.pickTarget == 0 {
		t.Error("the target cursor did not move off slot 0; gated on CanAct it " +
			"finds nothing selectable, because the server publishes CanAct " +
			"false for the whole opposing side")
	}
}
