package main

import (
	"fmt"
	"testing"

	"github.com/christopherscot/pokemon/services/pokedex/api"
)

// Every third ID has type water so tests can place a match on either side of
// a page boundary.
func dexOf(t *testing.T, n int) *pokedex {
	t.Helper()
	mons := make([]entry, 0, n)
	for i := 1; i <= n; i++ {
		types := []string{"normal"}
		if i%3 == 0 {
			types = []string{"water"}
		}
		mons = append(mons, entry{
			ID: i, Name: fmt.Sprintf("mon%03d", i), Types: types,
			BaseHp: 50, BaseAttack: 50, BaseDefense: 50,
			BaseSpeed: 50, BaseSpecialAttack: 50, BaseSpecialDefense: 50,
		})
	}
	p, err := buildPokedex(mons, nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func walk(t *testing.T, p *pokedex, typ string, limit int) (names []string, pages int) {
	t.Helper()
	after := ""
	for {
		page, next := p.list(typ, after, limit)
		pages++
		for _, mon := range page {
			names = append(names, mon.Name)
		}
		if next == "" {
			return names, pages
		}
		if next == after {
			t.Fatalf("cursor %q repeated; the walk would not terminate", next)
		}
		after = next
		if pages > 100 {
			t.Fatal("more than 100 pages for a dex this size; the cursor is advancing by less than a page")
		}
	}
}

// Call list directly to test a 100-item page. HTTP caps the page size at 50.
func TestAFullPageSaysThereIsMore(t *testing.T) {
	p := dexOf(t, 101)

	page, next := p.list("", "", 100)

	if len(page) != 100 {
		t.Errorf("len(page) = %d, want 100", len(page))
	}
	if next == "" {
		t.Fatal("no cursor on a full page with one left over: a client reads 100 of 101 and cannot tell")
	}
}

func TestTheLastPageSaysSo(t *testing.T) {
	p := dexOf(t, 101)

	_, next := p.list("", "", 100)
	page, next := p.list("", next, 100)

	if len(page) != 1 {
		t.Errorf("len(page) = %d, want 1", len(page))
	}
	if next != "" {
		t.Errorf("cursor %q on the last page: a client fetches an empty page to find out it was done", next)
	}
}

// A cursor on the last full page would lead to an empty page.
func TestAFullFinalPageSaysNothingFollows(t *testing.T) {
	p := dexOf(t, 20)

	page, next := p.list("", "", 10)
	if len(page) != 10 {
		t.Fatalf("len(page) = %d, want 10", len(page))
	}
	if next == "" {
		t.Fatal("no cursor after the first of two full pages")
	}

	page, next = p.list("", next, 10)
	if len(page) != 10 {
		t.Errorf("len(page) = %d, want 10", len(page))
	}
	if next != "" {
		t.Errorf("cursor %q after the final full page: nothing follows it", next)
	}
}

func TestWalkingReachesEveryoneOnce(t *testing.T) {
	const n = 101
	p := dexOf(t, n)

	names, pages := walk(t, p, "", 7)

	if len(names) != n {
		t.Errorf("walked %d pokemon, want %d", len(names), n)
	}
	if pages < 2 {
		t.Fatalf("%d page(s) for %d pokemon at 7 a page: the pages are not being walked", pages, n)
	}
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		if seen[name] {
			t.Fatalf("%s appeared twice; the cursor went backwards or stalled", name)
		}
		seen[name] = true
	}
	for i := 1; i <= n; i++ {
		want := fmt.Sprintf("mon%03d", i)
		if !seen[want] {
			t.Errorf("%s never appeared", want)
		}
	}
}

// IDs 100 and 101 follow the last match but fail the filter. The third full
// page needs no cursor.
func TestAFullFinalFilteredPageSaysNothingFollows(t *testing.T) {
	p := dexOf(t, 101)

	_, next := p.list("water", "", 11)
	_, next = p.list("water", next, 11)
	page, next := p.list("water", next, 11)

	if len(page) != 11 {
		t.Fatalf("len(page) = %d, want 11: the third water page should be full", len(page))
	}
	if next != "" {
		t.Errorf("cursor %q after the last water page: 99 is the last water one, 100 and 101 are not", next)
	}
}

func TestAFilteredWalkStaysFiltered(t *testing.T) {
	p := dexOf(t, 101)

	names, pages := walk(t, p, "water", 7)

	if pages < 2 {
		t.Fatalf("%d page(s) for the water walk: it is not crossing a page boundary", pages)
	}
	for _, name := range names {
		var id int
		if _, err := fmt.Sscanf(name, "mon%d", &id); err != nil {
			t.Fatalf("unreadable name %q", name)
		}
		if id%3 != 0 {
			t.Errorf("%s is not water, so the filter was dropped after the first page", name)
		}
	}
	if len(names) != 33 { // IDs 3, 6, ..., 99
		t.Errorf("walked %d water pokemon, want 33", len(names))
	}
}

func TestOneAtATime(t *testing.T) {
	p := dexOf(t, 4)

	names, pages := walk(t, p, "", 1)

	if pages != 4 {
		t.Errorf("%d pages for 4 pokemon one at a time, want 4", pages)
	}
	if len(names) != 4 {
		t.Errorf("walked %d, want 4", len(names))
	}
}

func TestAPaddedTypeStillFilters(t *testing.T) {
	p := dexOf(t, 101)

	page, _ := p.list("  water  ", "", 5)

	if len(page) != 5 {
		t.Fatalf("len(page) = %d for a padded type, want 5", len(page))
	}
	if page[0].Name != "mon003" {
		t.Errorf("first = %s, want mon003: the padding defeated the filter", page[0].Name)
	}
}

func TestAnUnknownCursorIsNotAnError(t *testing.T) {
	p := dexOf(t, 101)

	page, _ := p.list("", "99999", 10)
	if len(page) != 0 {
		t.Errorf("len(page) = %d past the end, want 0", len(page))
	}

	page, _ = p.list("", "not-a-cursor", 10)
	if len(page) != 10 {
		t.Errorf("len(page) = %d for an unreadable cursor, want the first page of 10", len(page))
	}
}

func mustListAll(p *pokedex) []api.Pokemon {
	all, _ := p.list("", "", 0)
	return all
}
