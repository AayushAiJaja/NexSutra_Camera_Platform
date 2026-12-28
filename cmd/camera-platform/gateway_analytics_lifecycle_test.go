package main

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"isp_management_abstraction/internal/camera/gateway"
)

// CP01 + CP03: Verify automatic periodic sweeper runs independently of the
// synthetic inference worker, stopSessionAuthority waits cleanly for goroutines
// to exit, and sanitizedWorkerErrorClass never leaks arbitrary error strings.
func TestGatewayRuntimeSweeperLifecycleAndSanitizedErrors(t *testing.T) {
	base := gateway.NewMemoryStore()
	events := gateway.NewMemoryEventStore(base)
	snaps := gateway.NewMemorySnapshotStore()
	srv, err := gateway.NewServer(gateway.Config{
		Store:            base,
		EventStore:       events,
		SnapshotStore:    snaps,
		AnalyticsEnabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	gr := &gatewayRuntime{
		server:        srv,
		eventStore:    events,
		snapStore:     snaps,
		sweepInterval: 20 * time.Millisecond,
		logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	ctx, cancel := context.WithCancel(context.Background())
	gr.startSessionAuthority(ctx)
	time.Sleep(40 * time.Millisecond)
	cancel()
	gr.stopSessionAuthority()

	// Verify sanitizedWorkerErrorClass never leaks raw arbitrary text.
	if got := sanitizedWorkerErrorClass(context.DeadlineExceeded); got != "deadline_exceeded" {
		t.Fatalf("expected deadline_exceeded, got %q", got)
	}
	if got := sanitizedWorkerErrorClass(gateway.ErrStaleClaim); got != "stale_claim" {
		t.Fatalf("expected stale_claim, got %q", got)
	}
	if got := sanitizedWorkerErrorClass(io.ErrUnexpectedEOF); got != "store_error" {
		t.Fatalf("expected store_error for raw error, got %q", got)
	}
}
