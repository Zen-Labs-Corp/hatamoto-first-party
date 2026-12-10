//go:build wasip1

package main

import (
	"runtime/debug"

	"hatamoto.dev/sdk/guest"
)

func init() {
	callHost = guest.Call
	// The linear memory is 16 MiB (memory_pages 256). Make the GC collect as
	// total memory nears 12 MiB rather than at twice the live heap, which
	// could ask for more than the host allows and trap the instance.
	debug.SetMemoryLimit(12 << 20)
}
