package engine_test

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/selvedge/candy/internal/can"
	"github.com/selvedge/candy/internal/engine"
	"github.com/selvedge/candy/internal/store"
	"github.com/selvedge/candy/internal/testbus"
)

// ---- fixtures ----

type fixture struct {
	t   *testing.T
	bus *testbus.Bus
	st  *store.Store
	eng *engine.Engine
}

func setup(t *testing.T, ifaces int) *fixture {
	t.Helper()
	f := &fixture{t: t, bus: testbus.New(t, ifaces)}
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f.st = st
	f.restart()
	return f
}

// restart replaces the engine, as a service restart does.
func (f *fixture) restart() {
	f.t.Helper()
	if f.eng != nil {
		f.eng.Close()
	}
	eng, err := engine.New(f.bus.Driver, f.st, testbus.Quiet())
	if err != nil {
		f.t.Fatal(err)
	}
	f.eng = eng
	f.t.Cleanup(eng.Close)
}

func bytesOf(vals ...int) []store.Byte {
	out := make([]store.Byte, len(vals))
	for i, v := range vals {
		out[i].Value = store.Hex(v)
	}
	return out
}

func cyclic(id string, canID int, intervalMs int, payload ...int) store.Message {
	return store.Message{ID: id, Name: id, BaseID: store.Hex(canID), Extended: canID > 0x7FF, Length: len(payload),
		DefaultMode: store.ModeCyclic, DefaultIntervalMs: intervalMs, Payload: bytesOf(payload...)}
}

func onDemand(id string, canID int, payload ...int) store.Message {
	m := cyclic(id, canID, 0, payload...)
	m.DefaultMode = store.ModeOnDemand
	return m
}

// withState turns byte 0 into the option byte of AC-3.
func withState(m store.Message) store.Message {
	m.Payload = append([]store.Byte(nil), m.Payload...)
	m.Payload[0] = store.Byte{Value: 0x01, Label: "State", Options: []store.Option{{Name: "Idle", Value: 0x01}, {Name: "Running", Value: 0x02}}}
	return m
}

func (f *fixture) equipment(id string, msgs ...store.Message) {
	f.t.Helper()
	e := &store.Equipment{ID: id, Name: strings.ToUpper(id), Messages: msgs}
	if _, err := f.st.SaveEquipment(e, "", true); err != nil {
		f.t.Fatal(err)
	}
}

// scenario binds equipment ids to interfaces: pairs of (equipment, interface).
func (f *fixture) scenario(id string, bindings ...string) {
	f.t.Helper()
	sc := &store.Scenario{ID: id, Name: "Scenario " + id}
	seen := map[string]bool{}
	for i := 0; i+1 < len(bindings); i += 2 {
		if !seen[bindings[i+1]] {
			seen[bindings[i+1]] = true
			sc.Interfaces = append(sc.Interfaces, store.ScenarioInterface{Name: bindings[i+1], Bitrate: 500000})
		}
		sc.Equipment = append(sc.Equipment, store.ScenarioEquipment{EquipmentID: bindings[i], Interface: bindings[i+1]})
	}
	if _, err := f.st.SaveScenario(sc, "", true); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) start(id string) {
	f.t.Helper()
	if _, err := f.eng.Start(id); err != nil {
		f.t.Fatalf("start %s: %v", id, err)
	}
}

func must(t *testing.T) func(engine.RunState, error) {
	return func(_ engine.RunState, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
}

func wantStatus(t *testing.T, err error, status int, contains string) {
	t.Helper()
	var ee *engine.Error
	if !errors.As(err, &ee) {
		t.Fatalf("want a refusal with status %d, got %v", status, err)
	}
	if ee.Status != status || !strings.Contains(ee.Message, contains) {
		t.Fatalf("want status %d mentioning %q, got %d %q", status, contains, ee.Status, ee.Message)
	}
}

func within(t *testing.T, what string, got, want, tol int) {
	t.Helper()
	if got < want-tol || got > want+tol {
		t.Errorf("%s: got %d, want %d ± %d", what, got, want, tol)
	}
}

func iface(t *testing.T, eng *engine.Engine, name string) engine.Interface {
	t.Helper()
	for _, i := range eng.Interfaces() {
		if i.Name == name {
			return i
		}
	}
	t.Fatalf("interface %q is not listed", name)
	return engine.Interface{}
}

// periods returns the gaps between consecutive frames in milliseconds.
func periods(evs []can.Event) []float64 {
	var out []float64
	for i := 1; i < len(evs); i++ {
		out = append(out, float64(evs[i].Time.Sub(evs[i-1].Time))/float64(time.Millisecond))
	}
	return out
}

// ---- acceptance checks ----

// AC-1 (RUN-1, NF-1) and AC-2 (RUN-2, NF-5).
func TestAC1_AC2_CyclicTimingAndStop(t *testing.T) {
	if testing.Short() {
		t.Skip("10 s observation")
	}
	f := setup(t, 1)
	f.equipment("eq", cyclic("beat", 0x123, 50, 0xDE, 0xAD, 0xBE, 0xEF))
	f.scenario("s", "eq", f.bus.Names[0])
	obs := f.bus.Observe(f.bus.Names[0])

	f.start("s")
	time.Sleep(10 * time.Second)
	frames := obs.Frames()
	f.eng.Stop()
	atStop := obs.Count()

	within(t, "frames in 10 s at 50 ms", len(frames), 200, 2)
	for _, ev := range frames {
		if ev.Frame.ID != 0x123 || ev.Frame.Extended || can.Hex(ev.Frame.Data) != "DE AD BE EF" {
			t.Fatalf("unexpected frame %+v", ev.Frame)
		}
	}
	ps := periods(frames)
	sum, worst := 0.0, 0.0
	for _, p := range ps {
		sum += p
		worst = math.Max(worst, math.Abs(p-50))
	}
	mean := sum / float64(len(ps))
	t.Logf("NF-1: mean period %.3f ms, worst deviation %.3f ms over %d periods", mean, worst, len(ps))
	if math.Abs(mean-50) > 0.5 {
		t.Errorf("NF-1: mean period %.3f ms is not within 1%% of 50 ms", mean)
	}
	if worst >= 5 {
		t.Errorf("NF-1: jitter %.3f ms is not under 5 ms", worst)
	}

	// AC-2: nothing after stop.
	time.Sleep(300 * time.Millisecond)
	if extra := obs.Count() - atStop; extra > 0 {
		t.Errorf("AC-2: %d frames appeared after stop", extra)
	}
	if obs.Count()-len(frames) > 1 {
		t.Errorf("AC-2: frames kept coming between observation and stop")
	}
}

// AC-3 (RUN-5): option byte change lands on the next cycle, period undisturbed.
func TestAC3_OptionByteChange(t *testing.T) {
	f := setup(t, 1)
	f.equipment("eq", withState(cyclic("beat", 0x200, 50, 0x01, 0xAA)))
	f.scenario("s", "eq", f.bus.Names[0])
	obs := f.bus.Observe(f.bus.Names[0])
	f.start("s")
	time.Sleep(520 * time.Millisecond)
	changed := time.Now()
	must(t)(f.eng.SetByte("eq", "beat", 0, 0x02))
	time.Sleep(520 * time.Millisecond)
	f.eng.Stop()

	frames := obs.Frames()
	after := 0
	for _, ev := range frames {
		want := byte(0x01)
		if ev.Time.After(changed.Add(50 * time.Millisecond)) {
			want = 0x02
			after++
		} else if ev.Time.After(changed) {
			continue // the cycle in which the change happened
		}
		if ev.Frame.Data[0] != want || ev.Frame.Data[1] != 0xAA {
			t.Fatalf("frame at %v has data % X, want byte 0 = %02X", ev.Time.Sub(changed), ev.Frame.Data, want)
		}
	}
	if after < 8 {
		t.Fatalf("only %d frames after the change", after)
	}
	for _, p := range periods(frames) {
		if math.Abs(p-50) >= 5 {
			t.Errorf("period disturbed: %.2f ms", p)
		}
	}
	if _, err := f.eng.SetByte("eq", "beat", 0, 0x55); err == nil {
		t.Error("a value that is not a named option must be refused")
	}
	if _, err := f.eng.SetByte("eq", "beat", 1, 0x02); err == nil {
		t.Error("changing a fixed byte must be refused")
	}
}

// AC-4 (RUN-8, RUN-9): runtime changes are lost unless saved.
func TestAC4_SaveAndRestart(t *testing.T) {
	f := setup(t, 1)
	f.equipment("eq", withState(cyclic("beat", 0x200, 20, 0x01)))
	f.scenario("s", "eq", f.bus.Names[0])
	obs := f.bus.Observe(f.bus.Names[0])
	firstByte := func() byte {
		t.Helper()
		obs.Reset()
		time.Sleep(100 * time.Millisecond)
		fr := obs.Frames()
		if len(fr) == 0 {
			t.Fatal("no frames")
		}
		return fr[len(fr)-1].Frame.Data[0]
	}

	f.start("s")
	must(t)(f.eng.SetByte("eq", "beat", 0, 0x02))
	if b := firstByte(); b != 0x02 {
		t.Fatalf("after change: %02X", b)
	}
	if !f.eng.RunState().Dirty {
		t.Error("run should be marked as differing from the saved scenario")
	}
	f.eng.Stop()
	f.start("s")
	if b := firstByte(); b != 0x01 {
		t.Fatalf("restart without saving: byte 0 is %02X, want 01", b)
	}

	must(t)(f.eng.SetByte("eq", "beat", 0, 0x02))
	must(t)(f.eng.SaveRun())
	if f.eng.RunState().Dirty {
		t.Error("run should be clean after saving")
	}
	f.eng.Stop()
	f.start("s")
	if b := firstByte(); b != 0x02 {
		t.Fatalf("restart after saving: byte 0 is %02X, want 02", b)
	}

	// RUN-9: reset returns to the saved value.
	must(t)(f.eng.SetByte("eq", "beat", 0, 0x01))
	must(t)(f.eng.ResetRun())
	if b := firstByte(); b != 0x02 {
		t.Fatalf("after reset: byte 0 is %02X, want 02", b)
	}
}

// AC-5 (RUN-6).
func TestAC5_OnDemand(t *testing.T) {
	f := setup(t, 1)
	f.equipment("eq", withState(onDemand("cmd", 0x300, 0x01, 0x10)))
	f.scenario("s", "eq", f.bus.Names[0])
	obs := f.bus.Observe(f.bus.Names[0])
	f.start("s")
	must(t)(f.eng.SetByte("eq", "cmd", 0, 0x02))
	for i := 0; i < 3; i++ {
		must(t)(f.eng.SendOnDemand("eq", "cmd"))
	}
	time.Sleep(200 * time.Millisecond)
	frames := obs.Frames()
	if len(frames) != 3 {
		t.Fatalf("want exactly 3 frames, got %d", len(frames))
	}
	if can.Hex(frames[0].Frame.Data) != "02 10" {
		t.Errorf("on-demand frame should carry the current option value, got %s", can.Hex(frames[0].Frame.Data))
	}
	if n := f.eng.RunState().Equipment[0].Messages[0].SendCount; n != 3 {
		t.Errorf("send count: got %d, want 3", n)
	}
}

// AC-6 (RUN-7).
func TestAC6_RawSend(t *testing.T) {
	f := setup(t, 2)
	f.equipment("eq", onDemand("cmd", 0x300, 0x01))
	f.scenario("s", "eq", f.bus.Names[0])
	obs0, obs1 := f.bus.Observe(f.bus.Names[0]), f.bus.Observe(f.bus.Names[1])
	f.start("s")
	raw := engine.RawFrame{Interface: f.bus.Names[1], ID: 0x18DAF110, Extended: true, Data: "00 01 02 03 04 05 06 0B"}
	if err := f.eng.SendRaw(raw); err != nil {
		t.Fatal(err)
	}
	testbus.Settle()
	got := obs1.Frames()
	if len(got) != 1 {
		t.Fatalf("observer on %s saw %d frames, want 1", f.bus.Names[1], len(got))
	}
	fr := got[0].Frame
	if fr.ID != 0x18DAF110 || !fr.Extended || fr.FD || len(fr.Data) != 8 || fr.Data[7] != 0x0B {
		t.Errorf("unexpected frame %+v", fr)
	}
	if obs0.Count() != 0 {
		t.Errorf("%s saw %d frames, want none", f.bus.Names[0], obs0.Count())
	}
	for _, bad := range []engine.RawFrame{
		{Interface: f.bus.Names[1], ID: 0x800, Data: "00"},                         // 11-bit overflow
		{Interface: f.bus.Names[1], ID: 0x100, Data: "00 01 02 03 04 05 06 07 08"}, // classic > 8
		{Interface: f.bus.Names[1], ID: 0x100, Data: "0G"},
	} {
		if err := f.eng.SendRaw(bad); err == nil {
			t.Errorf("raw frame %+v should be refused", bad)
		}
	}
}

// AC-7 (EQ-5).
func TestAC7_NodeIDResolution(t *testing.T) {
	f := setup(t, 1)
	node := store.Hex(0x21)
	m := cyclic("beat", 0x18FF0000, 20, 0x00)
	m.UsesNodeID = true
	e := &store.Equipment{ID: "pump", Name: "Pump", NodeID: &node, Messages: []store.Message{m}}
	if _, err := f.st.SaveEquipment(e, "", true); err != nil {
		t.Fatal(err)
	}
	f.scenario("s", "pump", f.bus.Names[0])
	obs := f.bus.Observe(f.bus.Names[0])
	f.start("s")
	time.Sleep(100 * time.Millisecond)
	frames := obs.Frames()
	if len(frames) == 0 {
		t.Fatal("no frames")
	}
	for _, ev := range frames {
		if ev.Frame.ID != 0x18FF0021 || !ev.Frame.Extended {
			t.Fatalf("got id 0x%X extended=%v, want 0x18FF0021 extended", ev.Frame.ID, ev.Frame.Extended)
		}
	}
}

// AC-8 (SC-3, IF-2).
func TestAC8_EquipmentPerInterface(t *testing.T) {
	f := setup(t, 2)
	f.equipment("one", cyclic("m", 0x101, 20, 1))
	f.equipment("two", cyclic("m", 0x102, 20, 2))
	f.scenario("s", "one", f.bus.Names[0], "two", f.bus.Names[1])
	obs0, obs1 := f.bus.Observe(f.bus.Names[0]), f.bus.Observe(f.bus.Names[1])
	f.start("s")
	time.Sleep(200 * time.Millisecond)
	f.eng.Stop()
	if len(obs0.WithID(0x101)) < 8 || len(obs1.WithID(0x102)) < 8 {
		t.Fatalf("missing traffic: %d and %d frames", len(obs0.WithID(0x101)), len(obs1.WithID(0x102)))
	}
	if n := len(obs0.WithID(0x102)) + len(obs1.WithID(0x101)); n != 0 {
		t.Errorf("%d frames appeared on the wrong interface", n)
	}
}

// AC-9 (SC-7).
func TestAC9_LibraryEditReachesScenario(t *testing.T) {
	f := setup(t, 1)
	f.equipment("eq", cyclic("m", 0x101, 20, 0x11, 0x22))
	f.scenario("s", "eq", f.bus.Names[0])
	obs := f.bus.Observe(f.bus.Names[0])
	f.start("s")
	time.Sleep(60 * time.Millisecond)
	f.eng.Stop()

	file, _ := f.st.GetEquipment("eq")
	file.Equipment.Messages[0].Payload[1].Value = 0x99
	if _, err := f.st.SaveEquipment(file.Equipment, file.Version, false); err != nil {
		t.Fatal(err)
	}
	obs.Reset()
	f.start("s")
	time.Sleep(60 * time.Millisecond)
	fr := obs.Frames()
	if len(fr) == 0 || can.Hex(fr[0].Frame.Data) != "11 99" {
		t.Fatalf("want 11 99 after the library edit, got %v", fr)
	}
}

// AC-10 (MON-1).
func TestAC10_ReceiveStatistics(t *testing.T) {
	if testing.Short() {
		t.Skip("5 s observation")
	}
	f := setup(t, 1)
	name := f.bus.Names[0]
	ext := f.bus.Observe(name)
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	deadline := time.After(5 * time.Second)
loop:
	for {
		select {
		case <-deadline:
			break loop
		case <-tick.C:
			if err := ext.Send(can.Frame{ID: 0x123, Data: []byte{1, 2, 3}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	testbus.Settle()
	rx := f.eng.Bus(false)[name].Rx
	if len(rx) != 1 {
		t.Fatalf("want one row, got %+v", rx)
	}
	row := rx[0]
	if row.ID != 0x123 || row.Extended || row.Length != 3 || row.Data != "01 02 03" {
		t.Errorf("row %+v", row)
	}
	within(t, "count", int(row.Count), 50, 2)
	if math.Abs(row.CycleMs-100) > 10 {
		t.Errorf("cycle time %.1f ms, want near 100", row.CycleMs)
	}
	if err := f.eng.ClearStats(name); err != nil || len(f.eng.Bus(false)[name].Rx) != 0 {
		t.Errorf("MON-6: statistics not cleared")
	}
}

// NF-4: 2,000 frames per second without losing any from the statistics.
func TestNF4_ReceiveLoad(t *testing.T) {
	f := setup(t, 1)
	name := f.bus.Names[0]
	ext := f.bus.Observe(name)
	const total = 4000
	start := time.Now()
	for i := 0; i < total; i++ {
		if err := ext.Send(can.Frame{ID: uint32(0x100 + i%20), Data: []byte{byte(i)}}); err != nil {
			t.Fatal(err)
		}
		if d := time.Until(start.Add(time.Duration(i+1) * 500 * time.Microsecond)); d > 0 {
			time.Sleep(d)
		}
	}
	time.Sleep(100 * time.Millisecond)
	var sum uint64
	for _, r := range f.eng.Bus(false)[name].Rx {
		sum += r.Count
	}
	if sum != total {
		t.Errorf("statistics hold %d of %d frames sent in %v", sum, total, time.Since(start))
	}
}

// AC-16 (IF-5) and AC-17 (IF-9, IF-10).
func TestAC16_AC17_InterfaceDownAndUp(t *testing.T) {
	f := setup(t, 2)
	a, b := f.bus.Names[0], f.bus.Names[1]
	f.equipment("one", cyclic("m", 0x101, 20, 1))
	f.equipment("two", cyclic("m", 0x102, 20, 2))
	f.scenario("s", "one", a, "two", b)
	obsA, obsB := f.bus.Observe(a), f.bus.Observe(b)
	f.start("s")
	time.Sleep(100 * time.Millisecond)

	if _, err := f.eng.SetInterface(a, "down"); err != nil {
		t.Fatal(err)
	}
	testbus.Settle()
	obsA.Reset()
	obsB.Reset()
	time.Sleep(300 * time.Millisecond)
	if n := obsA.Count(); n != 0 {
		t.Errorf("AC-17: %d frames on %s while it is down", n, a)
	}
	if n := obsB.Count(); n < 12 {
		t.Errorf("AC-16: %s should keep transmitting, saw %d frames", b, n)
	}
	if v := iface(t, f.eng, a); v.State != "down" || v.Fault == "" {
		t.Errorf("AC-16: the fault is not shown: %+v", v)
	}
	if !f.eng.RunState().Active {
		t.Error("the run must stay active")
	}

	if _, err := f.eng.SetInterface(a, "up"); err != nil {
		t.Fatal(err)
	}
	up := time.Now()
	time.Sleep(time.Second)
	fr := obsA.Frames()
	if len(fr) < 40 {
		t.Fatalf("AC-17: only %d frames within 1 s of coming up", len(fr))
	}
	t.Logf("AC-17: first frame %v after up", fr[0].Time.Sub(up))
	if v := iface(t, f.eng, a); v.Fault != "" {
		t.Errorf("fault should clear, got %q", v.Fault)
	}
}

// AC-18 (IF-11).
func TestAC18_MoveEquipment(t *testing.T) {
	f := setup(t, 2)
	a, b := f.bus.Names[0], f.bus.Names[1]
	f.equipment("eq", cyclic("m", 0x101, 20, 1))
	f.scenario("s", "eq", a)
	obsA, obsB := f.bus.Observe(a), f.bus.Observe(b)
	f.start("s")
	time.Sleep(150 * time.Millisecond)
	must(t)(f.eng.MoveEquipment("eq", b))
	time.Sleep(150 * time.Millisecond)
	f.eng.Stop()
	fa, fb := obsA.Frames(), obsB.Frames()
	if len(fa) < 6 || len(fb) < 6 {
		t.Fatalf("frames: %d on %s, %d on %s", len(fa), a, len(fb), b)
	}
	if !fa[len(fa)-1].Time.Before(fb[0].Time) {
		t.Errorf("a frame appeared on %s after transmission began on %s", a, b)
	}
	within(t, "total frames across the move", len(fa)+len(fb), 16, 3)

	// RUN-8: the move is a runtime change until saved.
	file, _ := f.st.GetScenario("s")
	if file.Scenario.Equipment[0].Interface != a {
		t.Error("the saved scenario changed without a save")
	}
	f.start("s")
	must(t)(f.eng.MoveEquipment("eq", b))
	must(t)(f.eng.SaveRun())
	file, _ = f.st.GetScenario("s")
	if file.Scenario.Equipment[0].Interface != b || file.Scenario.Interface(b) == nil {
		t.Errorf("save did not record the new binding: %+v", file.Scenario)
	}
}

// AC-19 (IF-7).
func TestAC19_HotplugDetected(t *testing.T) {
	f := setup(t, 1)
	name := f.bus.Add()
	deadline := time.Now().Add(2 * time.Second)
	for {
		found := false
		for _, i := range f.eng.Interfaces() {
			if i.Name == name && i.Present {
				found = true
			}
		}
		if found {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s did not appear within 2 s", name)
		}
		time.Sleep(20 * time.Millisecond)
	}
	f.bus.Remove(name)
	time.Sleep(2 * engine.PollInterval)
	if v := iface(t, f.eng, name); v.Present || v.State != "absent" {
		t.Errorf("an unplugged adapter should stay listed as absent: %+v", v)
	}
}

// AC-20 (SC-8, section 4.7): the bundled sample scenario.
func TestAC20_SampleScenario(t *testing.T) {
	f := setup(t, 2)
	a, b := f.bus.Names[0], f.bus.Names[1]
	file, err := f.st.GetScenario("scenario-a")
	if err != nil || file.Err != nil {
		t.Fatalf("sample scenario: %v %v", err, file.Err)
	}
	// "Scenario A is bound to the two interfaces."
	sc := file.Scenario
	rebind := map[string]string{"can0": a, "can1": b}
	for i := range sc.Interfaces {
		sc.Interfaces[i].Name = rebind[sc.Interfaces[i].Name]
	}
	for i := range sc.Equipment {
		sc.Equipment[i].Interface = rebind[sc.Equipment[i].Interface]
	}
	if _, err := f.st.SaveScenario(sc, file.Version, false); err != nil {
		t.Fatal(err)
	}
	obsA, obsB := f.bus.Observe(a), f.bus.Observe(b)
	f.start("scenario-a")
	time.Sleep(2050 * time.Millisecond)
	f.eng.Stop()

	const hbA, statusB, hbC = 0x18FF010A, 0x321, 0x18FF030C
	within(t, "Equipment A heartbeat (100 ms)", len(obsA.WithID(hbA)), 21, 1)
	within(t, "Equipment B status (50 ms)", len(obsA.WithID(statusB)), 42, 1)
	within(t, "Equipment C heartbeat (1000 ms)", len(obsB.WithID(hbC)), 3, 0)
	if n := len(obsB.WithID(hbA)) + len(obsB.WithID(statusB)) + len(obsA.WithID(hbC)); n != 0 {
		t.Errorf("%d frames on the wrong interface", n)
	}
	if n := obsA.Count() - len(obsA.WithID(hbA)) - len(obsA.WithID(statusB)); n != 0 {
		t.Errorf("%d unexpected frames on %s (on-demand messages must stay silent)", n, a)
	}
	c := obsB.WithID(hbC)[0].Frame
	if c.FD || !c.Extended || len(c.Data) != 8 {
		t.Errorf("Equipment C heartbeat should be an 8-byte extended classic frame: %+v", c)
	}
}

// AC-22 (SC-9).
func TestAC22_MissingInterfaceRefusesStart(t *testing.T) {
	f := setup(t, 1)
	f.equipment("eq", cyclic("m", 0x101, 20, 1))
	f.scenario("s", "eq", "ghost-bus")
	if missing := f.eng.Missing([]string{"ghost-bus", f.bus.Names[0]}); len(missing) != 1 || missing[0] != "ghost-bus" {
		t.Errorf("binding not flagged: %v", missing)
	}
	_, err := f.eng.Start("s")
	wantStatus(t, err, 409, "ghost-bus")
	if f.eng.RunState().Active {
		t.Error("run must not be active")
	}
}

// AC-13 (RUN-11): nothing is transmitted after a restart.
func TestAC13_SilentAfterRestart(t *testing.T) {
	f := setup(t, 1)
	f.equipment("eq", cyclic("m", 0x101, 20, 1))
	f.scenario("s", "eq", f.bus.Names[0])
	obs := f.bus.Observe(f.bus.Names[0])
	f.start("s")
	time.Sleep(100 * time.Millisecond)
	f.restart()
	testbus.Settle()
	obs.Reset()
	time.Sleep(300 * time.Millisecond)
	if n := obs.Count(); n != 0 {
		t.Fatalf("%d frames transmitted after restart with no run started", n)
	}
	if f.eng.RunState().Active {
		t.Fatal("no run should be active after restart")
	}
	f.start("s")
	time.Sleep(100 * time.Millisecond)
	if obs.Count() == 0 {
		t.Fatal("transmission should begin once an operator starts a run")
	}
}

// AC-25 (IF-12, IF-13): frames follow the adapter, not the kernel name.
func TestAC25_PinnedNamesSurviveKernelRename(t *testing.T) {
	sim := can.NewSim()
	sim.AddWithIdentity("can0", can.Identity{Kind: can.IdentityUSBSerial, Value: "1d50:606f:AAAA#0"})
	sim.AddWithIdentity("can1", can.Identity{Kind: can.IdentityUSBSerial, Value: "1d50:606f:BBBB#0"})
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	eng, err := engine.New(sim, st, testbus.Quiet())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := eng.RenamePin("can0", "bus-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := eng.RenamePin("can1", "bus-b"); err != nil {
		t.Fatal(err)
	}
	e := &store.Equipment{ID: "eq", Name: "Eq", Messages: []store.Message{cyclic("m", 0x101, 20, 1)}}
	st.SaveEquipment(e, "", true)
	sc := &store.Scenario{ID: "s", Name: "S",
		Interfaces: []store.ScenarioInterface{{Name: "bus-a", Bitrate: 500000}},
		Equipment:  []store.ScenarioEquipment{{EquipmentID: "eq", Interface: "bus-a"}}}
	if _, err := st.SaveScenario(sc, "", true); err != nil {
		t.Fatal(err)
	}

	// Observers stay attached to the physical adapters across the rename.
	var onA, onB int
	pa, _ := sim.Open("can0", func(can.Event) { onA++ })
	pb, _ := sim.Open("can1", func(can.Event) { onB++ })
	defer pa.Close()
	defer pb.Close()

	eng.Close()
	sim.SwapNames("can0", "can1") // reboot: detection order changed
	eng, err = engine.New(sim, st, testbus.Quiet())
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()
	if v := iface(t, eng, "bus-a"); v.KernelName != "can1" {
		t.Fatalf("bus-a should now resolve to kernel name can1, got %q", v.KernelName)
	}
	if _, err := eng.Start("s"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	eng.Stop()
	if onA < 5 || onB != 0 {
		t.Fatalf("frames left the wrong adapter: %d on adapter A, %d on adapter B", onA, onB)
	}
}

// AC-26 (IF-14).
func TestAC26_RenamePinUpdatesScenarios(t *testing.T) {
	f := setup(t, 1)
	old := f.bus.Names[0]
	f.equipment("eq", cyclic("m", 0x101, 20, 1))
	f.scenario("s", "eq", old)
	obs := f.bus.Observe(old)
	if _, err := f.eng.RenamePin(old, "engine-bus"); err != nil {
		t.Fatal(err)
	}
	file, _ := f.st.GetScenario("s")
	if file.Scenario.Equipment[0].Interface != "engine-bus" || file.Scenario.Interfaces[0].Name != "engine-bus" {
		t.Fatalf("scenario not updated: %+v", file.Scenario)
	}
	f.start("s")
	time.Sleep(100 * time.Millisecond)
	if obs.Count() < 3 {
		t.Fatal("the scenario should still run on the same adapter")
	}
	if v := iface(t, f.eng, "engine-bus"); v.KernelName != old {
		t.Errorf("kernel name should be unchanged: %+v", v)
	}
	// The pin survives a restart.
	f.restart()
	if v := iface(t, f.eng, "engine-bus"); !v.Present {
		t.Errorf("pinned name lost across restart: %+v", v)
	}
	// Only the pin of an absent adapter can be removed.
	wantStatus(t, f.eng.RemovePin("engine-bus"), 409, "present")
}

// RUN-4: pause and resume of a message and of an equipment.
func TestRUN4_PauseResume(t *testing.T) {
	f := setup(t, 1)
	f.equipment("eq", cyclic("a", 0x101, 20, 1), cyclic("b", 0x102, 20, 2))
	f.scenario("s", "eq", f.bus.Names[0])
	obs := f.bus.Observe(f.bus.Names[0])
	f.start("s")
	count := func() (a, b int) {
		testbus.Settle()
		obs.Reset()
		time.Sleep(200 * time.Millisecond)
		return len(obs.WithID(0x101)), len(obs.WithID(0x102))
	}
	must(t)(f.eng.PauseMessage("eq", "a", true))
	if a, b := count(); a != 0 || b < 8 {
		t.Errorf("message a paused: a=%d b=%d", a, b)
	}
	must(t)(f.eng.PauseEquipment("eq", true))
	if a, b := count(); a != 0 || b != 0 {
		t.Errorf("equipment paused: a=%d b=%d", a, b)
	}
	must(t)(f.eng.PauseEquipment("eq", false))
	if a, b := count(); a < 8 || b < 8 {
		t.Errorf("equipment resumed: a=%d b=%d", a, b)
	}
}

// RUN-10: one run at a time.
func TestRUN10_SecondStartRefused(t *testing.T) {
	f := setup(t, 1)
	f.equipment("eq", cyclic("m", 0x101, 20, 1))
	f.scenario("s", "eq", f.bus.Names[0])
	f.start("s")
	_, err := f.eng.Start("s")
	wantStatus(t, err, 409, "already active")
}

// NF-6: one failing message is reported and does not stop the others.
func TestNF6_TransmitFailureIsIsolated(t *testing.T) {
	f := setup(t, 1)
	if f.bus.Sim == nil {
		t.Skip("needs the simulator's fault injection")
	}
	name := f.bus.Names[0]
	f.equipment("eq", cyclic("bad", 0x1F0, 20, 1), cyclic("good", 0x101, 20, 1))
	f.scenario("s", "eq", name)
	f.bus.Sim.FailID(0x1F0, errors.New("injected transmit failure"))
	obs := f.bus.Observe(name)
	f.start("s")
	time.Sleep(300 * time.Millisecond)
	if n := len(obs.WithID(0x101)); n < 10 {
		t.Errorf("the healthy message should keep running, saw %d frames", n)
	}
	if n := len(obs.WithID(0x1F0)); n != 0 {
		t.Errorf("%d frames of the failing message reached the bus", n)
	}
	var failing, healthy string
	for _, m := range f.eng.RunState().Equipment[0].Messages {
		if m.ID == "bad" {
			failing = m.Error
		} else {
			healthy = m.Error
		}
	}
	if failing == "" || healthy != "" {
		t.Errorf("failure not reported per message: bad=%q good=%q", failing, healthy)
	}
}

// IF-6: the scenario's bus settings are applied at start, interface brought up.
func TestIF6_SettingsAppliedAtStart(t *testing.T) {
	f := setup(t, 1)
	name := f.bus.Names[0]
	if _, err := f.eng.SetInterface(name, "down"); err != nil {
		t.Fatal(err)
	}
	f.equipment("eq", cyclic("m", 0x101, 20, 1))
	sc := &store.Scenario{ID: "s", Name: "S",
		Interfaces: []store.ScenarioInterface{{Name: name, Bitrate: 250000}},
		Equipment:  []store.ScenarioEquipment{{EquipmentID: "eq", Interface: name}}}
	if _, err := f.st.SaveScenario(sc, "", true); err != nil {
		t.Fatal(err)
	}
	obs := f.bus.Observe(name)
	f.start("s")
	time.Sleep(100 * time.Millisecond)
	v := iface(t, f.eng, name)
	if v.State != "up" {
		t.Errorf("interface should be up: %+v", v)
	}
	if v.Configurable && v.Bitrate != 250000 {
		t.Errorf("bitrate not applied: %d", v.Bitrate)
	}
	if obs.Count() < 3 {
		t.Error("no traffic after start")
	}
}
