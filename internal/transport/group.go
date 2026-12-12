package transport

import (
	"errors"
	"sync"
	"time"
)

// Group tracks accept loops and the tunnel handlers they start. Start the
// loops before calling Drain, so a handler can never be added to an empty
// group while it is draining.
type Group struct{ wg sync.WaitGroup }

func (g *Group) Go(fn func()) {
	g.wg.Add(1)
	go func() { defer g.wg.Done(); fn() }()
}

// Drain waits for active connections after the caller stops accepting work.
// On timeout the caller closes the remaining QUIC connections.
func (g *Group) Drain(timeout time.Duration) error {
	if timeout == 0 {
		timeout = 30 * time.Second
	}
	done := make(chan struct{})
	go func() { g.wg.Wait(); close(done) }()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
		return nil
	case <-timer.C:
		return errors.New("tunnel shutdown timed out")
	}
}
