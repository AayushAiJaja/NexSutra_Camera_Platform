package deviceagent

import (
	"context"
	"errors"
	"sync"
)

// Client is a reconnecting authenticated camera protocol client.
type Client interface{ Run(context.Context) error }

// Supervisor owns one root lifetime for the device connectivity and signaling
// clients. A terminal credential denial from either client cancels its sibling
// so a revoked device cannot leave its media publisher active.
type Supervisor struct{ clients []Client }

func NewSupervisor(clients ...Client) (*Supervisor, error) {
	if len(clients) == 0 {
		return nil, errors.New("at least one camera client is required")
	}
	for _, client := range clients {
		if client == nil {
			return nil, errors.New("camera client is required")
		}
	}
	return &Supervisor{clients: append([]Client(nil), clients...)}, nil
}

func (s *Supervisor) Run(ctx context.Context) error {
	root, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	var once sync.Once
	var runErr error
	for _, client := range s.clients {
		client := client
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := client.Run(root); err != nil && !errors.Is(err, context.Canceled) && root.Err() == nil {
				once.Do(func() { runErr = err; cancel() })
			}
		}()
	}
	<-root.Done()
	wg.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return runErr
}
