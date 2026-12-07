// Command members is a Hatamoto plugin. Members, paid subscriptions and newsletters: email sign-in, free and paid tiers through Stripe, a post that sends as an email, member import and a growth dashboard.
//
// This version builds the free-member loop: signup with consent, single-use
// email-link sign-in, cookie sessions, the /signin /welcome /account pages,
// saved posts, the admin Members tab with CSV export, a retention cron and the
// access.check provider for the members level.
//
// Layout: the logic is plain Go in this package so everything but the exports
// builds and tests on the host; the //go:wasmexport lines live in
// exports_wasip1.go. Host calls go through the callHost seam (host.go).
package main
