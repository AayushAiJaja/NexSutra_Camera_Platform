package deviceagent

import (
	"context"
	"errors"
	"testing"
	"time"
)

type clientFunc func(context.Context) error

func (f clientFunc) Run(ctx context.Context) error { return f(ctx) }

func TestSupervisorStopsSiblingAfterCredentialRevocation(t *testing.T) {
	revoked := errors.New("device credential rejected")
	siblingStopped := make(chan struct{})
	supervisor, err := NewSupervisor(
		clientFunc(func(context.Context) error { return revoked }),
		clientFunc(func(ctx context.Context) error { <-ctx.Done(); close(siblingStopped); return ctx.Err() }),
	)
	if err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- supervisor.Run(context.Background()) }()
	select {
	case err := <-result:
		if !errors.Is(err, revoked) {
			t.Fatalf("supervisor error=%v, want credential rejection", err)
		}
	case <-time.After(time.Second):
		t.Fatal("supervisor did not finish after terminal credential rejection")
	}
	select {
	case <-siblingStopped:
	case <-time.After(time.Second):
		t.Fatal("sibling signaling/media client was not canceled")
	}
}

func TestSupervisorStopsAllClientsOnParentCancellation(t *testing.T) {
	stopped := make(chan struct{}, 2)
	waiter := clientFunc(func(ctx context.Context) error { <-ctx.Done(); stopped <- struct{}{}; return ctx.Err() })
	supervisor, err := NewSupervisor(waiter, waiter)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- supervisor.Run(ctx) }()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("supervisor error=%v, want context cancellation", err)
		}
	case <-time.After(time.Second):
		t.Fatal("supervisor did not stop after parent cancellation")
	}
	if len(stopped) != 2 {
		t.Fatalf("stopped clients=%d, want both clients", len(stopped))
	}
}
