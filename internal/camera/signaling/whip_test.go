package cameralink

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWHIPNegotiationCancellationClosesPendingRequest(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/whip") {
			t.Errorf("unexpected WHIP request: %s %s", r.Method, r.URL.Path)
		}
		close(entered)
		<-release
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	defer close(release)

	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		publisher, err := newWHIPPublisher(ctx, server.URL, "test-path")
		if publisher != nil {
			publisher.close()
		}
		result <- err
	}()

	select {
	case <-entered:
	case <-time.After(8 * time.Second):
		t.Fatal("WHIP negotiation did not reach the HTTP request")
	}
	cancel()
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("canceled WHIP negotiation unexpectedly succeeded")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("WHIP negotiation did not stop after cancellation")
	}
}

func TestWHIPNegotiationAlreadyCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result := make(chan error, 1)
	go func() {
		publisher, err := newWHIPPublisher(ctx, "http://127.0.0.1:1", "test-path")
		if publisher != nil {
			publisher.close()
		}
		result <- err
	}()
	select {
	case err := <-result:
		if err == nil {
			t.Fatal("already-canceled WHIP negotiation unexpectedly succeeded")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("already-canceled WHIP negotiation did not stop promptly")
	}
}
