package engine

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/selvedge/candy/internal/can"
	"github.com/selvedge/candy/internal/store"
)

type run struct {
	scenarioID   string
	scenarioName string
	started      time.Time
	warnings     []string
	equipment    []*runEquipment
	byKey        map[string]*runMessage // immutable after start
}

type runEquipment struct {
	id, name   string
	iface      string // pinned name, may change during the run
	savedIface string
	messages   []*runMessage
}

type runMessage struct {
	key      string
	eq       *runEquipment
	def      store.Message
	resolved uint32
	mode     string
	interval int
	paused   bool
	payload  []byte
	saved    []byte // payload as the saved scenario starts it

	mu        sync.Mutex // guards the fields below; taken from scheduler goroutines
	sendCount uint64
	lastErr   string
}

func (m *runMessage) frame() can.Frame {
	return can.Frame{ID: m.resolved, Extended: m.def.Extended, Data: append([]byte(nil), m.payload...)}
}

// result records the outcome of one transmission. A failure is logged when
// it starts and when it clears, not once per frame (NF-6).
func (m *runMessage) result(err error, log *slog.Logger) {
	m.mu.Lock()
	prev := m.lastErr
	if err == nil {
		m.sendCount++
		m.lastErr = ""
	} else {
		m.lastErr = err.Error()
	}
	cur := m.lastErr
	m.mu.Unlock()
	switch {
	case cur != "" && cur != prev:
		log.Error("transmit failed", "message", m.key, "interface", m.eq.iface, "error", cur)
	case cur == "" && prev != "":
		log.Info("transmit recovered", "message", m.key, "interface", m.eq.iface)
	}
}

// ---- Views ----

type RunOptionByte struct {
	Index      int            `json:"index"`
	Label      string         `json:"label,omitempty"`
	Value      int            `json:"value"`
	SavedValue int            `json:"saved_value"`
	Options    []store.Option `json:"options"`
}

type RunMessage struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	ResolvedID  uint32          `json:"resolved_id"`
	Extended    bool            `json:"extended"`
	Length      int             `json:"length"`
	Mode        string          `json:"mode"`
	IntervalMs  int             `json:"interval_ms,omitempty"`
	Paused      bool            `json:"paused"`
	Payload     []int           `json:"payload"`
	OptionBytes []RunOptionByte `json:"option_bytes"`
	SendCount   uint64          `json:"send_count"`
	Error       string          `json:"error,omitempty"`
}

type RunEquipment struct {
	ID             string       `json:"id"`
	Name           string       `json:"name"`
	Interface      string       `json:"interface"`
	SavedInterface string       `json:"saved_interface"`
	Messages       []RunMessage `json:"messages"`
}

type RunState struct {
	Active       bool           `json:"active"`
	ScenarioID   string         `json:"scenario_id,omitempty"`
	ScenarioName string         `json:"scenario_name,omitempty"`
	StartedAt    *time.Time     `json:"started_at,omitempty"`
	Dirty        bool           `json:"dirty"`
	Warnings     []string       `json:"warnings"`
	Equipment    []RunEquipment `json:"equipment"`
}

func (e *Engine) runStateLocked() RunState {
	r := e.run
	if r == nil {
		return RunState{Warnings: []string{}, Equipment: []RunEquipment{}}
	}
	started := r.started
	out := RunState{
		Active: true, ScenarioID: r.scenarioID, ScenarioName: r.scenarioName, StartedAt: &started,
		Warnings: append([]string{}, r.warnings...), Equipment: make([]RunEquipment, 0, len(r.equipment)),
	}
	for _, re := range r.equipment {
		ve := RunEquipment{ID: re.id, Name: re.name, Interface: re.iface, SavedInterface: re.savedIface, Messages: make([]RunMessage, 0, len(re.messages))}
		if re.iface != re.savedIface {
			out.Dirty = true
		}
		for _, m := range re.messages {
			vm := RunMessage{
				ID: m.def.ID, Name: m.def.Name, ResolvedID: m.resolved, Extended: m.def.Extended,
				Length: m.def.Length, Mode: m.mode, Paused: m.paused,
				Payload: make([]int, len(m.payload)), OptionBytes: []RunOptionByte{},
			}
			if m.mode == store.ModeCyclic {
				vm.IntervalMs = m.interval
			}
			for i, b := range m.payload {
				vm.Payload[i] = int(b)
				if d := m.def.Payload[i]; d.IsOption() {
					vm.OptionBytes = append(vm.OptionBytes, RunOptionByte{
						Index: i, Label: d.Label, Value: int(b), SavedValue: int(m.saved[i]), Options: d.Options,
					})
				}
			}
			if !bytes.Equal(m.payload, m.saved) {
				out.Dirty = true
			}
			m.mu.Lock()
			vm.SendCount, vm.Error = m.sendCount, m.lastErr
			m.mu.Unlock()
			ve.Messages = append(ve.Messages, vm)
		}
		out.Equipment = append(out.Equipment, ve)
	}
	return out
}

// RunState returns the state of the run, active or not.
func (e *Engine) RunState() RunState {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.runStateLocked()
}

// RunningScenario returns the id of the running scenario, or "".
func (e *Engine) RunningScenario() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.run == nil {
		return ""
	}
	return e.run.scenarioID
}

// RunUsesEquipment reports whether the active run includes an equipment.
func (e *Engine) RunUsesEquipment(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.run == nil {
		return false
	}
	for _, re := range e.run.equipment {
		if re.id == id {
			return true
		}
	}
	return false
}

// ---- Start and stop ----

// Start loads a scenario fresh from disk, applies its interface settings and
// begins transmitting its cyclic messages (RUN-1).
func (e *Engine) Start(scenarioID string) (RunState, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.run != nil {
		return RunState{}, conflict("a run is already active (%s); stop it before starting another", e.run.scenarioName)
	}
	file, err := e.st.GetScenario(scenarioID)
	if errors.Is(err, store.ErrNotFound) {
		return RunState{}, notFound("scenario %q does not exist", scenarioID)
	}
	if err != nil {
		return RunState{}, busError("cannot read scenario: %v", err)
	}
	if file.Err != nil {
		return RunState{}, invalid(fieldOf(file.Err), "scenario %q is invalid: %v", scenarioID, file.Err)
	}
	sc := file.Scenario
	lib, bad, err := e.st.Library()
	if err != nil {
		return RunState{}, busError("cannot read equipment library: %v", err)
	}
	errs, warnings := store.CheckScenario(sc, lib, bad)
	if len(errs) > 0 {
		return RunState{}, invalid(errs[0].Field, "scenario %q cannot start: %s", sc.Name, errs[0].Message)
	}

	e.refreshLocked()
	bound := make([]string, 0, len(sc.Equipment))
	for _, se := range sc.Equipment {
		bound = append(bound, se.Interface)
	}
	if missing := e.missingLocked(bound); len(missing) > 0 {
		noun := "interface " + missing[0] + " is"
		if len(missing) > 1 {
			noun = "interfaces " + strings.Join(missing, ", ") + " are"
		}
		return RunState{}, conflict("cannot start %s: %s not present. Reassign the equipment or plug the adapter in", sc.Name, noun)
	}

	// Apply the scenario's bus settings, bringing interfaces up (IF-6).
	for _, si := range sc.Interfaces {
		it := e.ifaces[si.Name]
		if it == nil || !it.present {
			continue // listed but unused and absent
		}
		info := it.info
		// Candy sends classic CAN only, so FD mode is switched off.
		differs := info.Configurable && (info.Bitrate != si.Bitrate || info.FD)
		if differs || info.State == can.StateBusOff {
			e.closePort(it)
			cfg := can.Config{Bitrate: si.Bitrate}
			if err := e.drv.Configure(info.Name, cfg); err != nil {
				e.log.Error("start refused: interface configuration failed", "scenario", sc.ID, "interface", si.Name, "error", err)
				e.refreshLocked()
				return RunState{}, busError("cannot configure %s: %v", si.Name, err)
			}
			e.log.Info("interface configured for run", "interface", si.Name, "bitrate", si.Bitrate)
		}
		if differs || info.State == can.StateDown || info.State == can.StateBusOff {
			if err := e.drv.SetUp(info.Name, true); err != nil {
				e.log.Error("start refused: interface up failed", "scenario", sc.ID, "interface", si.Name, "error", err)
				e.refreshLocked()
				return RunState{}, busError("cannot bring %s up: %v", si.Name, err)
			}
		}
	}

	r := &run{scenarioID: sc.ID, scenarioName: sc.Name, started: time.Now(), warnings: warnings, byKey: map[string]*runMessage{}}
	for _, se := range sc.Equipment {
		eq := lib[se.EquipmentID]
		re := &runEquipment{id: eq.ID, name: eq.Name, iface: se.Interface, savedIface: se.Interface}
		for i := range eq.Messages {
			def := eq.Messages[i]
			sm := se.Messages[def.ID]
			mode := store.EffectiveMode(&def, sm)
			if mode == store.ModeDisabled {
				continue
			}
			m := &runMessage{
				key: eq.ID + "/" + def.ID, eq: re, def: def, resolved: store.ResolveID(eq, &def),
				mode: mode, interval: store.EffectiveInterval(&def, sm), payload: make([]byte, len(def.Payload)),
			}
			for j, b := range def.Payload {
				m.payload[j] = byte(b.Value)
			}
			for idx, v := range sm.Overrides {
				m.payload[idx] = byte(v)
			}
			m.saved = append([]byte(nil), m.payload...)
			re.messages = append(re.messages, m)
			r.byKey[m.key] = m
		}
		r.equipment = append(r.equipment, re)
	}
	e.run = r
	e.log.Info("run started", "scenario", sc.ID, "equipment", len(r.equipment), "warnings", len(warnings))
	e.refreshLocked()
	e.bump()
	return e.runStateLocked(), nil
}

func fieldOf(err error) string {
	var fe *store.FieldError
	if errors.As(err, &fe) {
		return fe.Field
	}
	return ""
}

// Stop ends the run. Every scheduler has exited when it returns, so no frame
// follows (RUN-2, NF-5). Stopping with no run active is not an error.
func (e *Engine) Stop() RunState {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.run != nil {
		id := e.run.scenarioID
		e.run = nil
		e.reconcileLocked()
		e.log.Info("run stopped", "scenario", id)
		e.bump()
	}
	return e.runStateLocked()
}

// ---- Runtime changes ----

func (e *Engine) equipmentLocked(eq string) (*runEquipment, error) {
	if e.run == nil {
		return nil, conflict("no run is active")
	}
	for _, re := range e.run.equipment {
		if re.id == eq {
			return re, nil
		}
	}
	return nil, notFound("equipment %q is not part of the run", eq)
}

func (e *Engine) messageLocked(eq, msg string) (*runMessage, error) {
	re, err := e.equipmentLocked(eq)
	if err != nil {
		return nil, err
	}
	for _, m := range re.messages {
		if m.def.ID == msg {
			return m, nil
		}
	}
	return nil, notFound("message %s/%s is not part of the run", eq, msg)
}

// PauseMessage pauses or resumes one cyclic message (RUN-4).
func (e *Engine) PauseMessage(eq, msg string, paused bool) (RunState, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	m, err := e.messageLocked(eq, msg)
	if err != nil {
		return RunState{}, err
	}
	if m.mode != store.ModeCyclic {
		return RunState{}, conflict("message %s/%s is not cyclic", eq, msg)
	}
	if m.paused != paused {
		m.paused = paused
		e.reconcileLocked()
		e.log.Info("message "+pauseWord(paused), "message", m.key)
		e.bump()
	}
	return e.runStateLocked(), nil
}

// PauseEquipment pauses or resumes every cyclic message of an equipment.
func (e *Engine) PauseEquipment(eq string, paused bool) (RunState, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	re, err := e.equipmentLocked(eq)
	if err != nil {
		return RunState{}, err
	}
	for _, m := range re.messages {
		if m.mode == store.ModeCyclic {
			m.paused = paused
		}
	}
	e.reconcileLocked()
	e.log.Info("equipment "+pauseWord(paused), "equipment", eq)
	e.bump()
	return e.runStateLocked(), nil
}

func pauseWord(paused bool) string {
	if paused {
		return "paused"
	}
	return "resumed"
}

// SetByte selects another named value for an option byte. A cyclic message
// carries it from its next scheduled transmission; the period is untouched
// (RUN-5).
func (e *Engine) SetByte(eq, msg string, index, value int) (RunState, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	m, err := e.messageLocked(eq, msg)
	if err != nil {
		return RunState{}, err
	}
	if index < 0 || index >= len(m.payload) || !m.def.Payload[index].IsOption() {
		return RunState{}, invalid("index", "byte %d of %s/%s is not an option byte", index, eq, msg)
	}
	name := ""
	for _, o := range m.def.Payload[index].Options {
		if int(o.Value) == value {
			name = o.Name
		}
	}
	if name == "" {
		return RunState{}, invalid("value", "0x%02X is not one of the named values of byte %d", value, index)
	}
	m.payload[index] = byte(value)
	e.pushPayloadLocked(m)
	e.log.Info("option byte changed", "message", m.key, "byte", index, "value", fmt.Sprintf("0x%02X", value), "name", name)
	e.bump()
	return e.runStateLocked(), nil
}

func (e *Engine) pushPayloadLocked(m *runMessage) {
	if it := e.ifaces[m.eq.iface]; it != nil && it.sched != nil && it.jobs[m.key] {
		it.sched.UpdateData(m.key, m.payload)
	}
}

// SendOnDemand transmits an on-demand message once, with its current option
// byte values (RUN-6).
func (e *Engine) SendOnDemand(eq, msg string) (RunState, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	m, err := e.messageLocked(eq, msg)
	if err != nil {
		return RunState{}, err
	}
	if m.mode != store.ModeOnDemand {
		return RunState{}, conflict("message %s/%s is not an on-demand message", eq, msg)
	}
	it := e.ifaces[m.eq.iface]
	if it == nil || !it.present {
		return RunState{}, busError("interface %q is not present", m.eq.iface)
	}
	if it.port == nil {
		return RunState{}, busError("interface %q is %s", m.eq.iface, it.info.State)
	}
	f := m.frame()
	serr := it.port.Send(f)
	m.result(serr, e.log)
	e.bump()
	if serr != nil {
		return RunState{}, busError("send on %s failed: %v", m.eq.iface, serr)
	}
	it.stats.record(true, time.Now(), f)
	e.log.Info("on-demand message sent", "message", m.key, "interface", m.eq.iface, "data", can.Hex(f.Data))
	return e.runStateLocked(), nil
}

// MoveEquipment rebinds an equipment to another interface during the run
// (IF-11). The change is a runtime change until saved (RUN-8).
func (e *Engine) MoveEquipment(eq, to string) (RunState, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	re, err := e.equipmentLocked(eq)
	if err != nil {
		return RunState{}, err
	}
	if _, err := e.presentLocked(to); err != nil {
		return RunState{}, err
	}
	if re.iface != to {
		from := re.iface
		re.iface = to
		e.reconcileLocked()
		e.log.Info("equipment moved", "equipment", eq, "from", from, "to", to)
		e.bump()
	}
	return e.runStateLocked(), nil
}

// SaveRun writes the current option byte values and interface bindings back
// to the scenario file (RUN-9).
func (e *Engine) SaveRun() (RunState, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r := e.run
	if r == nil {
		return RunState{}, conflict("no run is active")
	}
	file, err := e.st.GetScenario(r.scenarioID)
	if err != nil || file.Err != nil {
		if err == nil {
			err = file.Err
		}
		return RunState{}, conflict("cannot save: scenario file %q is unreadable: %v", r.scenarioID, err)
	}
	sc := file.Scenario
	for _, re := range r.equipment {
		var se *store.ScenarioEquipment
		for i := range sc.Equipment {
			if sc.Equipment[i].EquipmentID == re.id {
				se = &sc.Equipment[i]
			}
		}
		if se == nil {
			return RunState{}, conflict("cannot save: equipment %q is no longer in the scenario file", re.id)
		}
		se.Interface = re.iface
		if sc.Interface(re.iface) == nil {
			si := store.ScenarioInterface{Name: re.iface, Bitrate: 500000}
			if it := e.ifaces[re.iface]; it != nil && it.present {
				if it.info.Bitrate > 0 {
					si.Bitrate = it.info.Bitrate
				}
			}
			sc.Interfaces = append(sc.Interfaces, si)
		}
		for _, m := range re.messages {
			sm := se.Messages[m.def.ID]
			for i, d := range m.def.Payload {
				if !d.IsOption() {
					continue
				}
				if m.payload[i] == byte(d.Value) {
					delete(sm.Overrides, i)
				} else {
					if sm.Overrides == nil {
						sm.Overrides = map[int]store.Hex{}
					}
					sm.Overrides[i] = store.Hex(m.payload[i])
				}
			}
			if len(sm.Overrides) == 0 {
				sm.Overrides = nil
			}
			if sm.Mode == "" && sm.IntervalMs == 0 && sm.Overrides == nil {
				delete(se.Messages, m.def.ID)
				continue
			}
			if se.Messages == nil {
				se.Messages = map[string]store.ScenarioMessage{}
			}
			se.Messages[m.def.ID] = sm
		}
	}
	if _, err := e.st.SaveScenario(sc, file.Version, false); err != nil {
		e.log.Error("saving runtime values failed", "scenario", r.scenarioID, "error", err)
		return RunState{}, conflict("cannot save scenario: %v", err)
	}
	for _, re := range r.equipment {
		re.savedIface = re.iface
		for _, m := range re.messages {
			m.saved = append(m.saved[:0], m.payload...)
		}
	}
	e.log.Info("runtime values saved to scenario", "scenario", r.scenarioID)
	e.bump()
	return e.runStateLocked(), nil
}

// ResetRun returns option bytes and interface bindings to the saved scenario
// (RUN-9).
func (e *Engine) ResetRun() (RunState, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	r := e.run
	if r == nil {
		return RunState{}, conflict("no run is active")
	}
	for _, re := range r.equipment {
		re.iface = re.savedIface
	}
	e.reconcileLocked()
	for _, re := range r.equipment {
		for _, m := range re.messages {
			if !bytes.Equal(m.payload, m.saved) {
				copy(m.payload, m.saved)
				e.pushPayloadLocked(m)
			}
		}
	}
	e.log.Info("runtime values reset to saved", "scenario", r.scenarioID)
	e.bump()
	return e.runStateLocked(), nil
}
