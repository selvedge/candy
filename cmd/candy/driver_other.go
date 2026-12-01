//go:build !linux

package main

import (
	"errors"

	"github.com/selvedge/candy/internal/can"
)

// SocketCAN exists only on Linux. Elsewhere Candy runs on the simulator.
const defaultDriver = "sim"

func socketCAN() (can.Driver, error) {
	return nil, errors.New("the socketcan driver is only available on Linux; use -driver sim")
}
