package main

import (
	"errors"
	"time"

	"hatamoto.dev/sdk"
)

// deskUser is the signed-in owner or editor behind a desk request, or nil. The
// manifest limits the routes by role as well.
func deskUser(u *sdk.HTTPUser) *sdk.HTTPUser {
	if u == nil || (u.Role != "owner" && u.Role != "editor") {
		return nil
	}
	return u
}

// The audit action words of the desk. They are fixed words, never data.
// Pay writes no_show_fee and refund; vouchers write their own.
const (
	actArrived        = "arrived"
	actDone           = "done"
	actNoShow         = "no_show"
	actPaidDesk       = "paid_desk"
	actMove           = "move"
	actCancel         = "cancel"
	actNoteAdd        = "note_add"
	actTestAdd        = "test_add"
	actClientOpen     = "client_open"
	actExportClients  = "export_clients"
	actExportBookings = "export_bookings"
)

// deskAuditSQL is the standalone audit insert, for actions whose change is
// another statement (move, cancel) or that change nothing (an export).
const deskAuditSQL = `INSERT INTO sbk_audit (actor_role, action, booking_id, client_id) VALUES ($1::text, $2::text, $3::bigint, $4::bigint)`

// deskAudit writes one audit row: the role and a fixed action word, with the
// booking and client it concerns (nil when none).
func deskAudit(role, action string, bookingID, clientID *int64) error {
	return dbExec(deskAuditSQL, role, action, bookingID, clientID)
}

// siteDayEnd is the end of the site-local day of t, as an instant: the next
// local midnight.
func siteDayEnd(t time.Time, loc *time.Location) time.Time {
	l := t.In(loc)
	return localInstant(time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.UTC), 1440, loc)
}

// deskLog writes one warn line for a desk step that failed after its change
// was stored: the step word and the host error code only, never a message,
// a name or a note.
func deskLog(step string, err error) {
	code := "error"
	var he *sdk.HostError
	if errors.As(err, &he) {
		code = he.Code
	}
	_ = callHost(sdk.FnLog, map[string]any{"level": "warn", "message": "service-booking desk " + step + " failed: " + code}, nil)
}
