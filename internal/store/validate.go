package store

import (
	"fmt"
	"regexp"
	"sort"

	"github.com/selvedge/candy/internal/can"
)

// FieldError is a validation failure that names the failing field (EQ-7).
type FieldError struct {
	Field   string
	Message string
}

func (e *FieldError) Error() string {
	if e.Field == "" {
		return e.Message
	}
	return e.Field + ": " + e.Message
}

func fieldErr(field, format string, args ...any) *FieldError {
	return &FieldError{Field: field, Message: fmt.Sprintf(format, args...)}
}

var slugRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// ValidSlug reports whether s can be used as an id and file name.
func ValidSlug(s string) bool { return slugRE.MatchString(s) }

const slugHelp = "must be lowercase letters, digits, hyphens or underscores"

// Normalize fills defaults that may be omitted in files.
func (e *Equipment) Normalize() {
	if e.NodeIDWidth == 0 {
		e.NodeIDWidth = 8
	}
	if e.Messages == nil {
		e.Messages = []Message{}
	}
	for i := range e.Messages {
		m := &e.Messages[i]
		if m.Payload == nil {
			m.Payload = []Byte{}
		}
		m.LegacyFD, m.LegacyBRS = nil, nil
	}
}

// ValidateEquipment checks an equipment against section 4 of the spec. It
// returns nil or a *FieldError.
func ValidateEquipment(e *Equipment) error {
	if !ValidSlug(e.ID) {
		return fieldErr("id", slugHelp)
	}
	if e.Name == "" {
		return fieldErr("name", "must not be empty")
	}
	if e.NodeIDWidth < 1 || e.NodeIDWidth > 29 {
		return fieldErr("node_id_width", "must be between 1 and 29")
	}
	if e.NodeIDShift < 0 || e.NodeIDShift > 28 {
		return fieldErr("node_id_shift", "must be between 0 and 28")
	}
	if e.NodeID != nil {
		if *e.NodeID < 0 || int(*e.NodeID) >= 1<<uint(e.NodeIDWidth) {
			return fieldErr("node_id", "0x%X does not fit in %d bits (node_id_width)", int(*e.NodeID), e.NodeIDWidth)
		}
	}
	seen := map[string]bool{}
	for i := range e.Messages {
		m := &e.Messages[i]
		f := func(name string) string { return fmt.Sprintf("messages[%d].%s", i, name) }
		if !ValidSlug(m.ID) {
			return fieldErr(f("id"), slugHelp)
		}
		if seen[m.ID] {
			return fieldErr(f("id"), "duplicate message id %q", m.ID)
		}
		seen[m.ID] = true
		if m.Name == "" {
			return fieldErr(f("name"), "must not be empty")
		}
		if m.Length < 0 || m.Length > 8 {
			return fieldErr(f("length"), "%d is not between 0 and 8, the range of a CAN frame", m.Length)
		}
		max := Hex(can.MaxID(m.Extended))
		bits := 11
		if m.Extended {
			bits = 29
		}
		if m.BaseID < 0 || m.BaseID > max {
			return fieldErr(f("base_id"), "0x%X does not fit in %d bits", int(m.BaseID), bits)
		}
		if m.UsesNodeID {
			if e.NodeID == nil {
				return fieldErr(f("uses_node_id"), "the equipment has no node_id")
			}
			mask := Hex((1<<uint(e.NodeIDWidth) - 1) << uint(e.NodeIDShift))
			if m.BaseID&mask != 0 {
				return fieldErr(f("base_id"), "node ID bits (mask 0x%X) must be zero when uses_node_id is true", int(mask))
			}
			if resolved := ResolveID(e, m); resolved > uint32(max) {
				return fieldErr(f("base_id"), "identifier 0x%X with the node ID applied does not fit in %d bits", resolved, bits)
			}
		}
		switch m.DefaultMode {
		case ModeCyclic:
			if m.DefaultIntervalMs < 10 {
				return fieldErr(f("default_interval_ms"), "is required for a cyclic message and must be at least 10")
			}
		case ModeOnDemand:
			if m.DefaultIntervalMs != 0 && m.DefaultIntervalMs < 10 {
				return fieldErr(f("default_interval_ms"), "must be at least 10")
			}
		default:
			return fieldErr(f("default_mode"), "must be cyclic or on_demand")
		}
		if len(m.Payload) != m.Length {
			return fieldErr(f("payload"), "has %d bytes but length is %d", len(m.Payload), m.Length)
		}
		for j, b := range m.Payload {
			bf := func(name string) string { return fmt.Sprintf("messages[%d].payload[%d].%s", i, j, name) }
			if b.Value < 0 || b.Value > 255 {
				return fieldErr(bf("value"), "must be between 0x00 and 0xFF")
			}
			if !b.IsOption() {
				continue
			}
			found := false
			names := map[string]bool{}
			for k, o := range b.Options {
				of := fmt.Sprintf("messages[%d].payload[%d].options[%d]", i, j, k)
				if o.Name == "" {
					return fieldErr(of+".name", "must not be empty")
				}
				if names[o.Name] {
					return fieldErr(of+".name", "duplicate option name %q", o.Name)
				}
				names[o.Name] = true
				if o.Value < 0 || o.Value > 255 {
					return fieldErr(of+".value", "must be between 0x00 and 0xFF")
				}
				if o.Value == b.Value {
					found = true
				}
			}
			if !found {
				return fieldErr(bf("value"), "default 0x%02X is not one of the listed options", int(b.Value))
			}
		}
	}
	return nil
}

// Normalize fills in empty collections.
func (s *Scenario) Normalize() {
	if s.Interfaces == nil {
		s.Interfaces = []ScenarioInterface{}
	}
	if s.Equipment == nil {
		s.Equipment = []ScenarioEquipment{}
	}
	for i := range s.Interfaces {
		s.Interfaces[i].LegacyFD, s.Interfaces[i].LegacyDataBitrate = nil, nil
	}
}

// ValidateScenario checks a scenario on its own, without the library.
func ValidateScenario(s *Scenario) error {
	if !ValidSlug(s.ID) {
		return fieldErr("id", slugHelp)
	}
	if s.Name == "" {
		return fieldErr("name", "must not be empty")
	}
	ifaces := map[string]bool{}
	for i, in := range s.Interfaces {
		f := func(name string) string { return fmt.Sprintf("interfaces[%d].%s", i, name) }
		if in.Name == "" {
			return fieldErr(f("name"), "must not be empty")
		}
		if ifaces[in.Name] {
			return fieldErr(f("name"), "interface %q is listed twice", in.Name)
		}
		ifaces[in.Name] = true
		if in.Bitrate <= 0 {
			return fieldErr(f("bitrate"), "must be positive")
		}
	}
	seen := map[string]bool{}
	for i, se := range s.Equipment {
		f := func(name string) string { return fmt.Sprintf("equipment[%d].%s", i, name) }
		if se.EquipmentID == "" {
			return fieldErr(f("equipment_id"), "must not be empty")
		}
		if seen[se.EquipmentID] {
			return fieldErr(f("equipment_id"), "equipment %q appears more than once", se.EquipmentID)
		}
		seen[se.EquipmentID] = true
		if !ifaces[se.Interface] {
			return fieldErr(f("interface"), "%q is not one of the scenario's interfaces", se.Interface)
		}
		for key, sm := range se.Messages {
			mf := func(name string) string { return fmt.Sprintf("equipment[%d].messages.%s.%s", i, key, name) }
			switch sm.Mode {
			case "", ModeCyclic, ModeOnDemand, ModeDisabled:
			default:
				return fieldErr(mf("mode"), "must be cyclic, on_demand or disabled")
			}
			if sm.IntervalMs != 0 && sm.IntervalMs < 10 {
				return fieldErr(mf("interval_ms"), "must be at least 10")
			}
		}
	}
	return nil
}

// Issue is a problem found when a scenario is checked against the library.
type Issue struct {
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
}

// CheckScenario validates a scenario against the equipment library. Errors
// prevent a start; warnings do not. lib maps equipment id to its definition;
// invalid maps the ids of equipment files that failed to load to the reason.
func CheckScenario(s *Scenario, lib map[string]*Equipment, invalid map[string]string) (errs []Issue, warnings []string) {
	if err := ValidateScenario(s); err != nil {
		fe := err.(*FieldError)
		return []Issue{{Field: fe.Field, Message: fe.Message}}, nil
	}
	type cyclicKey struct {
		iface    string
		id       uint32
		extended bool
	}
	cyclic := map[cyclicKey][]string{}
	for i, se := range s.Equipment {
		eq := lib[se.EquipmentID]
		if eq == nil {
			msg := fmt.Sprintf("equipment %q is not in the library", se.EquipmentID)
			if why, bad := invalid[se.EquipmentID]; bad {
				msg = fmt.Sprintf("equipment %q is invalid: %s", se.EquipmentID, why)
			}
			errs = append(errs, Issue{Field: fmt.Sprintf("equipment[%d].equipment_id", i), Message: msg})
			continue
		}
		keys := make([]string, 0, len(se.Messages))
		for key := range se.Messages {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if eq.Message(key) == nil {
				errs = append(errs, Issue{
					Field:   fmt.Sprintf("equipment[%d].messages.%s", i, key),
					Message: fmt.Sprintf("equipment %q has no message %q", se.EquipmentID, key),
				})
			}
		}
		for j := range eq.Messages {
			m := &eq.Messages[j]
			sm := se.Messages[m.ID]
			mf := func(name string) string { return fmt.Sprintf("equipment[%d].messages.%s.%s", i, m.ID, name) }
			mode := EffectiveMode(m, sm)
			idxs := make([]int, 0, len(sm.Overrides))
			for idx := range sm.Overrides {
				idxs = append(idxs, idx)
			}
			sort.Ints(idxs)
			for _, idx := range idxs {
				val := sm.Overrides[idx]
				of := fmt.Sprintf("equipment[%d].messages.%s.overrides.%d", i, m.ID, idx)
				if idx < 0 || idx >= len(m.Payload) || !m.Payload[idx].IsOption() {
					errs = append(errs, Issue{Field: of, Message: fmt.Sprintf("byte %d of %s/%s is not an option byte", idx, eq.ID, m.ID)})
					continue
				}
				ok := false
				for _, o := range m.Payload[idx].Options {
					if o.Value == val {
						ok = true
					}
				}
				if !ok {
					errs = append(errs, Issue{Field: of, Message: fmt.Sprintf("0x%02X is not one of the options of byte %d of %s/%s", int(val), idx, eq.ID, m.ID)})
				}
			}
			if mode == ModeDisabled {
				continue
			}
			if mode == ModeCyclic {
				if EffectiveInterval(m, sm) < 10 {
					errs = append(errs, Issue{Field: mf("interval_ms"), Message: fmt.Sprintf("cyclic message %s/%s needs an interval of at least 10 ms", eq.ID, m.ID)})
				}
				k := cyclicKey{se.Interface, ResolveID(eq, m), m.Extended}
				cyclic[k] = append(cyclic[k], eq.ID+"/"+m.ID)
			}
		}
	}
	for k, who := range cyclic {
		if len(who) > 1 {
			sort.Strings(who)
			warnings = append(warnings, fmt.Sprintf("cyclic messages %v all resolve to identifier %s on %s", who, FormatID(k.id, k.extended), k.iface))
		}
	}
	sort.Strings(warnings)
	return errs, warnings
}

// FormatID renders an identifier as three hex digits (standard) or eight
// (extended).
func FormatID(id uint32, extended bool) string {
	if extended {
		return fmt.Sprintf("0x%08X", id)
	}
	return fmt.Sprintf("0x%03X", id)
}
