//go:build linux

package main

import "candy/internal/can"

const defaultDriver = "socketcan"

func socketCAN() (can.Driver, error) { return can.NewSocketCAN(), nil }
