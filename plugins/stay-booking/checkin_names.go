package main

// Names the online check-in adds to the contract (CONTRACT.md section 20).
// The page paths, query keys and settings the flow already names stay in
// names.go.
const (
	// Token kind: signs the booking's secret, so a booking or calendar link
	// never opens check-in.
	kindCheckin = "checkin"

	// Public routes, served at routePrefix + path.
	routeCheckinStep = "/checkin/step"
	routeCheckinSign = "/checkin/sign"
	routeCheckinQR   = "/qr/{token}"

	// Admin routes.
	routeAdminCheckinList   = "/admin/checkin"
	routeAdminCheckinCard   = "/admin/checkin/{id}"
	routeAdminCheckinReveal = "/admin/checkin/{id}/reveal"
	routeAdminCheckinCSV    = "/admin/exports/checkin.csv"

	// Settings.
	setCheckinPreset = "checkin_preset"
	setCheckinDays   = "checkin_days_before"
	setRetentionID   = "retention_id_days"
	setArrivalNotes  = "arrival_notes"
	setDEForeignOnly = "de_foreign_only"

	// stay_checkin.status values; the only check-in state other parts read.
	ckNone    = "none"
	ckPartial = "partial"
	ckDone    = "done"

	// Mail kind (stay_mail_queue.kind).
	mailCheckinInvite = "checkin_invite"
)
