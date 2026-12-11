package mediaio

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestAccessUnitReleaseRunsCallbackExactlyOnceConcurrently(t *testing.T) {
	var releases atomic.Int32
	data := []byte{1, 2, 3}
	unit := NewAccessUnit(data, 7, Timebase{Numerator: 1, Denominator: 90000}, true, false, func() {
		releases.Add(1)
	})

	var workers sync.WaitGroup
	for range 32 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			unit.Release()
		}()
	}
	workers.Wait()

	if got := releases.Load(); got != 1 {
		t.Fatalf("release callback count = %d, want 1", got)
	}
	if unit.Data != nil {
		t.Fatal("released access unit retained its data")
	}
}
