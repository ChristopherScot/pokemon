package battleclient

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/go-faster/yaml"
)

type specOperation struct {
	OperationID string         `yaml:"operationId"`
	Responses   map[string]any `yaml:"responses"`
}

type specPathItem struct {
	Get    *specOperation `yaml:"get"`
	Put    *specOperation `yaml:"put"`
	Post   *specOperation `yaml:"post"`
	Delete *specOperation `yaml:"delete"`
	Patch  *specOperation `yaml:"patch"`
}

// declaredErrorStatuses maps every operationId in openapi.yml to the
// non-2xx statuses it declares. `default` is left out: the generated
// client returns it as an error, so it never reaches a type switch here.
func declaredErrorStatuses(t *testing.T) map[string][]int {
	t.Helper()
	b, err := os.ReadFile("../openapi.yml")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]specPathItem `yaml:"paths"`
	}
	if err := yaml.Unmarshal(b, &spec); err != nil {
		t.Fatalf("parsing openapi.yml: %v", err)
	}
	byOp := map[string][]int{}
	for _, item := range spec.Paths {
		for _, op := range []*specOperation{item.Get, item.Put, item.Post, item.Delete, item.Patch} {
			if op == nil {
				continue
			}
			codes := []int{}
			for key := range op.Responses {
				code, err := strconv.Atoi(key)
				if err != nil || code < 300 {
					continue
				}
				codes = append(codes, code)
			}
			sort.Ints(codes)
			byOp[op.OperationID] = codes
		}
	}
	return byOp
}

// The statuses come from the spec rather than a list in this file, so a
// status openapi.yml gains fails here until battleclient maps it. A type
// switch has no exhaustiveness check; an unmapped response otherwise
// reaches the player as "unexpected response <type>".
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
	calls := map[string]func(ctx context.Context, apiURL string) error{
		"registerTrainer": func(ctx context.Context, apiURL string) error {
			_, err := Register(ctx, apiURL, "ash", "test")
			return err
		},
		"createBattle": withClient(func(ctx context.Context, c *Client) error {
			_, err := c.Create(ctx, nil)
			return err
		}),
		"joinBattle": withClient(func(ctx context.Context, c *Client) error {
			_, err := c.Join(ctx, "abc123", nil)
			return err
		}),
		"takeTurn": withClient(func(ctx context.Context, c *Client) error {
			_, err := c.Attack(ctx, "abc123", 0, 0, 0)
			return err
		}),
		"getBattle": withClient(func(ctx context.Context, c *Client) error {
			_, err := c.Get(ctx, "abc123")
			return err
		}),
		"listWaitingTrainers": withClient(func(ctx context.Context, c *Client) error {
			_, err := c.Lobby(ctx)
			return err
		}),
	}

	byOp := declaredErrorStatuses(t)
	for op, call := range calls {
		codes, ok := byOp[op]
		if !ok {
			t.Errorf("openapi.yml has no operation %q; this test would check nothing for it", op)
			continue
		}
		for _, code := range codes {
			t.Run(fmt.Sprintf("%s/%d", op, code), func(t *testing.T) {
				msg := fmt.Sprintf("the server's own words for a %d from %s", code, op)
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(code)
					_, _ = io.WriteString(w, fmt.Sprintf(`{"message":%q}`, msg))
				}))
				defer srv.Close()

				err := call(context.Background(), srv.URL)
				if err == nil {
					t.Fatalf("a %d returned no error", code)
				}
				if !strings.Contains(err.Error(), msg) {
					t.Errorf("a %d reached the caller as %q, without the server's message %q", code, err, msg)
				}
			})
		}
	}
}
