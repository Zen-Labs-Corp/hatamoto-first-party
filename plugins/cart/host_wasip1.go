//go:build wasip1

package main

import (
	"runtime/debug"

	"hatamoto.dev/sdk/guest"
)

// The memory limit is set here only: a native test process must not get it.
func init() {
	callHost = guest.Call
	debug.SetMemoryLimit(guestMemoryLimit)
}
