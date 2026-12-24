package main

import (
	"runtime"
	"runtime/debug"
	"sync/atomic"
	"testing"
	"time"
)

// heapProbe tracks the highest live heap seen while a test body runs, above the
// heap before it. It is sampled by the caller at every host call and by a
// goroutine every 100µs, with a low GC percent so the heap follows the
// real one; each sample runs a GC first, so it reads live data, not garbage. A proxy only: native tests have no wasm memory cap.
type heapProbe struct {
	base, peak atomic.Uint64
	stop, done chan struct{}
}

func startHeapProbe(t *testing.T) *heapProbe {
	t.Helper()
	old := debug.SetGCPercent(5)
	t.Cleanup(func() { debug.SetGCPercent(old) })
	runtime.GC()
	p := &heapProbe{stop: make(chan struct{}), done: make(chan struct{})}
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	p.base.Store(m.HeapAlloc)
	go func() {
		defer close(p.done)
		for {
			select {
			case <-p.stop:
				return
			case <-time.After(100 * time.Microsecond):
				p.sample()
			}
		}
	}()
	return p
}

func (p *heapProbe) sample() {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	for {
		cur := p.peak.Load()
		if m.HeapAlloc <= cur || p.peak.CompareAndSwap(cur, m.HeapAlloc) {
			return
		}
	}
}

// end stops the sampler and returns the peak above the starting heap.
func (p *heapProbe) end() uint64 {
	close(p.stop)
	<-p.done
	p.sample()
	if peak, base := p.peak.Load(), p.base.Load(); peak > base {
		return peak - base
	}
	return 0
}
