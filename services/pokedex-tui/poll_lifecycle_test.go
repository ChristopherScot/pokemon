package main

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/christopherscot/pokemon/services/pokedex/api"
)

func TestAnAttackReplyDoesNotStartAnotherPollChain(t *testing.T) {
	m := modelInBattle(t)

	// An attack reply can start a damage animation without scheduling a poll.
	_, cmd := m.Update(battleMsg{id: "abc", battle: battleAt(2), polled: false})
	if polls := pollsIn(cmd); polls != 0 {
		t.Errorf("an attack reply armed %d poll(s), want 0 - re-arming here adds "+
			"a poll chain per turn that never stops", polls)
	}
}

// pollsIn counts battle replies from a command or batch, ignoring frame ticks.
func pollsIn(cmd tea.Cmd) int {
	if cmd == nil {
		return 0
	}
	msg := cmd()
	switch v := msg.(type) {
	case battleMsg:
		return 1
	case tea.BatchMsg:
		n := 0
		for _, c := range v {
			n += pollsIn(c)
		}
		return n
	}
	return 0
}

func TestAPollReplyKeepsPolling(t *testing.T) {
	m := modelInBattle(t)
	_, cmd := m.Update(battleMsg{id: "abc", battle: battleAt(2), polled: true})
	if polls := pollsIn(cmd); polls != 1 {
		t.Errorf("a poll reply armed %d poll(s), want exactly 1 - the chain must "+
			"re-arm itself or the battle stops updating, but only once", polls)
	}
}

// Setting battle.err on the first miss would replace the board with an
// error message while the client still has retries left.
func TestOneMissedPollKeepsTheBattleOnScreen(t *testing.T) {
	m := modelInBattle(t)
	out, _ := m.Update(battleMsg{id: "abc", err: errors.New("connection reset"), polled: true})
	got := out.(model)

	if got.battle == nil {
		t.Fatal("one missed poll dropped the battle entirely")
	}
	if got.battle.err != nil {
		t.Errorf("one missed poll set a fatal error (%v); the retry budget is %d, "+
			"so the battle should stay on screen", got.battle.err, maxPollMisses)
	}
	if got.battle.misses != 1 {
		t.Errorf("misses = %d, want 1", got.battle.misses)
	}
	if v := got.View().Content; !strings.Contains(strings.ToLower(v), "pikachu") {
		t.Errorf("the battle vanished from the view after one missed poll:\n%s", v)
	}
}

func TestEnoughMissedPollsGivesUp(t *testing.T) {
	m := modelInBattle(t)
	var out tea.Model = m
	for i := 0; i < maxPollMisses; i++ {
		out, _ = out.(model).Update(battleMsg{id: "abc", err: errors.New("gone"), polled: true})
	}
	got := out.(model)
	if got.battle != nil {
		t.Errorf("after %d misses the battle is still open; the budget should be spent",
			maxPollMisses)
	}
	if got.screen != screenLobby {
		t.Errorf("after the budget is spent the screen is %v, want the lobby", got.screen)
	}
}

func modelInBattle(t *testing.T) model {
	t.Helper()
	bs := testBattleState(t)
	bs.applyBattle(battleAt(1))
	return model{screen: screenBattle, battle: bs, bc: bs.client}
}

func battleAt(version int) *api.Battle {
	return twoSided(version,
		[]api.BattlePokemon{mon("pikachu", 95, 95, false)},
		[]api.BattlePokemon{mon("onix", 95, 95, false)})
}

// A poll can finish after the player switches battles. Its version number
// must stay out of the new battle's animation state.
func TestAReplyForAnAbandonedBattleIsDropped(t *testing.T) {
	m := modelInBattle(t) // in battle "abc"

	stale := twoSided(9,
		[]api.BattlePokemon{mon("snorlax", 10, 200, false)},
		[]api.BattlePokemon{mon("mew", 1, 100, false)})
	stale.ID = "gone"

	out, cmd := m.Update(battleMsg{id: "gone", polled: true, battle: stale})
	got := out.(model)

	if got.battle.battle != nil && got.battle.battle.ID != "abc" {
		t.Errorf("a reply for battle %q was applied to battle %q",
			"gone", got.battle.id)
	}
	if got.battle.seen == 9 {
		t.Error("the abandoned battle's version overwrote seen; real updates " +
			"at lower versions will stop animating")
	}
	if pollsIn(cmd) != 0 {
		t.Error("the orphaned chain re-armed itself; dropping the reply is what " +
			"lets it die")
	}
}

func TestASecondVersionBumpDoesNotDoubleTheFrameRate(t *testing.T) {
	m := modelInBattle(t)

	out, _ := m.Update(battleMsg{id: "abc", polled: true, battle: battleAt(2)})
	first := out.(model)
	if !first.animating {
		t.Fatal("the first version bump did not start a frame chain")
	}

	out2, cmd := first.Update(battleMsg{id: "abc", polled: true, battle: battleAt(3)})
	if ticksIn(cmd) != 0 {
		t.Error("a version bump during an animation started a second frame " +
			"chain; both call advance(), so everything animates at double speed")
	}
	if !out2.(model).animating {
		t.Error("the flag was cleared while a chain is still running")
	}
}

// ticksIn counts frame ticks scheduled by a command or batch.
func ticksIn(cmd tea.Cmd) int {
	if cmd == nil {
		return 0
	}
	switch v := cmd().(type) {
	case frameMsg:
		return 1
	case tea.BatchMsg:
		n := 0
		for _, c := range v {
			n += ticksIn(c)
		}
		return n
	}
	return 0
}
