// Command table-booking is a Hatamoto plugin. Table and experience booking with
// deposits or card guarantees, private-space enquiries, gift cards and menus
// with diet tags, paid through your own Stripe.
//
// This phase holds the setup of one venue: services, areas, tables,
// combinations and closed dates, edited by the owner and editors. The shared
// names live in CONTRACT.md. Keep the logic in plain Go and the
// //go:wasmexport lines in exports_wasip1.go.
package main
