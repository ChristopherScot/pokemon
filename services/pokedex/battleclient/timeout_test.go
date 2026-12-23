package battleclient

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A server that accepts the connection and stalls used to hang the
// client because ogen's default HTTP client has no timeout.
func TestAStalledPokedexDoesNotHangTheCaller(t *testing.T) {
	// Release the handler before closing the test server.
	release := make(chan struct{})
	stalled := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		<-release
	}))
	defer stalled.Close()
	defer close(release)

	c, err := New(Identity{Name: "ash", Token: "t", API: stalled.URL}, "test")
	if err != nil {
		t.Fatal(err)
	}

	start := time.Now()
	// Create sends a POST, so the client makes one attempt.
	_, err = c.Create(context.Background(), []string{"pikachu"})
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("a server that never answers returned no error")
	}
	// Allow scheduling delays beyond the five-second attempt timeout.
	// A retried request could exceed this limit.
	if elapsed > 10*time.Second {
		t.Errorf("Create waited %v for a server that never answers: %v", elapsed, err)
	}
}
