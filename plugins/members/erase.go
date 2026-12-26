package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

// Deleting the member row deletes everything keyed to it: every foreign key
// to members is ON DELETE CASCADE (consents, sign-in tokens, sessions,
// segments, saved posts, events, pending claims, sends, welcome, course
// enrolments, lesson progress and certificates, private podcast feed tokens
// and their fetch counters, directory listings with their values and consents, the delivery choice and address on the member row and
// the delivery items; the same two columns of a pending claim go with the
// claim). Import staging rows hold the
// address without a foreign key, so they go first. Course orders are tax
// records and stay with their amounts; the member link is removed by the
// foreign key and the contact data is blanked first. Orders that hold the
// address without a member link (expired, open, held, never attached) are
// blanked too, matched on the exact lower-cased address.
// Suppressions are kept on purpose: an address that unsubscribed or bounced
// must never be mailed again. A member whose subscription still bills is
// refused, because Stripe would keep charging someone the site no longer knows.
const (
	sqlEraseTarget = `SELECT coalesce((SELECT jsonb_build_object('email', email, 'live', ` +
		`coalesce(plan_status, '') IN ('trialing', 'active', 'past_due', 'unpaid') ` +
		`OR EXISTS (SELECT 1 FROM pending_claims c WHERE c.member_id = members.id AND NOT (c.` + claimEnded + `))) ` +
		`FROM members WHERE id = $1::bigint), 'null'::jsonb)`
	sqlEraseImportRows = `DELETE FROM import_rows WHERE email = $1`
	sqlEraseOrders     = `UPDATE course_orders SET email = '', name = '' WHERE member_id = $1::bigint OR ($2::text <> '' AND lower(email) = lower($2::text))`
	sqlEraseMember     = `DELETE FROM members WHERE id = $1::bigint`
)

// serveAdminErase deletes a member and all their data (owner only).
func serveAdminErase(r sdk.HTTPRequest) sdk.HTTPResponse {
	return ownerRoute(r, func(r sdk.HTTPRequest) sdk.HTTPResponse {
		id, ok := memberID(r)
		if !ok {
			return badRequest("bad id")
		}
		var in struct {
			Confirm bool `json:"confirm"`
		}
		if bad := adminBody(r, &in); bad != nil {
			return *bad
		}
		if !in.Confirm {
			return badRequest("confirm")
		}
		var target *struct {
			Email string `json:"email"`
			Live  bool   `json:"live"`
		}
		if err := dbJSON(sqlEraseTarget, &target, id); err != nil {
			logWarn("erase: member " + hostCode(err))
			return unavailable()
		}
		if target == nil {
			return failReply(http.StatusNotFound, "not found")
		}
		if target.Live {
			return failReply(http.StatusConflict, "subscription live: cancel it in Stripe first")
		}
		if err := dbExec(sqlEraseImportRows, target.Email); err != nil {
			logWarn("erase: staging " + hostCode(err))
			return unavailable()
		}
		if err := dbExec(sqlEraseOrders, id, target.Email); err != nil {
			logWarn("erase: orders " + hostCode(err))
			return unavailable()
		}
		// The member row goes last: a failure above leaves the member in place
		// and a retry finishes the job.
		if err := dbExec(sqlEraseMember, id); err != nil {
			logWarn("erase: member " + hostCode(err))
			return unavailable()
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true})
	})
}
