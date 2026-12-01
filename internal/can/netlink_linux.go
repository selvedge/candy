//go:build linux

package can

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/vishvananda/netlink/nl"
	"golang.org/x/sys/unix"
)

// Attribute numbers from linux/can/netlink.h and linux/if_link.h.
const (
	iflaInfoKind = 1
	iflaInfoData = 2

	iflaCanBittiming     = 1
	iflaCanState         = 4
	iflaCanCtrlmode      = 5
	iflaCanBerrCounter   = 8
	iflaCanDataBittiming = 9

	canCtrlmodeFD = 0x20

	arphrdCAN = 280
)

var (
	identityMu    sync.Mutex
	identityCache = map[int]cachedIdentity{} // by ifindex
)

type cachedIdentity struct {
	name     string
	identity Identity
	adapter  string
}

func (d *SocketCAN) List() ([]Info, error) {
	req := nl.NewNetlinkRequest(unix.RTM_GETLINK, unix.NLM_F_DUMP)
	req.AddData(nl.NewIfInfomsg(unix.AF_UNSPEC))
	msgs, err := req.Execute(unix.NETLINK_ROUTE, unix.RTM_NEWLINK)
	if err != nil {
		return nil, fmt.Errorf("list interfaces: %w", err)
	}
	var out []Info
	seen := map[int]bool{}
	for _, m := range msgs {
		ifi := nl.DeserializeIfInfomsg(m)
		if ifi.Type != arphrdCAN {
			continue
		}
		attrs, err := nl.ParseRouteAttr(m[ifi.Len():])
		if err != nil {
			continue
		}
		info := Info{Index: int(ifi.Index), State: StateDown}
		up := ifi.Flags&unix.IFF_UP != 0
		if up {
			info.State = StateUp
		}
		mtu := 0
		kind := ""
		for _, a := range attrs {
			switch a.Attr.Type & nl.NLA_TYPE_MASK {
			case unix.IFLA_IFNAME:
				info.Name = strings.TrimRight(string(a.Value), "\x00")
			case unix.IFLA_MTU:
				mtu = int(binary.NativeEndian.Uint32(a.Value))
			case unix.IFLA_LINKINFO:
				kind = parseLinkInfo(a.Value, &info, up)
			}
		}
		if info.Name == "" {
			continue
		}
		if kind != "can" {
			// vcan, vxcan and the like: no bit timing; FD follows the MTU.
			info.FD = mtu >= canfdMTU
			info.Configurable = false
		} else {
			info.Configurable = true
		}
		info.Identity, info.AdapterType = identify(info.Index, info.Name, kind)
		seen[info.Index] = true
		out = append(out, info)
	}
	identityMu.Lock()
	for idx := range identityCache {
		if !seen[idx] {
			delete(identityCache, idx)
		}
	}
	identityMu.Unlock()
	sort.Slice(out, func(a, b int) bool { return out[a].Name < out[b].Name })
	return out, nil
}

func parseLinkInfo(b []byte, info *Info, up bool) (kind string) {
	attrs, err := nl.ParseRouteAttr(b)
	if err != nil {
		return ""
	}
	for _, a := range attrs {
		switch a.Attr.Type & nl.NLA_TYPE_MASK {
		case iflaInfoKind:
			kind = strings.TrimRight(string(a.Value), "\x00")
		case iflaInfoData:
			data, err := nl.ParseRouteAttr(a.Value)
			if err != nil {
				continue
			}
			for _, c := range data {
				v := c.Value
				switch c.Attr.Type & nl.NLA_TYPE_MASK {
				case iflaCanBittiming:
					if len(v) >= 4 {
						info.Bitrate = int(binary.NativeEndian.Uint32(v))
					}
				case iflaCanDataBittiming:
					if len(v) >= 4 {
						info.DataBitrate = int(binary.NativeEndian.Uint32(v))
					}
				case iflaCanCtrlmode:
					if len(v) >= 8 {
						info.FD = binary.NativeEndian.Uint32(v[4:8])&canCtrlmodeFD != 0
					}
				case iflaCanBerrCounter:
					if len(v) >= 4 {
						info.TxErrors = int(binary.NativeEndian.Uint16(v[0:2]))
						info.RxErrors = int(binary.NativeEndian.Uint16(v[2:4]))
					}
				case iflaCanState:
					if len(v) >= 4 && up {
						switch binary.NativeEndian.Uint32(v) {
						case 1:
							info.State = StateErrorWarning
						case 2:
							info.State = StateErrorPassive
						case 3:
							info.State = StateBusOff
						}
					}
				}
			}
		}
	}
	return kind
}

// identify derives the adapter identity of spec section 4.8 from sysfs.
func identify(index int, name, kind string) (Identity, string) {
	identityMu.Lock()
	defer identityMu.Unlock()
	if c, ok := identityCache[index]; ok && c.name == name {
		return c.identity, c.adapter
	}
	id, adapter := identifySysfs(name, kind)
	identityCache[index] = cachedIdentity{name: name, identity: id, adapter: adapter}
	return id, adapter
}

func identifySysfs(name, kind string) (Identity, string) {
	base := filepath.Join("/sys/class/net", name)
	devPath, err := filepath.EvalSymlinks(filepath.Join(base, "device"))
	if err != nil {
		// No backing device: a virtual interface, identified by kernel name.
		if kind == "" {
			kind = "virtual"
		}
		return Identity{Kind: IdentityVcan, Value: name}, kind
	}
	adapter := kind
	if drv, err := filepath.EvalSymlinks(filepath.Join(devPath, "driver")); err == nil {
		adapter = filepath.Base(drv)
	}
	channel := "0"
	for _, f := range []string{"dev_port", "dev_id"} {
		if v := readSysfs(filepath.Join(base, f)); v != "" && v != "0" && v != "0x0" {
			channel = strings.TrimPrefix(v, "0x")
			break
		}
	}
	// Walk up to the USB device node, the directory holding idVendor.
	for dir := devPath; strings.HasPrefix(dir, "/sys/devices/"); dir = filepath.Dir(dir) {
		vendor := readSysfs(filepath.Join(dir, "idVendor"))
		if vendor == "" {
			continue
		}
		product := readSysfs(filepath.Join(dir, "idProduct"))
		serial := readSysfs(filepath.Join(dir, "serial"))
		if usableSerial(serial) {
			return Identity{Kind: IdentityUSBSerial, Value: fmt.Sprintf("%s:%s:%s#%s", vendor, product, serial, channel)}, adapter
		}
		return Identity{Kind: IdentityUSBPort, Value: fmt.Sprintf("%s:%s@%s#%s", vendor, product, filepath.Base(dir), channel)}, adapter
	}
	return Identity{Kind: IdentityDevicePath, Value: strings.TrimPrefix(devPath, "/sys/devices/") + "#" + channel}, adapter
}

func usableSerial(s string) bool {
	if s == "" {
		return false
	}
	// Adapters without a programmed serial commonly report all zeros.
	return strings.Trim(s, "0") != ""
}

func readSysfs(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func linkIndex(name string) (int, error) {
	b := readSysfs(filepath.Join("/sys/class/net", name, "ifindex"))
	if b == "" {
		return 0, fmt.Errorf("%s: no such device", name)
	}
	var idx int
	if _, err := fmt.Sscanf(b, "%d", &idx); err != nil {
		return 0, err
	}
	return idx, nil
}

func (d *SocketCAN) SetUp(name string, up bool) error {
	idx, err := linkIndex(name)
	if err != nil {
		return err
	}
	req := nl.NewNetlinkRequest(unix.RTM_NEWLINK, unix.NLM_F_ACK)
	msg := nl.NewIfInfomsg(unix.AF_UNSPEC)
	msg.Index = int32(idx)
	msg.Change = unix.IFF_UP
	if up {
		msg.Flags = unix.IFF_UP
	}
	req.AddData(msg)
	if _, err := req.Execute(unix.NETLINK_ROUTE, 0); err != nil {
		verb := "down"
		if up {
			verb = "up"
		}
		return fmt.Errorf("%s: bring %s: %w", name, verb, explain(err))
	}
	return nil
}

func (d *SocketCAN) Configure(name string, cfg Config) error {
	if cfg.Bitrate <= 0 {
		return errors.New("bitrate must be positive")
	}
	if cfg.FD && cfg.DataBitrate <= 0 {
		return errors.New("data bitrate must be positive when FD is on")
	}
	idx, err := linkIndex(name)
	if err != nil {
		return err
	}
	if err := d.SetUp(name, false); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join("/sys/class/net", name, "device")); err != nil {
		// Virtual interface: no bit timing. FD is selected by the MTU.
		mtu := canMTU
		if cfg.FD {
			mtu = canfdMTU
		}
		req := nl.NewNetlinkRequest(unix.RTM_NEWLINK, unix.NLM_F_ACK)
		msg := nl.NewIfInfomsg(unix.AF_UNSPEC)
		msg.Index = int32(idx)
		req.AddData(msg)
		req.AddData(nl.NewRtAttr(unix.IFLA_MTU, nl.Uint32Attr(uint32(mtu))))
		if _, err := req.Execute(unix.NETLINK_ROUTE, 0); err != nil {
			return fmt.Errorf("%s: set MTU: %w", name, explain(err))
		}
		return nil
	}

	req := nl.NewNetlinkRequest(unix.RTM_NEWLINK, unix.NLM_F_ACK)
	msg := nl.NewIfInfomsg(unix.AF_UNSPEC)
	msg.Index = int32(idx)
	req.AddData(msg)
	linkInfo := nl.NewRtAttr(unix.IFLA_LINKINFO, nil)
	linkInfo.AddRtAttr(iflaInfoKind, nl.NonZeroTerminated("can"))
	data := linkInfo.AddRtAttr(iflaInfoData, nil)
	// Order matters: the kernel requires FD mode before data bit timing.
	ctrl := make([]byte, 8)
	binary.NativeEndian.PutUint32(ctrl[0:4], canCtrlmodeFD) // mask
	if cfg.FD {
		binary.NativeEndian.PutUint32(ctrl[4:8], canCtrlmodeFD)
	}
	data.AddRtAttr(iflaCanCtrlmode, ctrl)
	data.AddRtAttr(iflaCanBittiming, bittiming(cfg.Bitrate))
	if cfg.FD {
		data.AddRtAttr(iflaCanDataBittiming, bittiming(cfg.DataBitrate))
	}
	req.AddData(linkInfo)
	if _, err := req.Execute(unix.NETLINK_ROUTE, 0); err != nil {
		return fmt.Errorf("%s: configure: %w", name, explain(err))
	}
	return nil
}

// bittiming encodes struct can_bittiming with only the bitrate set; the
// kernel calculates the remaining fields.
func bittiming(bitrate int) []byte {
	b := make([]byte, 32)
	binary.NativeEndian.PutUint32(b[0:4], uint32(bitrate))
	return b
}

func explain(err error) error {
	switch {
	case errors.Is(err, unix.EPERM), errors.Is(err, unix.EACCES):
		return fmt.Errorf("%w (the service needs CAP_NET_ADMIN)", err)
	case errors.Is(err, unix.EOPNOTSUPP):
		return fmt.Errorf("%w (the adapter does not support this setting)", err)
	}
	return err
}

// CreateVcan adds a virtual CAN interface and brings it up. Used by tests.
func (d *SocketCAN) CreateVcan(name string) error {
	req := nl.NewNetlinkRequest(unix.RTM_NEWLINK, unix.NLM_F_CREATE|unix.NLM_F_EXCL|unix.NLM_F_ACK)
	req.AddData(nl.NewIfInfomsg(unix.AF_UNSPEC))
	req.AddData(nl.NewRtAttr(unix.IFLA_IFNAME, nl.ZeroTerminated(name)))
	linkInfo := nl.NewRtAttr(unix.IFLA_LINKINFO, nil)
	linkInfo.AddRtAttr(iflaInfoKind, nl.NonZeroTerminated("vcan"))
	req.AddData(linkInfo)
	if _, err := req.Execute(unix.NETLINK_ROUTE, 0); err != nil {
		return fmt.Errorf("create %s: %w", name, explain(err))
	}
	return d.SetUp(name, true)
}

// DeleteLink removes an interface. Used by tests.
func (d *SocketCAN) DeleteLink(name string) error {
	idx, err := linkIndex(name)
	if err != nil {
		return err
	}
	req := nl.NewNetlinkRequest(unix.RTM_DELLINK, unix.NLM_F_ACK)
	msg := nl.NewIfInfomsg(unix.AF_UNSPEC)
	msg.Index = int32(idx)
	req.AddData(msg)
	_, err = req.Execute(unix.NETLINK_ROUTE, 0)
	return err
}
