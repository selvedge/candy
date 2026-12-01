// Package testbus gives tests a set of CAN interfaces and observers on them.
// By default it uses the in-memory simulator. On Linux, with
// CANDY_TEST_VCAN=1 and CAP_NET_ADMIN, it creates real vcan interfaces so the
// same acceptance checks exercise SocketCAN (NF-10).
package testbus

import (
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/selvedge/candy/internal/can"
)

// Bus is a driver plus the interfaces created for one test.
type Bus struct {
	Driver can.Driver
	Sim    *can.Sim // nil when running on real vcan
	Names  []string
	t      testing.TB
}

// New creates n interfaces. On the simulator they are named vcan0, vcan1, ...
func New(t testing.TB, n int) *Bus {
	t.Helper()
	if b := newReal(t, n); b != nil {
		return b
	}
	b := &Bus{Sim: can.NewSim(), t: t}
	b.Driver = b.Sim
	for i := 0; i < n; i++ {
		b.Add()
	}
	return b
}

// Add plugs in one more interface and returns its name.
func (b *Bus) Add() string {
	b.t.Helper()
	if b.Sim == nil {
		return b.addReal()
	}
	name := "vcan" + string(rune('0'+len(b.Names)))
	b.Sim.Add(name)
	b.Names = append(b.Names, name)
	return name
}

// Quiet is a logger that discards everything.
func Quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// Observer is a second socket on an interface that records what it sees.
type Observer struct {
	mu     sync.Mutex
	events []can.Event
	port   can.Port
}

// Observe opens an observer on an interface.
func (b *Bus) Observe(name string) *Observer {
	b.t.Helper()
	o := &Observer{}
	p, err := b.Driver.Open(name, func(ev can.Event) {
		if ev.Err != "" {
			return
		}
		o.mu.Lock()
		o.events = append(o.events, ev)
		o.mu.Unlock()
	})
	if err != nil {
		b.t.Fatalf("observe %s: %v", name, err)
	}
	o.port = p
	b.t.Cleanup(func() { p.Close() })
	return o
}

// Send transmits from the observer's socket, as an external node would.
func (o *Observer) Send(f can.Frame) error { return o.port.Send(f) }

// Frames returns a copy of everything seen so far.
func (o *Observer) Frames() []can.Event {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]can.Event(nil), o.events...)
}

func (o *Observer) Count() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.events)
}

// Reset forgets everything seen so far.
func (o *Observer) Reset() {
	o.mu.Lock()
	o.events = nil
	o.mu.Unlock()
}

// WithID returns the frames carrying one identifier.
func (o *Observer) WithID(id uint32) []can.Event {
	var out []can.Event
	for _, ev := range o.Frames() {
		if ev.Frame.ID == id {
			out = append(out, ev)
		}
	}
	return out
}

// Settle waits long enough for frames in flight to be delivered.
func Settle() { time.Sleep(30 * time.Millisecond) }

// Remove unplugs an interface.
func (b *Bus) Remove(name string) {
	if b.Sim != nil {
		b.Sim.Remove(name)
		return
	}
	b.removeReal(name)
}
