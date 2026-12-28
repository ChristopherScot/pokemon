package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// ogen rejects these requests before a handler runs. Clients read the reason
// from the spec's Error.
func TestAnUndecodableRequestIsABadRequest(t *testing.T) {
	h := newHandler(t)
	for _, tc := range []struct{ desc, body string }{
		{"malformed-json", `{`},
		{"missing-field", `{}`},
		{"wrong-type", `{"name":5}`},
	} {
		t.Run(tc.desc, func(t *testing.T) {
			w := post(t, h, "/trainers", tc.body, nil)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("POST /trainers with %s: status %d, want %d; body %s",
					tc.body, w.Code, http.StatusBadRequest, w.Body)
			}
			msg, err := errorMessage(w.Body.Bytes())
			if err != nil {
				t.Fatalf("POST /trainers with %s: %v", tc.body, err)
			}
			if msg == "" {
				t.Errorf("POST /trainers with %s: the 400 says nothing", tc.body)
			}
		})
	}
}

func TestAWrongContentTypeIsUnsupported(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/trainers", strings.NewReader(`{"name":"red"}`))
	r.Header.Set("Content-Type", "text/plain")
	w := httptest.NewRecorder()
	newHandler(t).ServeHTTP(w, r)
	if w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("POST /trainers as text/plain: status %d, want %d; body %s",
			w.Code, http.StatusUnsupportedMediaType, w.Body)
	}
}

func TestAFailedResponseIsTheSpecsError(t *testing.T) {
	w := httptest.NewRecorder()
	service{}.writeError(t.Context(), w, nil, errors.New("encoding failed"))
	if w.Code != http.StatusInternalServerError {
		t.Errorf("writeError status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
	msg, err := errorMessage(w.Body.Bytes())
	if err != nil || !strings.HasPrefix(msg, "internal error (") {
		t.Errorf("writeError body = %s (%v), want the generic message", w.Body, err)
	}
}

// A read timeout cancels the request while the client still waits for an
// answer. With nothing written, net/http would send a 200.
func TestACancelledUndecodableRequestIsABadRequest(t *testing.T) {
	h := newHandler(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := httptest.NewRequest(http.MethodPost, "/trainers", strings.NewReader(`{`)).WithContext(ctx)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest {
		t.Errorf("POST /trainers with a cancelled context: status %d, want %d; body %s",
			w.Code, http.StatusBadRequest, w.Body)
	}
}

// goneClient fails every body write, as a closed connection does.
type goneClient struct {
	header   http.Header
	statuses []int
}

func (g *goneClient) Header() http.Header       { return g.header }
func (g *goneClient) WriteHeader(code int)      { g.statuses = append(g.statuses, code) }
func (g *goneClient) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

// ogen reports a failed response write as an error. It must not log or count
// a disconnected client as a 500.
func TestADisconnectedClientIsNotAServerError(t *testing.T) {
	h := newHandler(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w := &goneClient{header: http.Header{}}
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/types", nil).WithContext(ctx))
	if len(w.statuses) != 1 || w.statuses[0] != http.StatusOK {
		t.Errorf("GET /types with the client gone: statuses %v, want [200]", w.statuses)
	}
}
