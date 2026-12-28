package main

import (
	"net/http"
	"testing"
)

// ogen rejects these requests before a handler runs. Clients read the reason
// from the spec's Error.
func TestAnUndecodableRequestIsABadRequest(t *testing.T) {
	h := newHandler(t)
	for _, tc := range []struct{ desc, body string }{
		{"malformed JSON", `{`},
		{"missing field", `{}`},
		{"wrong type", `{"name":5}`},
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
