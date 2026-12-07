//go:build wasip1

package main

// //go:wasmexport must sit in package main, one line per handled hook. The
// todos that add a handler add its export here.

// main is never called: a c-shared wasm module is a reactor.
func main() {}
