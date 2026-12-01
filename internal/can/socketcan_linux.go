//go:build linux

package can

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// SocketCAN is the Driver for real and virtual Linux CAN interfaces. It is a
// thin layer over raw CAN sockets and rtnetlink.
type SocketCAN struct{}

// NewSocketCAN returns the Linux driver.
func NewSocketCAN() *SocketCAN { return &SocketCAN{} }

const (
	canMTU   = 16
	canfdMTU = 72

	canfdBRS = 0x01
	canfdFDF = 0x04
)

type socketPort struct {
	f    *os.File
	rc   syscall.RawConn
	mu   sync.Mutex
	done chan struct{}
}

func (d *SocketCAN) Open(name string, rx func(Event)) (Port, error) {
	ifi, err := net.InterfaceByName(name)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	fd, err := unix.Socket(unix.AF_CAN, unix.SOCK_RAW|unix.SOCK_CLOEXEC, unix.CAN_RAW)
	if err != nil {
		return nil, fmt.Errorf("can socket: %w", err)
	}
	fail := func(what string, err error) (Port, error) {
		unix.Close(fd)
		return nil, fmt.Errorf("%s: %s: %w", name, what, err)
	}
	if err := unix.SetsockoptInt(fd, unix.SOL_CAN_RAW, unix.CAN_RAW_FD_FRAMES, 1); err != nil {
		return fail("enable CAN FD", err)
	}
	// Deliver every class of error frame (MON-7).
	if err := unix.SetsockoptInt(fd, unix.SOL_CAN_RAW, unix.CAN_RAW_ERR_FILTER, unix.CAN_ERR_MASK); err != nil {
		return fail("set error filter", err)
	}
	// Room for bursts at 2,000 frames per second (NF-4).
	_ = unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_RCVBUF, 4<<20)
	if err := unix.Bind(fd, &unix.SockaddrCAN{Ifindex: ifi.Index}); err != nil {
		return fail("bind", err)
	}
	if err := unix.SetNonblock(fd, true); err != nil {
		return fail("nonblock", err)
	}
	f := os.NewFile(uintptr(fd), "can:"+name)
	rc, err := f.SyscallConn()
	if err != nil {
		f.Close()
		return nil, err
	}
	p := &socketPort{f: f, rc: rc, done: make(chan struct{})}
	go p.read(rx)
	return p, nil
}

func (p *socketPort) read(rx func(Event)) {
	defer close(p.done)
	buf := make([]byte, canfdMTU)
	for {
		n, err := p.f.Read(buf)
		if err != nil {
			if errors.Is(err, unix.ENETDOWN) {
				// The interface went down; the socket stays usable.
				time.Sleep(50 * time.Millisecond)
				continue
			}
			return // closed or device gone
		}
		if rx == nil || (n != canMTU && n != canfdMTU) {
			continue
		}
		now := time.Now()
		rawID := binary.NativeEndian.Uint32(buf[0:4])
		length := int(buf[4])
		if rawID&unix.CAN_ERR_FLAG != 0 {
			rx(Event{Time: now, Err: describeError(rawID, buf[8:16])})
			continue
		}
		if rawID&unix.CAN_RTR_FLAG != 0 {
			continue // remote frames are not used by Candy
		}
		f := Frame{}
		if rawID&unix.CAN_EFF_FLAG != 0 {
			f.Extended = true
			f.ID = rawID & unix.CAN_EFF_MASK
		} else {
			f.ID = rawID & unix.CAN_SFF_MASK
		}
		max := 8
		if n == canfdMTU {
			f.FD = true
			f.BRS = buf[5]&canfdBRS != 0
			max = 64
		}
		if length > max {
			length = max
		}
		f.Data = append([]byte(nil), buf[8:8+length]...)
		rx(Event{Time: now, Frame: f})
	}
}

func (p *socketPort) Send(f Frame) error {
	if err := f.Check(); err != nil {
		return err
	}
	var buf [canfdMTU]byte
	id := f.ID
	if f.Extended {
		id |= unix.CAN_EFF_FLAG
	}
	binary.NativeEndian.PutUint32(buf[0:4], id)
	buf[4] = byte(len(f.Data))
	copy(buf[8:], f.Data)
	n := canMTU
	if f.FD {
		n = canfdMTU
		buf[5] = canfdFDF
		if f.BRS {
			buf[5] |= canfdBRS
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	var werr error
	// One non-blocking attempt. A full transmit queue is reported as an
	// error instead of stalling the scheduler.
	err := p.rc.Write(func(fd uintptr) bool {
		_, werr = unix.Write(int(fd), buf[:n])
		return true
	})
	if err != nil {
		return err
	}
	switch {
	case werr == nil:
		return nil
	case errors.Is(werr, unix.ENOBUFS), errors.Is(werr, unix.EAGAIN):
		return errors.New("transmit queue full (no acknowledgement on the bus?)")
	case errors.Is(werr, unix.EINVAL) && f.FD:
		return errors.New("CAN FD frame rejected: interface has FD off")
	default:
		return werr
	}
}

func (p *socketPort) Close() error {
	err := p.f.Close()
	<-p.done
	return err
}

func describeError(id uint32, data []byte) string {
	var parts []string
	add := func(s string) { parts = append(parts, s) }
	if id&unix.CAN_ERR_TX_TIMEOUT != 0 {
		add("TX timeout")
	}
	if id&unix.CAN_ERR_LOSTARB != 0 {
		add("lost arbitration")
	}
	if id&unix.CAN_ERR_CRTL != 0 {
		c := data[1]
		switch {
		case c&(unix.CAN_ERR_CRTL_RX_PASSIVE|unix.CAN_ERR_CRTL_TX_PASSIVE) != 0:
			add("controller error-passive")
		case c&(unix.CAN_ERR_CRTL_RX_WARNING|unix.CAN_ERR_CRTL_TX_WARNING) != 0:
			add("controller error-warning")
		case c&(unix.CAN_ERR_CRTL_RX_OVERFLOW|unix.CAN_ERR_CRTL_TX_OVERFLOW) != 0:
			add("controller buffer overflow")
		case c&unix.CAN_ERR_CRTL_ACTIVE != 0:
			add("controller error-active")
		default:
			add("controller problem")
		}
	}
	if id&unix.CAN_ERR_PROT != 0 {
		add("protocol violation")
	}
	if id&unix.CAN_ERR_TRX != 0 {
		add("transceiver error")
	}
	if id&unix.CAN_ERR_ACK != 0 {
		add("no acknowledgement")
	}
	if id&unix.CAN_ERR_BUSOFF != 0 {
		add("bus-off")
	}
	if id&unix.CAN_ERR_BUSERROR != 0 {
		add("bus error")
	}
	if id&unix.CAN_ERR_RESTARTED != 0 {
		add("controller restarted")
	}
	if len(parts) == 0 {
		return fmt.Sprintf("error frame 0x%08X", id)
	}
	return strings.Join(parts, ", ") + fmt.Sprintf(" (tx errors %d, rx errors %d)", data[6], data[7])
}
