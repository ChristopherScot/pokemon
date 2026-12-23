package main

// Run API requests off the UI goroutine so Gio can keep drawing frames.

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/christopherscot/pokemon/services/pokedex/api"
	"github.com/christopherscot/pokemon/services/pokedex/battleclient"
)

// apiBase selects the server for browsing and registration.
// Battles use the address saved with the trainer.
func apiBase() string {
	if v := strings.TrimSpace(os.Getenv("POKEDEX_URL")); v != "" {
		return v
	}
	return defaultAPI
}

// requestTimeout covers a whole request, including all pages of the Pokédex.
const requestTimeout = 15 * time.Second

// Give the opponent longer to move than a single API request takes.
const defaultWatchTimeout = 2 * time.Minute

type result struct {
	kind   resultKind
	dex    []api.Pokemon
	battle *api.Battle
	lobby  *api.WaitingList
	ident  battleclient.Identity
	err    error
	// battleID lets applyWatch discard replies for a previous battle.
	battleID string
}

type resultKind int

const (
	resDex resultKind = iota
	resBattle
	resLobby
	resRegistered
	// resWatchIdle lets the UI resume polling without showing a timeout.
	resWatchIdle
	// resWatch carries a new version or an error for battleID.
	resWatch
)

// go1 runs fn in the background. Capture the client before calling go1
// because useIdentity can replace u.bc while the request runs.
func (u *ui) go1(timeout time.Duration, fn func(context.Context) result) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		r := fn(ctx)
		// Android may pause the frame loop in the background. Dropping a
		// result could leave the UI busy after it resumes.
		select {
		case u.results <- r:
		case <-u.done:
			return
		}
		u.invalidate()
	}()
}

func (u *ui) loadDex() {
	client := u.api
	if client == nil {
		u.status = "no connection to the pokedex"
		return
	}
	u.busy = true
	u.go1(requestTimeout, func(ctx context.Context) result {
		var dex []api.Pokemon
		for mon, err := range client.ListPokemonIter(ctx, api.ListPokemonParams{}) {
			if err != nil {
				return result{kind: resDex, err: err}
			}
			dex = append(dex, mon)
		}
		return result{kind: resDex, dex: dex}
	})
}

func (u *ui) register(name string) {
	u.busy = true
	u.go1(requestTimeout, func(ctx context.Context) result {
		id, err := battleclient.Register(ctx, apiBase(), name, "pokedex-mobile")
		return result{kind: resRegistered, ident: id, err: err}
	})
}

func (u *ui) loadLobby() {
	bc := u.bc
	if bc == nil {
		u.status = "register a trainer first"
		return
	}
	u.go1(requestTimeout, func(ctx context.Context) result {
		l, err := bc.Lobby(ctx)
		return result{kind: resLobby, lobby: l, err: err}
	})
}

func (u *ui) createBattle(team []string) {
	bc := u.bc
	if bc == nil {
		return
	}
	u.busy = true
	u.go1(requestTimeout, func(ctx context.Context) result {
		b, err := bc.Create(ctx, team)
		return result{kind: resBattle, battle: b, err: err}
	})
}

func (u *ui) joinBattle(id string, team []string) {
	bc := u.bc
	if bc == nil {
		return
	}
	u.busy = true
	u.go1(requestTimeout, func(ctx context.Context) result {
		b, err := bc.Join(ctx, id, team)
		return result{kind: resBattle, battle: b, err: err}
	})
}

func (u *ui) attack(id string, attacker, move, target int) {
	bc := u.bc
	if bc == nil {
		return
	}
	u.busy = true
	u.go1(requestTimeout, func(ctx context.Context) result {
		b, err := bc.Attack(ctx, id, attacker, move, target)
		return result{kind: resBattle, battle: b, err: err}
	})
}

// watch polls for an opponent to join or move. Keep the UI available
// while the player waits.
func (u *ui) watch(id string, seen int) {
	bc := u.bc
	if bc == nil {
		return
	}
	done := u.done
	u.go1(u.watchTimeout, func(ctx context.Context) result {
		b, err := bc.Watch(ctx, id, seen)
		// Check the returned error. The deadline may pass after a server error.
		if errors.Is(err, context.DeadlineExceeded) {
			return result{kind: resWatchIdle, battleID: id}
		}
		if err != nil {
			// keepWatching retries on the next frame. Wait a poll interval
			// first so an expired battle can't trigger a 404 on every frame.
			select {
			case <-time.After(battleclient.PollInterval):
			case <-ctx.Done():
			case <-done:
			}
		}
		return result{kind: resWatch, battleID: id, battle: b, err: err}
	})
}
