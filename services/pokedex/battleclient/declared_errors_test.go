package battleclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/christopherscot/pokemon/services/pokedex/api"
	"github.com/ogen-go/ogen"
)

// declaredResponses maps every operationId in openapi.yml to the
// response keys it declares, parsed by ogen as the generator parses it.
// `default` is left out: the generated client returns it as an error, so
// it never reaches a type switch here.
func declaredResponses(t *testing.T) map[string][]string {
	t.Helper()
	b, err := os.ReadFile("../openapi.yml")
	if err != nil {
		t.Fatal(err)
	}
	spec, err := ogen.Parse(b)
	if err != nil {
		t.Fatalf("parsing openapi.yml: %v", err)
	}
	byOp := map[string][]string{}
	for _, item := range spec.Paths {
		ops := []*ogen.Operation{
			item.Get, item.Put, item.Post, item.Delete, item.Options,
			item.Head, item.Patch, item.Trace, item.Query,
		}
		for _, op := range item.AdditionalOperations {
			ops = append(ops, op)
		}
		for _, op := range ops {
			if op == nil {
				continue
			}
			var keys []string
			for key := range op.Responses {
				if key != "default" {
					keys = append(keys, key)
				}
			}
			sort.Strings(keys)
			byOp[op.OperationID] = keys
		}
	}
	return byOp
}

// The statuses come from the spec rather than a list in this file, so a
// status openapi.yml gains for an operation in calls fails here until
// battleclient maps it, and a 401 must also wrap ErrStaleIdentity. Only
// operations in calls are checked: a method that wraps a new operation
// needs its own entry. A type switch has no exhaustiveness check; an
// unmapped response otherwise reaches the player as "unexpected
// response <type>".
func TestEveryErrorTheSpecDeclaresCarriesTheServersMessage(t *testing.T) {
	// Register saves an identity on success. No response served here is
	// a success, but a mistake must not overwrite the real trainer.json.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)

	withClient := func(call func(context.Context, *Client) error) func(context.Context, string) error {
		return func(ctx context.Context, apiURL string) error {
			c, err := New(Identity{Name: "ash", Token: "t", API: apiURL}, "test")
			if err != nil {
				return err
			}
			return call(ctx, c)
		}
	}
	calls := []struct {
		op     string // operationId in openapi.yml
		method string // the battleclient call that wraps it
		call   func(ctx context.Context, apiURL string) error
	}{
		{op: "registerTrainer", method: "Register", call: func(ctx context.Context, apiURL string) error {
			_, err := Register(ctx, apiURL, "ash", "test")
			return err
		}},
		{op: "createBattle", method: "Create", call: withClient(func(ctx context.Context, c *Client) error {
			_, err := c.Create(ctx, nil)
			return err
		})},
		{op: "joinBattle", method: "Join", call: withClient(func(ctx context.Context, c *Client) error {
			_, err := c.Join(ctx, "abc123", nil)
			return err
		})},
		{op: "takeTurn", method: "Attack", call: withClient(func(ctx context.Context, c *Client) error {
			_, err := c.Attack(ctx, "abc123", 0, 0, 0)
			return err
		})},
		{op: "getBattle", method: "Get", call: withClient(func(ctx context.Context, c *Client) error {
			_, err := c.Get(ctx, "abc123")
			return err
		})},
		{op: "listWaitingTrainers", method: "Lobby", call: withClient(func(ctx context.Context, c *Client) error {
			_, err := c.Lobby(ctx)
			return err
		})},
	}

	byOp := declaredResponses(t)
	for _, tc := range calls {
		keys, ok := byOp[tc.op]
		if !ok {
			t.Errorf("openapi.yml has no operation %q; this test would check nothing for %s", tc.op, tc.method)
			continue
		}
		t.Run(tc.op, func(t *testing.T) {
			for _, key := range keys {
				code, err := strconv.Atoi(key)
				if err != nil {
					// ogen generates a typed response for a range such as
					// 4XX too, so skipping one would let it reach the
					// switch's default branch unchecked.
					t.Errorf("openapi.yml declares response %q, which this test cannot serve; teach it to", key)
					continue
				}
				if code < 300 {
					continue
				}
				t.Run(key, func(t *testing.T) {
					msg := fmt.Sprintf("the server's own words for a %d from %s", code, tc.op)
					srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
						w.Header().Set("Content-Type", "application/json")
						w.WriteHeader(code)
						// A failed write leaves the client nothing to decode,
						// so the test fails anyway.
						_ = json.NewEncoder(w).Encode(&api.Error{Message: msg})
					}))
					defer srv.Close()

					err := tc.call(t.Context(), srv.URL)
					if err == nil {
						t.Fatalf("%s() on a %d returned no error", tc.method, code)
					}
					if !strings.Contains(err.Error(), msg) {
						t.Errorf("%s() on a %d: error = %q, want it to contain the server's message %q", tc.method, code, err, msg)
					}
					if code == http.StatusUnauthorized && !errors.Is(err, ErrStaleIdentity) {
						t.Errorf("%s() on a 401: error = %q, want it to wrap ErrStaleIdentity", tc.method, err)
					}
				})
			}
		})
	}
}
