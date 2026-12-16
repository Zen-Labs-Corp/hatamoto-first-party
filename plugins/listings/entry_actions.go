package main

import (
	"errors"
	"net/url"

	"hatamoto.dev/sdk"
)

// entryAction is POST /c/entry/{id}/{action}: a contributor closes or renews an
// entry they manage. Both queue a rule-field-only update, which the pending job
// promotes and the run publishes. An entry that is not theirs (no approved
// claim or no expiry row) gets the same "gone" answer as one that does not exist.
func entryAction(id, action string) sessionAction {
	return func(key []byte, b back, c *contributor, form url.Values) sdk.HTTPResponse {
		if !entityIDRe.MatchString(id) || (action != "close" && action != "renew") {
			return msgBack(key, b, "gone")
		}
		x, err := managedEntry(c.ID, id)
		switch {
		case errors.Is(err, errNoRows):
			return msgBack(key, b, "gone")
		case err != nil:
			return unavailableReply()
		}
		s := loadSettings()
		attrs := map[string]any{}
		done := "entry_closing"
		if action == "close" {
			if x.Status != x.Reopen {
				return msgBack(key, b, "no_change")
			}
			attrs[s.attr("status_attr")] = "closed"
		} else {
			if x.Reopen == "" {
				return msgBack(key, b, "gone")
			}
			if _, ok := spendAllowance(c.ID, "renew", id, 0); !ok {
				return msgBack(key, b, "no_allowance")
			}
			attrs[validThroughAttr] = renewDate(now(), x.EndsAt, x.Days)
			attrs[s.attr("status_attr")] = x.Reopen
			done = "entry_renewing"
		}
		switch err := queueUpdate(&c.ID, id, x.Schema, "-", action, attrs); {
		case errors.Is(err, errBusy):
			return msgBack(key, b, "busy")
		case err != nil:
			return unavailableReply()
		}
		return msgBack(key, b, done)
	}
}
