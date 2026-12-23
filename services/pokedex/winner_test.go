package main

import (
	"math/rand"
	"testing"

	"github.com/christopherscot/pokemon/services/pokedex/api"
)

// Finished battles must name a winner. Exercise random teams and legal
// turns here and force a self-knockout in the next test.
func TestEveryFinishedBattleHasAWinner(t *testing.T) {
	s := testService(t)
	ctx := t.Context()

	tokens := map[string]string{}
	for _, name := range []string{"ash", "gary"} {
		token, err := s.battles.registerTrainer(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		tokens[name] = token
	}

	const (
		games = 300
		// Bound the run because some matchups leave both teams immune.
		maxTurns = 200
	)
	pick := rand.New(rand.NewSource(1))
	var finished int

	for game := 0; game < games; game++ {
		opened, err := s.CreateBattle(ctx, &api.CreateBattle{},
			api.CreateBattleParams{XTrainerToken: tokens["ash"]})
		if err != nil {
			t.Fatalf("game %d: opening: %v", game, err)
		}
		created, ok := opened.(*api.Battle)
		if !ok {
			t.Fatalf("game %d: opening: %#v", game, opened)
		}
		joined, err := s.JoinBattle(ctx, &api.JoinBattle{},
			api.JoinBattleParams{ID: created.ID, XTrainerToken: tokens["gary"]})
		if err != nil {
			t.Fatalf("game %d: joining: %v", game, err)
		}
		b, ok := joined.(*api.Battle)
		if !ok {
			t.Fatalf("game %d: joining: %#v", game, joined)
		}

		for turn := 0; b.Status == api.BattleStatusActive && turn < maxTurns; turn++ {
			mover, _ := b.Turn.Get()
			me := sideOf(b, mover)
			attacker := chooseStanding(me, pick)
			target := chooseStanding(other(b, mover), pick)
			move := chooseMove(me.Team[attacker], pick)

			res, err := s.TakeTurn(ctx,
				&api.TakeTurn{Attacker: attacker, Move: move, Target: target},
				api.TakeTurnParams{ID: created.ID, XTrainerToken: tokens[mover]})
			if err != nil {
				t.Fatalf("game %d turn %d: %v", game, turn, err)
			}
			if b, ok = res.(*api.Battle); !ok {
				t.Fatalf("game %d turn %d rejected: %#v", game, turn, res)
			}
		}

		if b.Status != api.BattleStatusFinished {
			continue
		}
		finished++
		if winner, ok := b.Winner.Get(); !ok || winner == "" {
			t.Errorf("game %d finished with no winner", game)
		}
	}

	if finished < games*9/10 {
		t.Errorf("only %d of %d games finished; the test is checking too few", finished, games)
	}
}

// If confusion knocks out the last Pokemon, the opponent wins without
// having to attack.
func TestAConfusedSelfKnockoutNamesTheOpponent(t *testing.T) {
	b, ashToken, _ := activeBattle(t, testService(t))
	ash := b.sides[0].team
	ash[1].hp, ash[2].hp = 0, 0
	ash[0].hp, ash[0].confused = 1, true

	// alwaysZero rolls under the self-hit chance.
	if err := b.takeTurn(ashToken, 0, 0, 0, alwaysZero{}); err != nil {
		t.Fatal(err)
	}
	got := b.toAPI()
	if got.Status != api.BattleStatusFinished {
		t.Fatalf("status = %s, want finished: ash's last Pokemon knocked itself out", got.Status)
	}
	if winner, ok := got.Winner.Get(); !ok || winner != "gary" {
		t.Errorf("winner = %q (set: %v), want gary", winner, ok)
	}
}
