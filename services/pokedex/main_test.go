package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/christopherscot/pokemon/services/pokedex/api"
)

// newHandler builds the server on its in-memory store, whatever the
// caller's environment says. handler() reads DATABASE_URL, so without
// this a variable left in the shell would point these tests at that
// database, migrate it outside the per-run test schema, and make them
// pass or fail on whether it happens to be seeded.
func newHandler(t *testing.T) http.Handler {
	t.Helper()
	t.Setenv("DATABASE_URL", "")
	h, err := handler()
	if err != nil {
		t.Fatalf("handler() = %v", err)
	}
	return h
}

func get(t *testing.T, h http.Handler, path string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	return w
}

// post sends a JSON body with exactly the headers given, so a test can
// leave a header out entirely - which is not the same as sending it
// empty.
func post(t *testing.T, h http.Handler, path, body string, header http.Header) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	for name, values := range header {
		for _, v := range values {
			r.Header.Add(name, v)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// errorMessage decodes a response body as the spec's Error schema. A
// body of any other shape is an error, for the test to report with
// the request that produced it.
func errorMessage(body []byte) (string, error) {
	var e api.Error
	if err := e.UnmarshalJSON(body); err != nil {
		return "", fmt.Errorf("body %s is not the spec's Error: %w", body, err)
	}
	return e.Message, nil
}

func TestHealthz(t *testing.T) {
	w := get(t, newHandler(t), "/healthz")
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	if !strings.Contains(w.Body.String(), `"ok"`) {
		t.Errorf("body = %q, want it to report ok", w.Body.String())
	}
}

func TestRootIdentifiesTheService(t *testing.T) {
	w := get(t, newHandler(t), "/")
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want %d", w.Code, http.StatusOK)
	}
	if !strings.Contains(w.Body.String(), `"pokedex"`) {
		t.Errorf("body = %q, want it to name the service", w.Body.String())
	}
}

func TestUnknownPathIsNotFound(t *testing.T) {
	if w := get(t, newHandler(t), "/nope"); w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", w.Code, http.StatusNotFound)
	}
}

func TestMetricsAreExposed(t *testing.T) {
	h := newHandler(t)
	get(t, h, "/") // a request to record

	w := get(t, h, "/metrics")
	if w.Code != http.StatusOK {
		t.Fatalf("metrics status = %d, want %d", w.Code, http.StatusOK)
	}
	body := w.Body.String()
	if !strings.Contains(body, `http_requests_total{method="GET",route="/",status="200"`) {
		t.Errorf("no request counter for the root route:\n%s", body)
	}
	if !strings.Contains(body, "go_goroutines") {
		t.Error("no runtime metrics in /metrics")
	}
}

func TestRequestPathNeverBecomesALabel(t *testing.T) {
	h := newHandler(t)
	get(t, h, "/secret-token-value/deadbeef")

	if body := get(t, h, "/metrics").Body.String(); strings.Contains(body, "deadbeef") {
		t.Error("a request path reached a metric label")
	}
}
