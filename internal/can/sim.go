package can

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

// Sim is an in-memory Driver. It behaves like a set of vcan interfaces: a
// frame sent on one port is delivered to every other port on the same
// interface. It lets Candy run on hosts without SocketCAN (macOS) and lets
// tests plug, unplug and rename adapters.
type Sim struct {
	mu        sync.Mutex
	ifaces    map[string]*simIface
	wires     map[string]string
	nextIndex int
	failIDs   map[uint32]error
}

type simIface struct {
	info  Info
	ports map[*simPort]struct{}
}

type simPort struct {
	sim   *Sim
	index int // ifindex this port was bound to
	rx    func(Event)
}

// NewSim creates a simulator with the named interfaces, up, at 500 kbit/s.
func NewSim(names ...string) *Sim {
	s := &Sim{ifaces: map[string]*simIface{}, wires: map[string]string{}, nextIndex: 1}
	for _, n := range names {
		s.Add(n)
	}
	return s
}

// Add plugs in an interface whose identity is its name.
func (s *Sim) Add(name string) {
	s.AddWithIdentity(name, Identity{Kind: IdentitySim, Value: name})
}

// AddWithIdentity plugs in an interface with an explicit adapter identity.
func (s *Sim) AddWithIdentity(name string, id Identity) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ifaces[name] = &simIface{
		info: Info{
			Name: name, Index: s.nextIndex, Identity: id, AdapterType: "sim",
			State: StateUp, Bitrate: 500000, Configurable: true,
		},
		ports: map[*simPort]struct{}{},
	}
	s.nextIndex++
}

// Remove unplugs an interface.
func (s *Sim) Remove(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.ifaces, name)
	if peer, ok := s.wires[name]; ok {
		delete(s.wires, peer)
		delete(s.wires, name)
	}
}

// SwapNames exchanges the kernel names of two interfaces, as happens when
// adapters are detected in a different order after a reboot. Identities and
// open ports stay with their adapter.
func (s *Sim) SwapNames(a, b string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ia, ib := s.ifaces[a], s.ifaces[b]
	if ia == nil || ib == nil {
		return
	}
	ia.info.Name, ib.info.Name = b, a
	s.ifaces[a], s.ifaces[b] = ib, ia
}

// Wire connects two interfaces as if cabled together: frames sent on one are
// also received on the other.
func (s *Sim) Wire(a, b string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.wires[a] = b
	s.wires[b] = a
}

// FailID makes every send of the identifier fail with err, to test how
// transmit failures are reported. A nil err clears it.
func (s *Sim) FailID(id uint32, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failIDs == nil {
		s.failIDs = map[uint32]error{}
	}
	if err == nil {
		delete(s.failIDs, id)
	} else {
		s.failIDs[id] = err
	}
}

// SetState forces an interface state, for example bus-off.
func (s *Sim) SetState(name string, st State) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i, ok := s.ifaces[name]; ok {
		i.info.State = st
	}
}

func (s *Sim) List() ([]Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Info, 0, len(s.ifaces))
	for _, i := range s.ifaces {
		out = append(out, i.info)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Name < out[b].Name })
	return out, nil
}

func (s *Sim) Open(name string, rx func(Event)) (Port, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, ok := s.ifaces[name]
	if !ok {
		return nil, fmt.Errorf("%s: no such device", name)
	}
	p := &simPort{sim: s, index: i.info.Index, rx: rx}
	i.ports[p] = struct{}{}
	return p, nil
}

func (s *Sim) Configure(name string, cfg Config) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, ok := s.ifaces[name]
	if !ok {
		return fmt.Errorf("%s: no such device", name)
	}
	if cfg.Bitrate <= 0 {
		return errors.New("bitrate must be positive")
	}
	i.info.State = StateDown
	i.info.Bitrate = cfg.Bitrate
	i.info.FD = cfg.FD
	i.info.DataBitrate = 0
	if cfg.FD {
		i.info.DataBitrate = cfg.DataBitrate
	}
	return nil
}

func (s *Sim) SetUp(name string, up bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, ok := s.ifaces[name]
	if !ok {
		return fmt.Errorf("%s: no such device", name)
	}
	if up {
		i.info.State = StateUp
	} else {
		i.info.State = StateDown
	}
	return nil
}

func (s *Sim) byIndex(index int) *simIface {
	for _, i := range s.ifaces {
		if i.info.Index == index {
			return i
		}
	}
	return nil
}

func (p *simPort) Send(f Frame) error {
	if err := f.Check(); err != nil {
		return err
	}
	s := p.sim
	s.mu.Lock()
	i := s.byIndex(p.index)
	if i == nil {
		s.mu.Unlock()
		return errors.New("no such device")
	}
	if _, open := i.ports[p]; !open {
		s.mu.Unlock()
		return errors.New("port closed")
	}
	switch i.info.State {
	case StateDown:
		s.mu.Unlock()
		return errors.New("network is down")
	case StateBusOff:
		s.mu.Unlock()
		return errors.New("interface is bus-off")
	}
	if err := s.failIDs[f.ID]; err != nil {
		s.mu.Unlock()
		return err
	}
	if f.FD && !i.info.FD {
		s.mu.Unlock()
		return errors.New("invalid argument: CAN FD frame on an interface with FD off")
	}
	var targets []func(Event)
	for q := range i.ports {
		if q != p && q.rx != nil {
			targets = append(targets, q.rx)
		}
	}
	if peerName, ok := s.wires[i.info.Name]; ok {
		if peer := s.ifaces[peerName]; peer != nil && peer.info.State != StateDown {
			for q := range peer.ports {
				if q.rx != nil {
					targets = append(targets, q.rx)
				}
			}
		}
	}
	s.mu.Unlock()

	ev := Event{Time: time.Now(), Frame: f}
	for _, rx := range targets {
		e := ev
		e.Frame.Data = append([]byte(nil), f.Data...)
		rx(e)
	}
	return nil
}

func (p *simPort) Close() error {
	p.sim.mu.Lock()
	defer p.sim.mu.Unlock()
	if i := p.sim.byIndex(p.index); i != nil {
		delete(i.ports, p)
	}
	return nil
}
