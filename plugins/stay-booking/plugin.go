// Command stay-booking is a Hatamoto plugin. Direct booking for small hotels: availability, rate plans, extras, Stripe payments, manage-booking links, iCal sync and online check-in with a registration card.
//
// This part is the data and API layer: room types mirrored from room entries,
// units, rate plans, prices, restrictions, an availability and price function
// and race-safe holds. Keep the logic in plain Go and the //go:wasmexport
// lines in exports_wasip1.go, so everything but the exports builds and tests
// on the host.
package main
