// Command service-booking is a Hatamoto plugin. Appointments with your team: a service menu, staff hours and rooms, online booking with deposits or a card on file, reminders, gift vouchers and a front desk.
//
// This part: entry sync, team, rooms and service rules, the day view with
// phone booking, blocks and time off.
//
// Keep the logic in plain Go and the //go:wasmexport lines in
// exports_wasip1.go, so everything but the exports builds and tests on the host.
package main
