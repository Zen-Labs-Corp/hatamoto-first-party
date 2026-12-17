package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

// ledgerOwnerAction runs the credits actions of the owner route
// POST /admin/contributors/{id}/{action} (owner only, checked by the caller);
// ok is false for any other action. remove_credits sets the contributor's
// remaining credits to 0 after the owner refunded a sale in Stripe: credits
// already spent stay spent, and no refund event is read (contract section 6).
func ledgerOwnerAction(id int64, action string) (sdk.HTTPResponse, bool) {
	if action != "remove_credits" {
		return sdk.HTTPResponse{}, false
	}
	n, err := ledgerRemove(id, now())
	if err != nil {
		return unavailable(), true
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "removed": n}), true
}
