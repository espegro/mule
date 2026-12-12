package transport

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync/atomic"
	"testing"
	"time"
)

type testEndpoint struct {
	reader     io.Reader
	written    bytes.Buffer
	writeErr   error
	readErr    error
	closed     chan struct{}
	closeOnce  atomic.Bool
	halfClosed atomic.Bool
}

func endpoint(r io.Reader) *testEndpoint {
	return &testEndpoint{reader: r, closed: make(chan struct{})}
}
func (e *testEndpoint) Read(p []byte) (int, error) {
	if e.readErr != nil {
		return 0, e.readErr
	}
	return e.reader.Read(p)
}
func (e *testEndpoint) Write(p []byte) (int, error) {
	if e.writeErr != nil {
		return 0, e.writeErr
	}
	return e.written.Write(p)
}
func (e *testEndpoint) Close() error {
	if e.closeOnce.CompareAndSwap(false, true) {
		close(e.closed)
	}
	return nil
}
func (e *testEndpoint) CloseWrite() error { e.halfClosed.Store(true); return nil }

func TestPipeHalfClosesAndCounts(t *testing.T) {
	a := endpoint(bytes.NewBufferString("from-a"))
	b := endpoint(bytes.NewBufferString("from-b"))
	var ab, ba atomic.Uint64
	ab.Store(7)
	got := make(chan Count, 1)
	go func() { got <- Pipe(context.Background(), a, b, &ab, &ba) }()
	select {
	case c := <-got:
		if c.AToB != 6 || c.BToA != 6 || ab.Load() != 13 || ba.Load() != 6 {
			t.Fatalf("counts: %+v, atomics %d/%d", c, ab.Load(), ba.Load())
		}
		if b.written.String() != "from-a" || a.written.String() != "from-b" {
			t.Fatalf("traffic: a=%q b=%q", a.written.String(), b.written.String())
		}
		if !a.halfClosed.Load() || !b.halfClosed.Load() {
			t.Fatal("EOF did not half-close both destinations")
		}
	case <-time.After(time.Second):
		t.Fatal("Pipe did not finish")
	}
}

func TestPipeWriteErrorAborts(t *testing.T) {
	want := errors.New("write failed")
	a := endpoint(bytes.NewBufferString("data"))
	b := endpoint(nil)
	b.writeErr = want
	// The opposite reader blocks until abort closes its endpoint.
	b.reader = &closeAwareReader{closed: b.closed}
	var ab, ba atomic.Uint64
	done := make(chan struct{})
	go func() { Pipe(context.Background(), a, b, &ab, &ba); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("error did not unblock opposite copy")
	}
	if ab.Load() != 0 {
		t.Fatalf("counted failed writes: %d", ab.Load())
	}
}

type closeAwareReader struct{ closed <-chan struct{} }

func (r *closeAwareReader) Read([]byte) (int, error) { <-r.closed; return 0, io.ErrClosedPipe }

func TestPipeReadFailureUnblocksTCP(t *testing.T) {
	a := endpoint(nil)
	a.reader = &closeAwareReader{closed: a.closed}
	b := endpoint(nil)
	b.readErr = errors.New("connection lost")
	var ab, ba atomic.Uint64
	done := make(chan struct{})
	go func() { Pipe(context.Background(), a, b, &ab, &ba); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("TCP read remained blocked after stream failure")
	}
}
