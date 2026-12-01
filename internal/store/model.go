// Package store reads, writes and validates equipment and scenario
// definitions as YAML files. It holds no run state.
package store

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

// Hex is an integer written as hexadecimal in YAML files and as a plain
// number in JSON.
type Hex int

func (h Hex) MarshalYAML() (any, error) {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: fmt.Sprintf("0x%02X", int(h))}, nil
}

const (
	ModeCyclic   = "cyclic"
	ModeOnDemand = "on_demand"
	ModeDisabled = "disabled"
)

type Option struct {
	Name  string `yaml:"name" json:"name"`
	Value Hex    `yaml:"value" json:"value"`
}

// Byte is one payload byte: fixed, or an option byte when Options is set.
type Byte struct {
	Value   Hex      `yaml:"value" json:"value"`
	Label   string   `yaml:"label,omitempty" json:"label,omitempty"`
	Options []Option `yaml:"options,omitempty" json:"options,omitempty"`
}

// MarshalYAML keeps fixed bytes and options on one line each, as in the
// spec's example file, so long payloads stay readable.
func (b Byte) MarshalYAML() (any, error) {
	type plain Byte
	var n yaml.Node
	if err := n.Encode(plain(b)); err != nil {
		return nil, err
	}
	if len(b.Options) == 0 {
		n.Style = yaml.FlowStyle
		return &n, nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == "options" {
			for _, opt := range n.Content[i+1].Content {
				opt.Style = yaml.FlowStyle
			}
		}
	}
	return &n, nil
}

func (b Byte) IsOption() bool { return len(b.Options) > 0 }

type Message struct {
	ID                string `yaml:"id" json:"id"`
	Name              string `yaml:"name" json:"name"`
	BaseID            Hex    `yaml:"base_id" json:"base_id"`
	Extended          bool   `yaml:"extended" json:"extended"`
	UsesNodeID        bool   `yaml:"uses_node_id" json:"uses_node_id"`
	Length            int    `yaml:"length" json:"length"`
	DefaultMode       string `yaml:"default_mode" json:"default_mode"`
	DefaultIntervalMs int    `yaml:"default_interval_ms,omitempty" json:"default_interval_ms,omitempty"`
	Payload           []Byte `yaml:"payload" json:"payload"`

	// Accepted in files written by earlier versions, ignored, and dropped on
	// the next save. Candy sends classic CAN frames only.
	LegacyFD  *bool `yaml:"fd,omitempty" json:"-"`
	LegacyBRS *bool `yaml:"brs,omitempty" json:"-"`
}

type Equipment struct {
	ID          string    `yaml:"id" json:"id"`
	Name        string    `yaml:"name" json:"name"`
	Protocol    string    `yaml:"protocol,omitempty" json:"protocol"` // free text, e.g. CANopen
	NodeID      *Hex      `yaml:"node_id,omitempty" json:"node_id"`
	NodeIDShift int       `yaml:"node_id_shift" json:"node_id_shift"`
	NodeIDWidth int       `yaml:"node_id_width" json:"node_id_width"`
	Messages    []Message `yaml:"messages" json:"messages"`
}

// Message returns the message with the given id, or nil.
func (e *Equipment) Message(id string) *Message {
	for i := range e.Messages {
		if e.Messages[i].ID == id {
			return &e.Messages[i]
		}
	}
	return nil
}

// ResolveID returns the identifier a message is transmitted with: the base
// identifier, with the equipment's node ID inserted when the message uses it.
func ResolveID(e *Equipment, m *Message) uint32 {
	id := uint32(m.BaseID)
	if m.UsesNodeID && e.NodeID != nil {
		id |= uint32(*e.NodeID) << uint(e.NodeIDShift)
	}
	return id
}

type ScenarioInterface struct {
	Name    string `yaml:"name" json:"name"`
	Bitrate int    `yaml:"bitrate" json:"bitrate"`

	// Accepted from earlier versions, ignored, dropped on the next save.
	LegacyFD          *bool `yaml:"fd,omitempty" json:"-"`
	LegacyDataBitrate *int  `yaml:"data_bitrate,omitempty" json:"-"`
}

type ScenarioMessage struct {
	Mode       string      `yaml:"mode,omitempty" json:"mode,omitempty"`
	IntervalMs int         `yaml:"interval_ms,omitempty" json:"interval_ms,omitempty"`
	Overrides  map[int]Hex `yaml:"overrides,omitempty" json:"overrides,omitempty"`
}

type ScenarioEquipment struct {
	EquipmentID string                     `yaml:"equipment_id" json:"equipment_id"`
	Interface   string                     `yaml:"interface" json:"interface"`
	Messages    map[string]ScenarioMessage `yaml:"messages,omitempty" json:"messages,omitempty"`
}

type Scenario struct {
	ID         string              `yaml:"id" json:"id"`
	Name       string              `yaml:"name" json:"name"`
	Interfaces []ScenarioInterface `yaml:"interfaces" json:"interfaces"`
	Equipment  []ScenarioEquipment `yaml:"equipment" json:"equipment"`
}

// Interface returns the scenario's settings for a pinned name, or nil.
func (s *Scenario) Interface(name string) *ScenarioInterface {
	for i := range s.Interfaces {
		if s.Interfaces[i].Name == name {
			return &s.Interfaces[i]
		}
	}
	return nil
}

// EffectiveMode returns how a message behaves in a scenario entry.
func EffectiveMode(m *Message, sm ScenarioMessage) string {
	if sm.Mode != "" {
		return sm.Mode
	}
	return m.DefaultMode
}

// EffectiveInterval returns a message's cyclic interval in a scenario entry.
func EffectiveInterval(m *Message, sm ScenarioMessage) int {
	if sm.IntervalMs != 0 {
		return sm.IntervalMs
	}
	return m.DefaultIntervalMs
}

// Pin maps a physical adapter's identity to its pinned name (section 4.8).
type Pin struct {
	Name     string `yaml:"name" json:"name"`
	Kind     string `yaml:"kind" json:"kind"`
	Identity string `yaml:"identity" json:"identity"`
}

type pinFile struct {
	Interfaces []Pin `yaml:"interfaces"`
}
