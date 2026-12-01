//go:build !linux

package testbus

import "testing"

func newReal(t testing.TB, n int) *Bus { return nil }
func (b *Bus) addReal() string         { panic("unreachable") }

func (b *Bus) removeReal(name string) { panic("unreachable") }
