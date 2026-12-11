//go:build wasip1

package main

// //go:wasmexport lines go here, one per handled hook (none yet).

// main is never called: a c-shared wasm module is a reactor.
func main() {}
