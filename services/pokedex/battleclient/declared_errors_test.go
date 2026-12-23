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

// declaredResponses lists the response keys for each OpenAPI operation.
// It skips default because ogen returns that response as an error before
// the client reaches the type switch.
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

// For each operation in calls, exercise the error statuses declared in
// openapi.yml. A new status needs a case in the client's type switch.
// Otherwise players see "unexpected response <type>". A 401 must also
// wrap ErrStaleIdentity. Add an entry to calls for each new operation.
func TestEveryErrorTheSpecDeclaresCarriesTheServersMessage(t *testing.T) {
	// Protect the user's trainer.json if registration succeeds by mistake.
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
					// Ranges such as 4XX also produce typed responses in
					// ogen. Fail until the test can serve them.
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
						// An incomplete response fails the client assertion.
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
