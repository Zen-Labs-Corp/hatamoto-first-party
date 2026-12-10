// Command listings is a Hatamoto plugin. Entries with a price, status and
// place: search with filters, a map, email alerts for saved searches and
// builder sources.
//
// It keeps a database index of every published entry of the configured content
// types, fed by entity hooks, import.completed and an hourly reconcile, and
// never writes an entity. Keep the logic in plain Go and the //go:wasmexport
// lines in exports_wasip1.go, so everything but the exports builds and tests on
// the host.
package main
