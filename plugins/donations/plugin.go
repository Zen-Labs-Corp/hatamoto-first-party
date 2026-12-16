// Command donations is a Hatamoto plugin. Donations through Stripe: one-off and monthly gifts to funds or campaigns, goals with progress bars, Gift Aid, receipts, a manage-my-gift link and an owner view of every gift.
//
// The logic is plain Go in this package; the //go:wasmexport lines live in
// exports_wasip1.go, so everything but the exports builds and tests on the host.
package main

import "time"

// now is the clock; tests replace it.
var now = time.Now
