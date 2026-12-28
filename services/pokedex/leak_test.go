package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/christopherscot/pokemon/services/pokedex/api"
)

// A wrapped database error can expose SQLSTATE and constraint names.
func TestInternalErrorsDoNotReachTheClient(t *testing.T) {
	internal := fmt.Errorf("writing battle abc123: %w",
		errors.New(`ERROR: duplicate key value violates unique constraint "trainers_name_key" (SQLSTATE 23505)`))

	res := service{}.NewError(context.Background(), internal)
	body := res.Response.Message

	for _, leak := range []string{"SQLSTATE", "constraint", "trainers_name_key", "battle abc123"} {
		if strings.Contains(body, leak) {
			t.Errorf("the 500 body %q leaks %q", body, leak)
		}
	}
	if !strings.Contains(body, "internal error (") {
		t.Errorf("body %q carries no correlation id", body)
	}
}

// A generated client reports an upstream's HTML page with the same error type
// as a caller's wrong Content-Type. Only the caller's mistake is a 415.
func TestAnUpstreamContentTypeIsNotTheCallersFault(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<h1>Starting</h1>")
	}))
	defer upstream.Close()
	c, err := api.New(upstream.URL, "pokedex")
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.GetHealthz(t.Context())
	if err == nil {
		t.Fatal("GetHealthz accepted an HTML page")
	}

	res := service{}.NewError(t.Context(), fmt.Errorf("calling upstream: %w", err))
	if res.StatusCode != http.StatusInternalServerError {
		t.Errorf("NewError(upstream HTML).StatusCode = %d, want %d", res.StatusCode, http.StatusInternalServerError)
	}
	if !strings.Contains(res.Response.Message, "internal error (") {
		t.Errorf("NewError(upstream HTML) message = %q, want the generic one", res.Response.Message)
	}
}
