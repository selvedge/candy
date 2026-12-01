// Package engine holds the single copy of run state. It loads scenarios,
// resolves identifiers, maps equipment to interfaces through pinned names,
// applies runtime changes and aggregates bus statistics. It reaches the bus
// only through the can package.
package engine

import (
	"fmt"
	"log/slog"
	"regexp"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/selvedge/candy/internal/can"
	"github.com/selvedge/candy/internal/store"
)

// Error is a refusal the API reports to the operator. Status follows HTTP:
// 404 unknown key, 409 conflict, 422 invalid input, 502 bus or interface
// operation failed.
type Error struct {
	Status    int
	Message   string
	Field     string
	Scenarios []string
}

func (e *Error) Error() string { return e.Message }

func notFound(format string, a ...any) *Error {
	return &Error{Status: 404, Message: fmt.Sprintf(format, a...)}
}
func conflict(format string, a ...any) *Error {
	return &Error{Status: 409, Message: fmt.Sprintf(format, a...)}
}
func invalid(field, format string, a ...any) *Error {
	return &Error{Status: 422, Field: field, Message: fmt.Sprintf(format, a...)}
}
func busError(format string, a ...any) *Error {
	return &Error{Status: 502, Message: fmt.Sprintf(format, a...)}
}

// PollInterval is how often interfaces are re-enumerated. It bounds how long
// a plugged, removed or recovered interface goes unnoticed (IF-7, IF-10).
const PollInterval = 250 * time.Millisecond

type iface struct {
	pin     store.Pin
	present bool
	info    can.Info

	port      can.Port
	portIndex int
	sched     *can.Scheduler
	jobs      map[string]bool
	openErr   string

	stats *busStats
}

// Engine owns every CAN interface and the active run.
type Engine struct {
	drv can.Driver
	st  *store.Store
	log *slog.Logger

	mu         sync.Mutex
	ifaces     map[string]*iface // by pinned name
	run        *run
	rawHistory map[string][]RawFrame
	listErr    string

	version atomic.Uint64
	stop    chan struct{}
	done    chan struct{}
}

// New creates an engine. Nothing is transmitted until Start (RUN-11).
func New(drv can.Driver, st *store.Store, log *slog.Logger) (*Engine, error) {
	if log == nil {
		log = slog.Default()
	}
	e := &Engine{
		drv: drv, st: st, log: log,
		ifaces:     map[string]*iface{},
		rawHistory: map[string][]RawFrame{},
		stop:       make(chan struct{}),
		done:       make(chan struct{}),
	}
	pins, err := st.LoadPins()
	if err != nil {
		return nil, err
	}
	for _, p := range pins {
		if p.Name == "" || e.ifaces[p.Name] != nil {
			continue
		}
		e.ifaces[p.Name] = &iface{pin: p, stats: newBusStats()}
	}
	e.Refresh()
	go e.poll()
	return e, nil
}

// Close stops the run, releases every interface and ends the poll loop. No
// frame is transmitted after Close returns (NF-5).
func (e *Engine) Close() {
	select {
	case <-e.stop:
		return
	default:
	}
	close(e.stop)
	<-e.done
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.run != nil {
		e.log.Info("run stopped: service shutting down", "scenario", e.run.scenarioID)
		e.run = nil
	}
	for _, it := range e.ifaces {
		e.closePort(it)
	}
}

// Version changes whenever state visible to browsers changes.
func (e *Engine) Version() uint64 { return e.version.Load() }

func (e *Engine) bump() { e.version.Add(1) }

func (e *Engine) poll() {
	defer close(e.done)
	t := time.NewTicker(PollInterval)
	defer t.Stop()
	for {
		select {
		case <-e.stop:
			return
		case <-t.C:
			e.Refresh()
		}
	}
}

// Refresh re-enumerates the host's interfaces and reconciles ports and
// cyclic jobs with what should be running.
func (e *Engine) Refresh() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.refreshLocked()
}

func (e *Engine) byIdentity(id can.Identity) *iface {
	for _, it := range e.ifaces {
		if it.pin.Kind == id.Kind && it.pin.Identity == id.Value {
			return it
		}
	}
	return nil
}

func (e *Engine) refreshLocked() {
	infos, err := e.drv.List()
	if err != nil {
		if e.listErr != err.Error() {
			e.listErr = err.Error()
			e.log.Error("cannot list CAN interfaces", "error", err)
		}
		return
	}
	e.listErr = ""
	changed, pinsChanged := false, false
	seen := map[*iface]bool{}
	for _, info := range infos {
		it := e.byIdentity(info.Identity)
		if it == nil {
			// First sight of this adapter: pin it under its kernel name.
			name := info.Name
			for n := 2; e.ifaces[name] != nil; n++ {
				name = fmt.Sprintf("%s-%d", info.Name, n)
			}
			it = &iface{pin: store.Pin{Name: name, Kind: info.Identity.Kind, Identity: info.Identity.Value}, stats: newBusStats()}
			e.ifaces[name] = it
			pinsChanged = true
			e.log.Info("adapter pinned", "pinned_name", name, "kernel_name", info.Name, "identity_kind", info.Identity.Kind, "identity", info.Identity.Value)
		}
		if seen[it] {
			continue // two adapters with one identity; keep the first
		}
		seen[it] = true
		old := it.info
		switch {
		case !it.present:
			it.stats.note("state", fmt.Sprintf("interface present as %s, %s", info.Name, info.State))
			e.log.Info("interface present", "interface", it.pin.Name, "kernel_name", info.Name, "state", info.State)
			changed = true
		case old.State != info.State:
			it.stats.note("state", fmt.Sprintf("state %s → %s", old.State, info.State))
			e.log.Info("interface state changed", "interface", it.pin.Name, "from", old.State, "to", info.State)
			changed = true
		case old != info:
			changed = true
		}
		it.info = info
		it.present = true
	}
	for _, it := range e.ifaces {
		if it.present && !seen[it] {
			it.present = false
			it.stats.note("state", "interface removed")
			e.log.Warn("interface removed", "interface", it.pin.Name, "kernel_name", it.info.Name)
			changed = true
		}
	}
	if pinsChanged {
		e.savePinsLocked()
		changed = true
	}
	if e.reconcileLocked() {
		changed = true
	}
	now := time.Now()
	for _, it := range e.ifaces {
		it.stats.sample(now)
	}
	if changed {
		e.bump()
	}
}

func (e *Engine) savePinsLocked() {
	pins := make([]store.Pin, 0, len(e.ifaces))
	for _, it := range e.ifaces {
		pins = append(pins, it.pin)
	}
	sort.Slice(pins, func(a, b int) bool { return pins[a].Name < pins[b].Name })
	if err := e.st.SavePins(pins); err != nil {
		e.log.Error("cannot save interfaces.yaml", "error", err)
	}
}

func (e *Engine) closePort(it *iface) {
	if it.sched != nil {
		it.sched.Close()
		it.sched = nil
	}
	it.jobs = nil
	if it.port != nil {
		it.port.Close()
		it.port = nil
	}
}

// reconcileLocked makes open ports and registered cyclic jobs match the
// interfaces' state and the run. Jobs are removed everywhere before any are
// added, so a moved equipment stops on its old interface first (IF-11).
func (e *Engine) reconcileLocked() (changed bool) {
	for _, it := range e.ifaces {
		want := it.present && it.info.State != can.StateDown
		if it.port != nil && (!want || it.info.Index != it.portIndex) {
			e.closePort(it)
			changed = true
		}
		if it.sched != nil && e.run == nil {
			it.sched.Close()
			it.sched, it.jobs = nil, nil
		}
	}
	desired := map[*iface]map[string]*runMessage{}
	if e.run != nil {
		for _, re := range e.run.equipment {
			it := e.ifaces[re.iface]
			if it == nil {
				continue
			}
			for _, m := range re.messages {
				if m.mode == store.ModeCyclic && !m.paused {
					if desired[it] == nil {
						desired[it] = map[string]*runMessage{}
					}
					desired[it][m.key] = m
				}
			}
		}
	}
	for _, it := range e.ifaces {
		for key := range it.jobs {
			if desired[it][key] == nil {
				it.sched.Remove(key)
				delete(it.jobs, key)
			}
		}
	}
	for _, it := range e.ifaces {
		want := it.present && it.info.State != can.StateDown
		if want && it.port == nil {
			stats := it.stats
			port, err := e.drv.Open(it.info.Name, func(ev can.Event) {
				if ev.Err != "" {
					stats.note("error", ev.Err)
					return
				}
				stats.record(false, ev.Time, ev.Frame)
			})
			if err != nil {
				if it.openErr != err.Error() {
					it.openErr = err.Error()
					e.log.Error("cannot open interface", "interface", it.pin.Name, "kernel_name", it.info.Name, "error", err)
					changed = true
				}
				continue
			}
			it.port, it.portIndex, it.openErr = port, it.info.Index, ""
			changed = true
		}
		if it.port == nil || e.run == nil || len(desired[it]) == 0 {
			continue
		}
		if it.sched == nil {
			r, stats, port := e.run, it.stats, it.port
			it.sched = can.NewScheduler(port.Send, func(key string, f can.Frame, err error) {
				if m := r.byKey[key]; m != nil {
					m.result(err, e.log)
				}
				if err == nil {
					stats.record(true, time.Now(), f)
				}
				e.bump()
			})
			it.jobs = map[string]bool{}
		}
		for key, m := range desired[it] {
			if !it.jobs[key] {
				it.sched.Set(key, m.frame(), time.Duration(m.interval)*time.Millisecond)
				it.jobs[key] = true
			}
		}
	}
	return changed
}

// ---- Interfaces ----

// EquipmentRef names an equipment assigned to an interface.
type EquipmentRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Interface is the operator's view of one pinned adapter (IF-15, 6.5).
type Interface struct {
	Name         string         `json:"name"`
	KernelName   string         `json:"kernel_name"`
	Present      bool           `json:"present"`
	IdentityKind string         `json:"identity_kind"`
	Identity     string         `json:"identity"`
	ByPort       bool           `json:"by_port"`
	AdapterType  string         `json:"adapter_type"`
	State        string         `json:"state"`
	Bitrate      int            `json:"bitrate"`
	Configurable bool           `json:"configurable"`
	TxErrors     int            `json:"tx_errors"`
	RxErrors     int            `json:"rx_errors"`
	FpsIn        float64        `json:"fps_in"`
	FpsOut       float64        `json:"fps_out"`
	Equipment    []EquipmentRef `json:"equipment"`
	Fault        string         `json:"fault,omitempty"`
}

func (e *Engine) viewLocked(it *iface) Interface {
	v := Interface{
		Name: it.pin.Name, Present: it.present,
		IdentityKind: it.pin.Kind, Identity: it.pin.Identity,
		ByPort: it.pin.Kind == can.IdentityUSBPort,
		State:  "absent", Equipment: []EquipmentRef{},
	}
	if it.present {
		v.KernelName = it.info.Name
		v.AdapterType = it.info.AdapterType
		v.State = string(it.info.State)
		v.Bitrate = it.info.Bitrate
		v.Configurable = it.info.Configurable
		v.TxErrors, v.RxErrors = it.info.TxErrors, it.info.RxErrors
		v.FpsIn, v.FpsOut = it.stats.fps()
	}
	if e.run != nil {
		for _, re := range e.run.equipment {
			if re.iface == it.pin.Name {
				v.Equipment = append(v.Equipment, EquipmentRef{ID: re.id, Name: re.name})
			}
		}
		if len(v.Equipment) > 0 {
			switch {
			case !it.present:
				v.Fault = "interface is not present; its messages are not being transmitted"
			case it.info.State == can.StateDown:
				v.Fault = "interface is down; its messages resume when it comes up"
			case it.info.State == can.StateBusOff:
				v.Fault = "interface is bus-off; take it down and up to recover"
			case it.openErr != "":
				v.Fault = "cannot open interface: " + it.openErr
			}
		}
	} else if it.present && it.openErr != "" {
		v.Fault = "cannot open interface: " + it.openErr
	}
	return v
}

// Interfaces lists every pinned adapter, present or not.
func (e *Engine) Interfaces() []Interface {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.interfacesLocked()
}

func (e *Engine) interfacesLocked() []Interface {
	out := make([]Interface, 0, len(e.ifaces))
	for _, it := range e.ifaces {
		out = append(out, e.viewLocked(it))
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].Present != out[b].Present {
			return out[a].Present
		}
		return out[a].Name < out[b].Name
	})
	return out
}

// Missing returns the pinned names in the list that are not present.
func (e *Engine) Missing(names []string) []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.missingLocked(names)
}

func (e *Engine) missingLocked(names []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, n := range names {
		if seen[n] {
			continue
		}
		seen[n] = true
		if it := e.ifaces[n]; it == nil || !it.present {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

func (e *Engine) presentLocked(name string) (*iface, error) {
	it := e.ifaces[name]
	if it == nil {
		return nil, notFound("no interface is pinned as %q", name)
	}
	if !it.present {
		return nil, conflict("interface %q is not present", name)
	}
	return it, nil
}

func (e *Engine) one(name string) (Interface, error) {
	it := e.ifaces[name]
	if it == nil {
		return Interface{}, notFound("no interface is pinned as %q", name)
	}
	return e.viewLocked(it), nil
}

// ConfigureInterface takes an interface down, applies the bus settings and
// brings it back up (IF-8). During a run its cyclic messages stop and resume
// on their own (IF-10).
func (e *Engine) ConfigureInterface(name string, cfg can.Config) (Interface, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	it, err := e.presentLocked(name)
	if err != nil {
		return Interface{}, err
	}
	if cfg.Bitrate <= 0 {
		return Interface{}, invalid("bitrate", "must be positive")
	}
	e.closePort(it)
	if err := e.drv.Configure(it.info.Name, cfg); err != nil {
		e.log.Error("interface configuration failed", "interface", name, "error", err)
		e.refreshLocked()
		return Interface{}, busError("%v", err)
	}
	if err := e.drv.SetUp(it.info.Name, true); err != nil {
		e.log.Error("interface up failed", "interface", name, "error", err)
		e.refreshLocked()
		return Interface{}, busError("%v", err)
	}
	e.log.Info("interface configured", "interface", name, "bitrate", cfg.Bitrate)
	e.refreshLocked()
	e.bump()
	return e.one(name)
}

// SetInterface performs a recovery action: "up", "down" or "restart" (IF-9).
func (e *Engine) SetInterface(name, action string) (Interface, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	it, err := e.presentLocked(name)
	if err != nil {
		return Interface{}, err
	}
	kernel := it.info.Name
	do := func(up bool) error {
		if !up {
			e.closePort(it)
		}
		if err := e.drv.SetUp(kernel, up); err != nil {
			e.log.Error("interface action failed", "interface", name, "action", action, "error", err)
			e.refreshLocked()
			return busError("%v", err)
		}
		return nil
	}
	switch action {
	case "up":
		err = do(true)
	case "down":
		err = do(false)
	case "restart":
		if err = do(false); err == nil {
			e.refreshLocked() // record the down state before coming back
			err = do(true)
		}
	default:
		return Interface{}, notFound("unknown action %q", action)
	}
	if err != nil {
		return Interface{}, err
	}
	e.log.Info("interface "+action, "interface", name, "kernel_name", kernel)
	e.refreshLocked()
	e.bump()
	return e.one(name)
}

var pinNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$`)

// RenamePin changes a pinned name and updates every scenario that uses it
// (IF-14). The adapter it identifies does not change.
func (e *Engine) RenamePin(from, to string) (Interface, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	it := e.ifaces[from]
	if it == nil {
		return Interface{}, notFound("no interface is pinned as %q", from)
	}
	if from == to {
		return e.viewLocked(it), nil
	}
	if !pinNameRE.MatchString(to) {
		return Interface{}, invalid("name", "must be 1 to 32 letters, digits, dots, hyphens or underscores")
	}
	if e.ifaces[to] != nil {
		return Interface{}, conflict("the name %q is already used by another adapter", to)
	}
	if err := e.st.RenameInterface(from, to); err != nil {
		return Interface{}, busError("cannot update scenarios: %v", err)
	}
	delete(e.ifaces, from)
	it.pin.Name = to
	e.ifaces[to] = it
	if h, ok := e.rawHistory[from]; ok {
		delete(e.rawHistory, from)
		for i := range h {
			h[i].Interface = to
		}
		e.rawHistory[to] = h
	}
	if e.run != nil {
		for _, re := range e.run.equipment {
			if re.iface == from {
				re.iface = to
			}
			if re.savedIface == from {
				re.savedIface = to
			}
		}
	}
	e.savePinsLocked()
	e.log.Info("pinned name changed", "from", from, "to", to)
	e.bump()
	return e.viewLocked(it), nil
}

// RemovePin forgets an absent adapter (IF-14).
func (e *Engine) RemovePin(name string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	it := e.ifaces[name]
	if it == nil {
		return notFound("no interface is pinned as %q", name)
	}
	if it.present {
		return conflict("interface %q is present; only the pin of an absent adapter can be removed", name)
	}
	if e.run != nil {
		for _, re := range e.run.equipment {
			if re.iface == name {
				return conflict("interface %q is used by the active run", name)
			}
		}
	}
	delete(e.ifaces, name)
	delete(e.rawHistory, name)
	e.savePinsLocked()
	e.log.Info("pin removed", "interface", name)
	e.bump()
	return nil
}

// ClearStats empties the grouped tables of an interface (MON-6).
func (e *Engine) ClearStats(name string) error {
	e.mu.Lock()
	it := e.ifaces[name]
	e.mu.Unlock()
	if it == nil {
		return notFound("no interface is pinned as %q", name)
	}
	it.stats.clear()
	return nil
}

// Bus returns the monitoring data of every present interface, keyed by pinned
// name. With drain, the pending trace entries are handed over and forgotten.
func (e *Engine) Bus(drain bool) map[string]BusInterface {
	e.mu.Lock()
	type entry struct {
		name  string
		stats *busStats
	}
	list := make([]entry, 0, len(e.ifaces))
	for name, it := range e.ifaces {
		list = append(list, entry{name, it.stats})
	}
	e.mu.Unlock()
	out := make(map[string]BusInterface, len(list))
	for _, en := range list {
		out[en.name] = en.stats.snapshot(drain)
	}
	return out
}

// ---- Raw send ----

// RawFrame is a free-form frame typed by the operator (RUN-7).
type RawFrame struct {
	Interface string `json:"interface"`
	ID        uint32 `json:"id"`
	Extended  bool   `json:"extended"`
	Data      string `json:"data"`
}

const rawHistoryLen = 10

// SendRaw transmits one raw frame on the interface it names.
func (e *Engine) SendRaw(rf RawFrame) error {
	data, err := can.ParseHex(rf.Data)
	if err != nil {
		return invalid("data", "%v", err)
	}
	f := can.Frame{ID: rf.ID, Extended: rf.Extended, Data: data}
	if rf.ID > can.MaxID(rf.Extended) {
		return invalid("id", "%v", f.Check())
	}
	if err := f.Check(); err != nil {
		return invalid("data", "%v", err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	it, perr := e.presentLocked(rf.Interface)
	if perr != nil {
		return perr
	}
	if it.port == nil {
		return busError("interface %q is %s", rf.Interface, it.info.State)
	}
	if err := it.port.Send(f); err != nil {
		e.log.Error("raw send failed", "interface", rf.Interface, "id", store.FormatID(f.ID, f.Extended), "error", err)
		return busError("send on %s failed: %v", rf.Interface, err)
	}
	it.stats.record(true, time.Now(), f)
	rf.Data = can.Hex(data)
	h := e.rawHistory[rf.Interface]
	kept := []RawFrame{rf}
	for _, old := range h {
		if old != rf && len(kept) < rawHistoryLen {
			kept = append(kept, old)
		}
	}
	e.rawHistory[rf.Interface] = kept
	e.log.Info("raw frame sent", "interface", rf.Interface, "id", store.FormatID(f.ID, f.Extended), "data", rf.Data)
	e.bump()
	return nil
}

// State is everything a browser needs besides bus data.
type State struct {
	Run        RunState              `json:"run"`
	Interfaces []Interface           `json:"interfaces"`
	RawHistory map[string][]RawFrame `json:"raw_history"`
}

// Snapshot returns the current state and the version it corresponds to.
func (e *Engine) Snapshot() (State, uint64) {
	v := e.version.Load()
	e.mu.Lock()
	defer e.mu.Unlock()
	hist := make(map[string][]RawFrame, len(e.rawHistory))
	for k, h := range e.rawHistory {
		hist[k] = append([]RawFrame(nil), h...)
	}
	return State{Run: e.runStateLocked(), Interfaces: e.interfacesLocked(), RawHistory: hist}, v
}
