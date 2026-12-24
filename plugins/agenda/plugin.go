// Command agenda is a Hatamoto plugin: an index of the sessions and speakers of the
// configured content types, an admin overview by day and room with clashes, and
// (later parts) public agenda pages, calendar files and a call for proposals.
//
// Logic lives in plain Go files; the //go:wasmexport lines stay in exports_wasip1.go.
package main

import _ "time/tzdata" // zone names work without a filesystem (the wasm sandbox has none)
