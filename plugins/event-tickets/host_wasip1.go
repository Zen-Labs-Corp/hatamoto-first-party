//go:build wasip1

package main

import (
	"runtime/debug"

	"hatamoto.dev/sdk/guest"
)

func init() {
	callHost = guest.Call
	// Collect before the heap grows toward the 512-page (32 MiB) cap, so a cold
	// instance does not run out of linear memory on its first call.
	debug.SetMemoryLimit(24 << 20)
}
