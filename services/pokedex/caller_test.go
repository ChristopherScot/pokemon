package main

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/ogen-go/ogen/middleware"

	"github.com/christopherscot/pokemon/services/pokedex/api"
)

// Callers control the headers that supply these log fields.
func TestCallerField(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  bool
		sent string
		want string
	}{
		{name: "a named caller", set: true, sent: "pokedex-web", want: "pokedex-web"},
		{name: "no header at all", want: "unknown"},
		// Empty and missing headers should both log as "unknown".
		{name: "the header sent empty", set: true, want: "unknown"},
		{name: "a newline would split the line in a log reader", set: true,
			sent: "web\nlevel=ERROR", want: "weblevel=ERROR"},
		{name: "a carriage return does the same", set: true, sent: "web\r\nx", want: "webx"},
		{name: "control characters go", set: true, sent: "web\x00\x1b[31m", want: "web[31m"},
		// A filter limited to characters below U+0020 would miss U+009B.
		{name: "and so do the C1 controls", set: true, sent: "web\u0085\u009bX", want: "webX"},
		{name: "a value of only control characters names nobody", set: true,
			sent: "\n\r\x00", want: "unknown"},
		// strings.Map replaces invalid UTF-8 with U+FFFD.
		{name: "invalid utf-8 is replaced, not passed through", set: true,
			sent: "web\xff\xfebad", want: "web\ufffd\ufffdbad"},
		{name: "an overlong value is cut", set: true,
			sent: strings.Repeat("a", 200), want: strings.Repeat("a", maxCallerLen)},
		{name: "and cut on a character, not a byte", set: true,
			sent: strings.Repeat("é", 80), want: strings.Repeat("é", maxCallerLen)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := http.NewRequest(http.MethodGet, "http://x/types", nil)
			if err != nil {
				t.Fatal(err)
			}
			if tc.set {
				r.Header.Set(api.ClientNameHeader, tc.sent)
			}
			if got := callerField(r, api.ClientNameHeader); got != tc.want {
				t.Errorf("callerField(%q) = %q, want %q", tc.sent, got, tc.want)
			}
		})
	}
}

// Check the middleware's output as well as callerField. Look for the
// name and version values so a field rename can pass, but a missing
// value fails the test.
func TestTheCallersNameReachesTheLog(t *testing.T) {
	var out bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&out, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	raw, err := http.NewRequest(http.MethodGet, "http://x/types", nil)
	if err != nil {
		t.Fatal(err)
	}
	raw.Header.Set(api.ClientNameHeader, "pokedex-web")
	raw.Header.Set(api.ClientVersionHeader, "0.9.0")

	if _, err := observe(
		middleware.Request{Raw: raw, OperationID: "listTypes"},
		func(middleware.Request) (middleware.Response, error) {
			return middleware.Response{}, nil
		},
	); err != nil {
		t.Fatal(err)
	}

	var line map[string]any
	if err := json.Unmarshal(out.Bytes(), &line); err != nil {
		t.Fatalf("the log line did not parse: %v (%q)", err, out.String())
	}
	for _, want := range []string{"pokedex-web", "0.9.0"} {
		found := false
		for _, v := range line {
			if s, ok := v.(string); ok && s == want {
				found = true
			}
		}
		if !found {
			t.Errorf("no field carried %q; the log line was %s", want, out.String())
		}
	}
}
