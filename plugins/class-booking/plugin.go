// Command class-booking is a Hatamoto plugin: class timetable and booking for
// studios. Keep the logic in plain Go (these files) and the //go:wasmexport
// lines in exports_wasip1.go, so everything but the exports builds and tests
// on the host. CONTRACT.md is the source of every name.
package main
