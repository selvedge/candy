package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The example file from spec section 4.5, verbatim.
const specExample = `id: pump-controller
name: Pump Controller
node_id: 0x21
node_id_shift: 0
messages:
  - id: heartbeat
    name: Heartbeat
    base_id: 0x18FF0000
    extended: true
    uses_node_id: true
    length: 8
    default_mode: cyclic
    default_interval_ms: 100
    payload:
      - value: 0x01
        label: State
        options:
          - {name: Idle, value: 0x01}
          - {name: Running, value: 0x02}
          - {name: Fault, value: 0xFF}
      - {value: 0x00}
      - {value: 0x00}
      - {value: 0x00}
      - {value: 0x00}
      - {value: 0x00}
      - {value: 0x00}
      - {value: 0x00}
`

func classic(id string, length int) Message {
	return Message{ID: id, Name: id, BaseID: 0x100, Length: length, DefaultMode: ModeOnDemand, Payload: make([]Byte, length)}
}

func equip(msgs ...Message) *Equipment {
	return &Equipment{ID: "eq", Name: "Eq", NodeIDWidth: 8, Messages: msgs}
}

func wantField(t *testing.T, err error, field string) {
	t.Helper()
	var fe *FieldError
	if !errors.As(err, &fe) {
		t.Fatalf("want a FieldError naming %q, got %v", field, err)
	}
	if fe.Field != field {
		t.Fatalf("want field %q, got %q (%s)", field, fe.Field, fe.Message)
	}
}

func TestSpecExampleLoadsAndResolves(t *testing.T) {
	e, err := parseEquipment("pump-controller", []byte(specExample))
	if err != nil {
		t.Fatal(err)
	}
	if e.NodeIDWidth != 8 {
		t.Errorf("node_id_width default: got %d, want 8", e.NodeIDWidth)
	}
	// AC-7: node ID 0x21 into base 0x18FF0000.
	if got := ResolveID(e, &e.Messages[0]); got != 0x18FF0021 {
		t.Errorf("resolved id: got 0x%X, want 0x18FF0021", got)
	}
	b, err := encode(e)
	if err != nil {
		t.Fatal(err)
	}
	out := string(b)
	for _, want := range []string{"base_id: 0x18FF0000", "node_id: 0x21", "{value: 0x00}", "{name: Fault, value: 0xFF}"} {
		if !strings.Contains(out, want) {
			t.Errorf("written file lacks %q:\n%s", want, out)
		}
	}
	if _, err := parseEquipment("pump-controller", b); err != nil {
		t.Errorf("written file does not load again: %v", err)
	}
}

func TestStrictSchema(t *testing.T) {
	_, err := parseEquipment("pump-controller", []byte(strings.Replace(specExample, "name: Pump Controller", "name: Pump Controller\ncolour: red", 1)))
	if err == nil || !strings.Contains(err.Error(), "colour") {
		t.Fatalf("unknown field should be rejected and named, got %v", err)
	}
}

// AC-14 and the rules of section 4.6.
func TestEquipmentValidation(t *testing.T) {
	t.Run("AC-14 classic length 12 names the length field", func(t *testing.T) {
		wantField(t, ValidateEquipment(equip(classic("m", 12))), "messages[0].length")
	})
	t.Run("length 9 is rejected", func(t *testing.T) {
		wantField(t, ValidateEquipment(equip(classic("m", 9))), "messages[0].length")
	})
	t.Run("length 0 and 8 are valid", func(t *testing.T) {
		if err := ValidateEquipment(equip(classic("a", 0), classic("b", 8))); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("standard id over 11 bits", func(t *testing.T) {
		m := classic("m", 1)
		m.BaseID = 0x800
		wantField(t, ValidateEquipment(equip(m)), "messages[0].base_id")
	})
	t.Run("id with node id applied over 11 bits", func(t *testing.T) {
		m := classic("m", 1)
		m.BaseID = 0x700
		m.UsesNodeID = true
		e := equip(m)
		e.NodeID, e.NodeIDShift = hexp(0x0F), 8
		wantField(t, ValidateEquipment(e), "messages[0].base_id")
	})
	t.Run("extended id over 29 bits", func(t *testing.T) {
		m := classic("m", 1)
		m.Extended, m.BaseID = true, 0x20000000
		wantField(t, ValidateEquipment(equip(m)), "messages[0].base_id")
	})
	t.Run("node id wider than node_id_width", func(t *testing.T) {
		e := equip()
		e.NodeID, e.NodeIDWidth = hexp(0x10), 4
		wantField(t, ValidateEquipment(e), "node_id")
	})
	t.Run("uses_node_id without a node id", func(t *testing.T) {
		m := classic("m", 1)
		m.UsesNodeID = true
		wantField(t, ValidateEquipment(equip(m)), "messages[0].uses_node_id")
	})
	t.Run("cyclic needs an interval of at least 10", func(t *testing.T) {
		m := classic("m", 1)
		m.DefaultMode, m.DefaultIntervalMs = ModeCyclic, 5
		wantField(t, ValidateEquipment(equip(m)), "messages[0].default_interval_ms")
	})
	t.Run("payload count must equal length", func(t *testing.T) {
		m := classic("m", 4)
		m.Payload = m.Payload[:3]
		wantField(t, ValidateEquipment(equip(m)), "messages[0].payload")
	})
	t.Run("option default must be a listed value", func(t *testing.T) {
		m := classic("m", 1)
		m.Payload[0] = Byte{Value: 3, Options: []Option{{"A", 1}, {"B", 2}}}
		wantField(t, ValidateEquipment(equip(m)), "messages[0].payload[0].value")
	})
	t.Run("byte over 255", func(t *testing.T) {
		m := classic("m", 2)
		m.Payload[1].Value = 256
		wantField(t, ValidateEquipment(equip(m)), "messages[0].payload[1].value")
	})
	t.Run("duplicate message id", func(t *testing.T) {
		wantField(t, ValidateEquipment(equip(classic("m", 1), classic("m", 1))), "messages[1].id")
	})
}

func TestScenarioChecks(t *testing.T) {
	plain := classic("plain", 8)
	opt := classic("opt", 1)
	opt.BaseID = 0x101
	opt.Payload[0] = Byte{Value: 1, Options: []Option{{"Idle", 1}, {"Running", 2}}}
	cyc := classic("cyc", 1)
	cyc.BaseID = 0x102
	cyc.DefaultMode, cyc.DefaultIntervalMs = ModeCyclic, 100
	e1 := equip(plain, opt, cyc)
	e2 := equip(cyc)
	e2.ID = "eq2"
	lib := map[string]*Equipment{"eq": e1, "eq2": e2}
	base := func() *Scenario {
		return &Scenario{ID: "s", Name: "S",
			Interfaces: []ScenarioInterface{{Name: "can0", Bitrate: 500000}},
			Equipment:  []ScenarioEquipment{{EquipmentID: "eq", Interface: "can0"}}}
	}
	first := func(t *testing.T, s *Scenario) Issue {
		t.Helper()
		errs, _ := CheckScenario(s, lib, nil)
		if len(errs) == 0 {
			t.Fatal("expected the scenario to be rejected")
		}
		return errs[0]
	}
	t.Run("valid", func(t *testing.T) {
		if errs, warns := CheckScenario(base(), lib, nil); len(errs)+len(warns) != 0 {
			t.Fatalf("unexpected %v %v", errs, warns)
		}
	})
	t.Run("missing equipment names the key", func(t *testing.T) {
		s := base()
		s.Equipment[0].EquipmentID = "ghost"
		if is := first(t, s); is.Field != "equipment[0].equipment_id" || !strings.Contains(is.Message, `"ghost"`) {
			t.Fatalf("got %+v", is)
		}
	})
	t.Run("missing message names the key", func(t *testing.T) {
		s := base()
		s.Equipment[0].Messages = map[string]ScenarioMessage{"nope": {Mode: ModeDisabled}}
		if is := first(t, s); is.Field != "equipment[0].messages.nope" {
			t.Fatalf("got %+v", is)
		}
	})
	t.Run("override must be one of the options", func(t *testing.T) {
		s := base()
		s.Equipment[0].Messages = map[string]ScenarioMessage{"opt": {Overrides: map[int]Hex{0: 7}}}
		if is := first(t, s); is.Field != "equipment[0].messages.opt.overrides.0" {
			t.Fatalf("got %+v", is)
		}
	})
	t.Run("interface not in the scenario", func(t *testing.T) {
		s := base()
		s.Equipment[0].Interface = "can9"
		if is := first(t, s); is.Field != "equipment[0].interface" {
			t.Fatalf("got %+v", is)
		}
	})
	t.Run("duplicate cyclic identifier warns, does not fail", func(t *testing.T) {
		s := base()
		s.Equipment = append(s.Equipment, ScenarioEquipment{EquipmentID: "eq2", Interface: "can0"})
		errs, warns := CheckScenario(s, lib, nil)
		if len(errs) != 0 || len(warns) != 1 || !strings.Contains(warns[0], "0x102") {
			t.Fatalf("errs %v warns %v", errs, warns)
		}
	})
}

// SC-8 and AC-21: samples are written once, into an empty directory only.
func TestSampleDataSeededOnce(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	files, _ := s.ListEquipment()
	if len(files) != 3 {
		t.Fatalf("want 3 sample equipment, got %d", len(files))
	}
	for _, f := range files {
		if f.Err != nil {
			t.Errorf("sample %s is invalid: %v", f.ID, f.Err)
		}
	}
	lib, bad, _ := s.Library()
	sc, err := s.GetScenario("scenario-a")
	if err != nil || sc.Err != nil {
		t.Fatalf("sample scenario: %v %v", err, sc.Err)
	}
	if errs, warns := CheckScenario(sc.Scenario, lib, bad); len(errs)+len(warns) != 0 {
		t.Fatalf("sample scenario has issues: %v %v", errs, warns)
	}

	// Edit one sample, delete another, restart.
	edited := filepath.Join(dir, "equipment", "test-equipment-b.yaml")
	b, _ := os.ReadFile(edited)
	b = []byte(strings.Replace(string(b), "name: Test Equipment B", "name: Edited By Hand", 1))
	if err := os.WriteFile(edited, b, 0o644); err != nil {
		t.Fatal(err)
	}
	deleted := filepath.Join(dir, "equipment", "test-equipment-c.yaml")
	os.Remove(deleted)

	s2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	f, err := s2.GetEquipment("test-equipment-b")
	if err != nil || f.Equipment == nil || f.Equipment.Name != "Edited By Hand" {
		t.Fatalf("the hand edit was not kept: %+v %v", f, err)
	}
	if _, err := os.Stat(deleted); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the deleted sample was recreated")
	}
}

// MU-4: the second save of a stale version is refused.
func TestStaleSaveRefused(t *testing.T) {
	s, _ := Open(t.TempDir())
	f, _ := s.GetEquipment("test-equipment-b")
	first := *f.Equipment
	first.Name = "First"
	if _, err := s.SaveEquipment(&first, f.Version, false); err != nil {
		t.Fatal(err)
	}
	second := *f.Equipment
	second.Name = "Second"
	if _, err := s.SaveEquipment(&second, f.Version, false); !errors.Is(err, ErrStale) {
		t.Fatalf("want ErrStale, got %v", err)
	}
	if got, _ := s.GetEquipment("test-equipment-b"); got.Equipment.Name != "First" {
		t.Fatalf("stale save overwrote the file: %q", got.Equipment.Name)
	}
}

// Files written before CAN FD was dropped still load; the FD keys are ignored
// and disappear on the next save.
func TestLegacyFDKeysIgnored(t *testing.T) {
	legacy := strings.Replace(specExample, "    length: 8", "    fd: true\n    brs: true\n    length: 8", 1)
	e, err := parseEquipment("pump-controller", []byte(legacy))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := encode(e)
	if strings.Contains(string(b), "fd:") || strings.Contains(string(b), "brs:") {
		t.Fatalf("legacy keys written back:\n%s", b)
	}
	sc, err := parseScenario("s", []byte("id: s\nname: S\ninterfaces:\n  - {name: can0, bitrate: 500000, fd: true, data_bitrate: 2000000}\nequipment: []\n"))
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := encode(sc); strings.Contains(string(b), "fd") {
		t.Fatalf("legacy interface keys written back:\n%s", b)
	}
}

func TestProtocolRoundTrip(t *testing.T) {
	e, err := parseEquipment("pump-controller", []byte(strings.Replace(specExample, "name: Pump Controller", "name: Pump Controller\nprotocol: CANopen", 1)))
	if err != nil || e.Protocol != "CANopen" {
		t.Fatalf("protocol not loaded: %v %q", err, e.Protocol)
	}
	b, _ := encode(e)
	if !strings.Contains(string(b), "protocol: CANopen") {
		t.Fatalf("protocol not written:\n%s", b)
	}
}
