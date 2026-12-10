//go:build wasip1

package main

import (
	"runtime/debug"

	"hatamoto.dev/sdk/guest"
)

func init() {
	callHost = guest.Call
	// The linear memory is 16 MiB (memory_pages 256). The limit counts the Go
	// heap and runtime memory but not the binary's static data (about 3.3 MiB),
	// so 10 MiB keeps the total near 13.3 MiB. The GC then collects early
	// rather than at twice the live heap, which could ask for more than the
	// host allows and trap the instance.
	debug.SetMemoryLimit(10 << 20)
}
