// Package can is Candy's CAN layer. It enumerates interfaces, reports their
// state, sends and receives frames and runs cyclic transmissions. It knows
// nothing about equipment or scenarios.
package can

import (
	"fmt"
	"strings"
	"time"
)

// Frame is one classic CAN or CAN FD data frame.
type Frame struct {
	ID       uint32
	Extended bool
	FD       bool
	BRS      bool
	Data     []byte
}

// Event is something read from an interface: a data frame, or an error frame
// (Err non-empty, Frame zero).
type Event struct {
	Time  time.Time
	Frame Frame
	Err   string
}

// State is the operational state of an interface.
type State string

const (
	StateUp           State = "up"
	StateDown         State = "down"
	StateErrorWarning State = "error-warning"
	StateErrorPassive State = "error-passive"
	StateBusOff       State = "bus-off"
)

// Identity kinds, see spec section 4.8.
const (
	IdentityUSBSerial  = "usb-serial"
	IdentityUSBPort    = "usb-port"
	IdentityDevicePath = "device-path"
	IdentityVcan       = "vcan"
	IdentitySim        = "sim"
)

// Identity is what a physical adapter is recognised by across replugs.
type Identity struct {
	Kind  string `yaml:"kind" json:"kind"`
	Value string `yaml:"value" json:"value"`
}

// Info describes one interface as the kernel currently sees it.
type Info struct {
	Name         string // kernel name
	Index        int    // kernel ifindex; changes when a device is re-created
	Identity     Identity
	AdapterType  string
	State        State
	Bitrate      int
	FD           bool
	DataBitrate  int
	Configurable bool // false when bit timing cannot be set (vcan)
	TxErrors     int
	RxErrors     int
}

// Config is the bus configuration applied to an interface.
type Config struct {
	Bitrate     int
	FD          bool
	DataBitrate int
}

// Port is an open interface. Send transmits one frame. A Port's own frames
// are not echoed to its receive callback.
type Port interface {
	Send(Frame) error
	Close() error
}

// Driver gives access to the host's CAN interfaces.
type Driver interface {
	// List returns every CAN interface currently present.
	List() ([]Info, error)
	// Open binds to an interface. rx is called from a reader goroutine for
	// every received frame and error frame, until the Port is closed.
	Open(name string, rx func(Event)) (Port, error)
	// Configure takes the interface down and applies cfg. The caller brings
	// it back up.
	Configure(name string, cfg Config) error
	// SetUp brings the interface up or down.
	SetUp(name string, up bool) error
}

// MaxID returns the largest identifier for the frame format.
func MaxID(extended bool) uint32 {
	if extended {
		return 0x1FFFFFFF
	}
	return 0x7FF
}

// ValidLength reports whether n is a legal payload length.
func ValidLength(n int, fd bool) bool {
	if n >= 0 && n <= 8 {
		return true
	}
	if !fd {
		return false
	}
	switch n {
	case 12, 16, 20, 24, 32, 48, 64:
		return true
	}
	return false
}

// Check validates a frame before it is handed to a driver.
func (f Frame) Check() error {
	if f.ID > MaxID(f.Extended) {
		if f.Extended {
			return fmt.Errorf("identifier 0x%X does not fit in 29 bits", f.ID)
		}
		return fmt.Errorf("identifier 0x%X does not fit in 11 bits", f.ID)
	}
	if f.BRS && !f.FD {
		return fmt.Errorf("BRS requires FD")
	}
	if !ValidLength(len(f.Data), f.FD) {
		if f.FD {
			return fmt.Errorf("%d is not a valid CAN FD length", len(f.Data))
		}
		return fmt.Errorf("%d bytes do not fit in a classic frame", len(f.Data))
	}
	return nil
}

// Hex formats bytes as two uppercase digits per byte, space separated.
func Hex(b []byte) string {
	const digits = "0123456789ABCDEF"
	if len(b) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.Grow(len(b) * 3)
	for i, v := range b {
		if i > 0 {
			sb.WriteByte(' ')
		}
		sb.WriteByte(digits[v>>4])
		sb.WriteByte(digits[v&0xF])
	}
	return sb.String()
}

// ParseHex parses hex bytes; spaces, commas and a 0x prefix per byte are
// tolerated.
func ParseHex(s string) ([]byte, error) {
	s = strings.NewReplacer(",", " ", "0x", " ", "0X", " ").Replace(s)
	var out []byte
	for _, tok := range strings.Fields(s) {
		if len(tok)%2 != 0 {
			return nil, fmt.Errorf("hex data %q has an odd number of digits", tok)
		}
		for i := 0; i < len(tok); i += 2 {
			var v byte
			for _, c := range []byte(tok[i : i+2]) {
				v <<= 4
				switch {
				case c >= '0' && c <= '9':
					v |= c - '0'
				case c >= 'a' && c <= 'f':
					v |= c - 'a' + 10
				case c >= 'A' && c <= 'F':
					v |= c - 'A' + 10
				default:
					return nil, fmt.Errorf("invalid hex digit %q", string(c))
				}
			}
			out = append(out, v)
		}
	}
	return out, nil
}
