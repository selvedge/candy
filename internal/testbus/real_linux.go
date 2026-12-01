//go:build linux

package testbus

import (
	"fmt"
	"os"
	"sync/atomic"
	"testing"

	"github.com/selvedge/candy/internal/can"
)

var seq atomic.Int32

func newReal(t testing.TB, n int) *Bus {
	if os.Getenv("CANDY_TEST_VCAN") == "" {
		return nil
	}
	b := &Bus{Driver: can.NewSocketCAN(), t: t}
	for i := 0; i < n; i++ {
		b.addReal()
	}
	return b
}

func (b *Bus) addReal() string {
	b.t.Helper()
	d := b.Driver.(*can.SocketCAN)
	name := fmt.Sprintf("ct%d_%d", os.Getpid()%10000, seq.Add(1))
	if err := d.CreateVcan(name); err != nil {
		b.t.Fatalf("CANDY_TEST_VCAN is set but %v (need the vcan module and CAP_NET_ADMIN)", err)
	}
	b.t.Cleanup(func() { d.DeleteLink(name) })
	b.Names = append(b.Names, name)
	return name
}

func (b *Bus) removeReal(name string) {
	if err := b.Driver.(*can.SocketCAN).DeleteLink(name); err != nil {
		b.t.Fatal(err)
	}
}
