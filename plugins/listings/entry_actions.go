package main

import (
	"errors"
	"net/url"

	"hatamoto.dev/sdk"
)

// entryAction is POST /c/entry/{id}/{action}: a contributor closes, renews or
// features an entry they manage. Close and renew queue a rule-field-only
// update, which the pending job promotes and the run publishes. Feature spends
// one feature credit; the ledger sweep queues the update (ledger_featured.go).
// An entry that is not theirs (no approved claim or no expiry row) gets the
// same "gone" answer as one that does not exist.
func entryAction(id, action string) sessionAction {
	return func(key []byte, b back, c *contributor, form url.Values) sdk.HTTPResponse {
		if !entityIDRe.MatchString(id) || (action != "close" && action != "renew" && action != "feature") {
			return msgBack(key, b, "gone")
		}
		x, err := managedEntry(c.ID, id)
		switch {
		case errors.Is(err, errNoRows):
			return msgBack(key, b, "gone")
		case err != nil:
			return unavailableReply()
		}
		if action == "feature" {
			if x.Reopen == "" || x.Status != x.Reopen {
				return msgBack(key, b, "gone") // only a live entry can be featured
			}
			if _, ok := spendAllowance(c.ID, "feature", id, 0); !ok {
				return msgBack(key, b, "no_feature_credit")
			}
			return msgBack(key, b, "entry_featuring")
		}
		s := loadSettings()
		var spendID int64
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
			var ok bool
			if spendID, ok = spendAllowance(c.ID, "renew", id, 0); !ok {
				return msgBack(key, b, "no_allowance")
			}
			attrs[validThroughAttr] = renewDate(now(), x.EndsAt, x.Days)
			attrs[s.attr("status_attr")] = x.Reopen
			done = "entry_renewing"
		}
		switch err := queueUpdate(&c.ID, id, x.Schema, "-", action, attrs); {
		case errors.Is(err, errBusy):
			ledgerGiveBack(spendID)
			return msgBack(key, b, "busy")
		case err != nil:
			ledgerGiveBack(spendID)
			return unavailableReply()
		}
		return msgBack(key, b, done)
	}
}
