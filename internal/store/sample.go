package store

// Bundled sample data, spec section 4.7. Every identifier and payload here is
// invented. Written once, into an empty data directory, and never again.

func hexp(v int) *Hex { h := Hex(v); return &h }

func fixed(n int, first ...int) []Byte {
	out := make([]Byte, n)
	for i, v := range first {
		out[i].Value = Hex(v)
	}
	return out
}

func sampleEquipment() []*Equipment {
	heartbeatA := fixed(8)
	heartbeatA[0] = Byte{Value: 0x01, Label: "State", Options: []Option{
		{Name: "Idle", Value: 0x01}, {Name: "Running", Value: 0x02}, {Name: "Fault", Value: 0xFF},
	}}
	return []*Equipment{
		{
			ID: "test-equipment-a", Name: "Test Equipment A", Protocol: "CAN Custom", NodeID: hexp(0x0A), NodeIDWidth: 8,
			Messages: []Message{
				{ID: "heartbeat", Name: "Heartbeat", BaseID: 0x18FF0100, Extended: true, UsesNodeID: true,
					Length: 8, DefaultMode: ModeCyclic, DefaultIntervalMs: 100, Payload: heartbeatA},
				{ID: "command", Name: "Command", BaseID: 0x18EF0200, Extended: true, UsesNodeID: true,
					Length: 8, DefaultMode: ModeOnDemand, Payload: fixed(8, 0xC0, 0x01)},
			},
		},
		{
			ID: "test-equipment-b", Name: "Test Equipment B", Protocol: "CAN Custom", NodeIDWidth: 8,
			Messages: []Message{
				{ID: "status", Name: "Status", BaseID: 0x321, Length: 8, DefaultMode: ModeCyclic,
					DefaultIntervalMs: 50, Payload: fixed(8, 0x11, 0x22, 0x33, 0x44)},
			},
		},
		{
			ID: "test-equipment-c", Name: "Test Equipment C", Protocol: "CANopen", NodeID: hexp(0x0C), NodeIDWidth: 8,
			Messages: []Message{
				{ID: "heartbeat", Name: "Heartbeat", BaseID: 0x18FF0300, Extended: true, UsesNodeID: true,
					Length: 8, DefaultMode: ModeCyclic, DefaultIntervalMs: 1000,
					Payload: fixed(8, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08)},
				{ID: "reset", Name: "Reset", BaseID: 0x700, UsesNodeID: true, Length: 2,
					DefaultMode: ModeOnDemand, Payload: fixed(2, 0xDE, 0xAD)},
			},
		},
	}
}

func sampleScenario() *Scenario {
	return &Scenario{
		ID: "scenario-a", Name: "Scenario A",
		Interfaces: []ScenarioInterface{
			{Name: "can0", Bitrate: 500000},
			{Name: "can1", Bitrate: 500000},
		},
		Equipment: []ScenarioEquipment{
			{EquipmentID: "test-equipment-a", Interface: "can0"},
			{EquipmentID: "test-equipment-b", Interface: "can0"},
			{EquipmentID: "test-equipment-c", Interface: "can1"},
		},
	}
}

func (s *Store) seed() error {
	for _, e := range sampleEquipment() {
		if _, err := s.SaveEquipment(e, "", true); err != nil {
			return err
		}
	}
	_, err := s.SaveScenario(sampleScenario(), "", true)
	return err
}
