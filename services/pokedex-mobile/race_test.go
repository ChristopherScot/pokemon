package main

// The race detector should catch any request that reads a.bc while useIdentity replaces it.

import (
	"sync"
	"testing"

	"github.com/christopherscot/pokemon/services/pokedex/battleclient"
)

func TestBackgroundCallsTouchNothingTheUIOwns(t *testing.T) {
	a := newUI(nil)
	a.bc, _ = battleclient.New(battleclient.Identity{
		Name: "ash", Token: "t", API: "https://example.invalid/api",
	}, "pokedex-mobile")

	// Replace the client while lobby requests are in flight.
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			a.loadLobby()
			a.useIdentity(battleclient.Identity{
				Name: "ash", Token: "t2", API: "https://example.invalid/api",
			})
		}
	}()
	wg.Wait()

	// No frame loop drains results here. Release any blocked senders.
	close(a.done)
}
