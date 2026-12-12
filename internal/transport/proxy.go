package transport

import (
	"context"
	"io"
	"sync"
	"sync/atomic"

	"github.com/quic-go/quic-go"
)

type closeWriter interface{ CloseWrite() error }

type Count struct {
	AToB uint64
	BToA uint64
}

// Pipe copies in both directions. A clean EOF half-closes the destination,
// allowing the reverse direction to continue. A real copy error aborts both
// directions so that blocked reads and writes are released.
func Pipe(connCtx context.Context, a, b io.ReadWriteCloser, aToB, bToA *atomic.Uint64) Count {
	var wg sync.WaitGroup
	var abort sync.Once
	// The QUIC read side may already have reached EOF when the connection
	// fails. In that case no stream read remains to unblock a pending TCP read.
	stop := context.AfterFunc(connCtx, func() { _ = a.Close() })
	defer stop()
	var count Count
	wg.Add(2)
	copyDirection := func(dst io.ReadWriteCloser, src io.ReadWriteCloser, total *atomic.Uint64, local *uint64) {
		defer wg.Done()
		n, err := io.Copy(countWriter{w: dst, total: total}, src)
		*local = uint64(n)
		if err != nil {
			abort.Do(func() {
				// quic-go permits concurrent read/write, but cancellation must
				// target the stream's respective directions.
				if qs, ok := b.(*quic.Stream); ok {
					qs.CancelRead(0)
					qs.CancelWrite(0)
				} else {
					_ = b.Close()
				}
				_ = a.Close()
			})
			return
		}
		closeWrite(dst)
	}
	go copyDirection(b, a, aToB, &count.AToB)
	go copyDirection(a, b, bToA, &count.BToA)
	wg.Wait()
	_ = a.Close()
	_ = b.Close()
	return count
}

type countWriter struct {
	w     io.Writer
	total *atomic.Uint64
}

func (c countWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.total.Add(uint64(n))
	return n, err
}

func closeWrite(v io.Closer) {
	if cw, ok := v.(closeWriter); ok {
		_ = cw.CloseWrite()
		return
	}
	_ = v.Close()
}
