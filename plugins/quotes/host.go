package main

import (
	"fmt"

	"hatamoto.dev/sdk"
)

// callHost is the host API seam: guest.Call inside the wasm module (see
// host_wasip1.go), a fake in tests.
var callHost func(fn string, args, out any) error

// logf writes one host log line. Callers pass only counts and fixed words,
// never personal data.
func logf(level, format string, a ...any) {
	_ = callHost(sdk.FnLog, map[string]string{"level": level, "message": fmt.Sprintf(format, a...)}, nil)
}
