package engine

import (
	"sort"
	"sync"
	"time"

	"github.com/selvedge/candy/internal/can"
)

// tracePending bounds the trace entries held per interface between two
// publishes. At 2,000 frames per second and five publishes per second, 400
// accumulate; the bound only bites under overload.
const tracePending = 4000

type rowKey struct {
	id       uint32
	extended bool
}

type row struct {
	data    []byte
	count   uint64
	last    time.Time
	cycleMs float64
}

// busStats holds per-identifier statistics and the pending trace of one
// interface. It has its own lock so that readers and schedulers never wait on
// the engine.
type busStats struct {
	mu      sync.Mutex
	rx, tx  map[rowKey]*row
	trace   []TraceEntry
	dropped int
	rxTotal uint64
	txTotal uint64

	// frames per second, refreshed by the engine's poll loop
	fpsIn, fpsOut  float64
	lastRx, lastTx uint64
	lastSample     time.Time
}

func newBusStats() *busStats {
	return &busStats{rx: map[rowKey]*row{}, tx: map[rowKey]*row{}, lastSample: time.Now()}
}

// BusRow is one line of a grouped table (MON-1, MON-2).
type BusRow struct {
	ID       uint32  `json:"id"`
	Extended bool    `json:"extended"`
	Length   int     `json:"length"`
	Data     string  `json:"data"`
	Count    uint64  `json:"count"`
	CycleMs  float64 `json:"cycle_ms"`
	AgeMs    float64 `json:"age_ms"`
}

// TraceEntry is one line of the raw chronological trace (MON-3, MON-7).
type TraceEntry struct {
	T        float64 `json:"t"`
	Kind     string  `json:"kind"` // rx, tx, error, state
	ID       uint32  `json:"id"`
	Extended bool    `json:"extended,omitempty"`
	Data     string  `json:"data"`
	Text     string  `json:"text,omitempty"`
}

// BusInterface is the monitoring data of one interface in a bus message.
type BusInterface struct {
	Rx           []BusRow     `json:"rx"`
	Tx           []BusRow     `json:"tx"`
	Trace        []TraceEntry `json:"trace"`
	TraceDropped int          `json:"trace_dropped,omitempty"`
	FpsIn        float64      `json:"fps_in"`
	FpsOut       float64      `json:"fps_out"`
}

func unixMs(t time.Time) float64 { return float64(t.UnixNano()) / 1e6 }

func (s *busStats) pushTrace(e TraceEntry) {
	if len(s.trace) >= tracePending {
		drop := tracePending / 4
		s.trace = append(s.trace[:0], s.trace[drop:]...)
		s.dropped += drop
	}
	s.trace = append(s.trace, e)
}

func (s *busStats) record(tx bool, t time.Time, f can.Frame) {
	s.mu.Lock()
	defer s.mu.Unlock()
	table, kind := s.rx, "rx"
	if tx {
		table, kind = s.tx, "tx"
		s.txTotal++
	} else {
		s.rxTotal++
	}
	k := rowKey{f.ID, f.Extended}
	r := table[k]
	if r == nil {
		r = &row{}
		table[k] = r
	}
	if r.count > 0 {
		d := float64(t.Sub(r.last)) / float64(time.Millisecond)
		if r.cycleMs == 0 {
			r.cycleMs = d
		} else {
			r.cycleMs += (d - r.cycleMs) * 0.2
		}
	}
	r.count++
	r.last = t
	r.data = append(r.data[:0], f.Data...)
	s.pushTrace(TraceEntry{T: unixMs(t), Kind: kind, ID: f.ID, Extended: f.Extended, Data: can.Hex(f.Data)})
}

func (s *busStats) note(kind, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pushTrace(TraceEntry{T: unixMs(time.Now()), Kind: kind, Text: text})
}

func (s *busStats) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rx = map[rowKey]*row{}
	s.tx = map[rowKey]*row{}
}

// sample refreshes the frames-per-second figures.
func (s *busStats) sample(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	dt := now.Sub(s.lastSample).Seconds()
	if dt < 0.9 {
		return
	}
	s.fpsIn = float64(s.rxTotal-s.lastRx) / dt
	s.fpsOut = float64(s.txTotal-s.lastTx) / dt
	s.lastRx, s.lastTx, s.lastSample = s.rxTotal, s.txTotal, now
}

func (s *busStats) fps() (in, out float64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fpsIn, s.fpsOut
}

func rows(table map[rowKey]*row, now time.Time) []BusRow {
	out := make([]BusRow, 0, len(table))
	for k, r := range table {
		out = append(out, BusRow{
			ID: k.id, Extended: k.extended, Length: len(r.data),
			Data: can.Hex(r.data), Count: r.count, CycleMs: r.cycleMs,
			AgeMs: float64(now.Sub(r.last)) / float64(time.Millisecond),
		})
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].ID != out[b].ID {
			return out[a].ID < out[b].ID
		}
		return !out[a].Extended && out[b].Extended
	})
	return out
}

// snapshot returns the grouped tables and, when drain is set, hands over the
// pending trace.
func (s *busStats) snapshot(drain bool) BusInterface {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	out := BusInterface{Rx: rows(s.rx, now), Tx: rows(s.tx, now), Trace: []TraceEntry{}, FpsIn: s.fpsIn, FpsOut: s.fpsOut}
	if drain {
		if len(s.trace) > 0 {
			out.Trace = s.trace
			s.trace = nil
		}
		out.TraceDropped = s.dropped
		s.dropped = 0
	}
	return out
}
