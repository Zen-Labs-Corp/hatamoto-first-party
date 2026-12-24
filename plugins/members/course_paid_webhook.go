package main

import (
	"errors"
	"net/http"

	"hatamoto.dev/sdk"
)

// courseWebhook takes the Checkout and refund events of course orders. ok is false for
// everything else, and the subscription path then runs unchanged. It runs
// whether or not courses are on: a payment is always honoured.
func courseWebhook(ev stripeEvent) (res sdk.HTTPResponse, ok bool) {
	if ev.Type == "charge.refunded" {
		return courseChargeRefunded(ev), true
	}
	if ev.Type != "checkout.session.completed" && ev.Type != "checkout.session.expired" {
		return res, false
	}
	cs, orderID, ok := courseOrderOf(ev.Data.Object)
	if !ok {
		return res, false
	}
	retry := func(step string, err error) (sdk.HTTPResponse, bool) {
		logWarn("webhook: course " + step + " " + hostCode(err))
		return webhookReply(http.StatusServiceUnavailable, "unavailable"), true
	}
	seen, err := stripeEventSeen(ev.ID)
	if err != nil {
		return retry("seen", err)
	}
	if seen {
		return webhookReply(http.StatusOK, "duplicate"), true
	}
	if ev.Type == "checkout.session.completed" {
		_, err = applyCourseCompleted(cs, orderID, now())
	} else {
		_, err = dbExecN(sqlExpireOrder, orderID, cs.ID)
	}
	switch {
	case errors.Is(err, errNotOurs):
		return webhookReply(http.StatusOK, "ignored"), true
	case err != nil:
		return retry("effect", err)
	}
	if err := recordStripeEvent(ev.ID, ev.Type); err != nil {
		return retry("record", err)
	}
	return webhookReply(http.StatusOK, "ok"), true
}
