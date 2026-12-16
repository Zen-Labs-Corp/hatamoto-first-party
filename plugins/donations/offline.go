package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const (
	maxOfflineBody   = 4 << 10
	maxOfflineUnits  = "1000000"
	maxOfflineYears  = 10
	maxEnteredBy     = 64
	maxEmailLen      = 254
	msgOfflineBody   = "This gift could not be read. Check the form and try again."
	msgOfflineMethod = "Choose cash, cheque or bank transfer."
	msgOfflineAmount = "Enter an amount, for example 25 or 25.50."
	msgOfflineDate   = "Enter a date that is not in the future and not more than 10 years ago."
	msgOfflineEmail  = "Enter a valid email address, or leave it empty."
	msgOfflineNoMail = "Add the donor's email to send a receipt."
)

var offlineMethods = map[string]bool{"cash": true, "cheque": true, "bank": true}

// offlineBody is the JSON of POST /admin/gifts/offline.
type offlineBody struct {
	Amount      string `json:"amount"` // whole units, "25" or "25.50"
	Date        string `json:"date"`   // YYYY-MM-DD
	For         string `json:"for"`    // "" | fund:<slug> | entry path | entry id
	Method      string `json:"method"` // cash | cheque | bank
	Email       string `json:"email"`  // optional
	SendReceipt bool   `json:"send_receipt"`
}

// insertOfflineSQL stores a paid one-off gift. The donor is created or found
// only when an email is given. Without a receipt the gift starts at 5 receipt
// tries, the limit below which upkeep mails one, so upkeep never sends it.
const insertOfflineSQL = `WITH d AS (INSERT INTO donors (email, email_lc, last_gift_at)
 SELECT $1::text, lower($1::text), now() WHERE $1::text <> ''
 ON CONFLICT (email_lc) DO UPDATE SET last_gift_at = now() RETURNING id)
INSERT INTO gifts (donor_id, amount_minor, currency, designation_kind, designation_ref, designation_label,
 frequency, status, paid_at, method, entered_by, receipt_tries)
SELECT (SELECT id FROM d), $2::bigint, $3::text, $4::text, $5::text, $6::text, 'one_off', 'paid', $7::timestamptz,
 $8::text, $9::text, CASE WHEN $10::boolean THEN 0 ELSE 5 END
RETURNING jsonb_build_object('id', id)`

// serveOffline is POST /admin/gifts/offline: an owner or editor records a cash,
// cheque or bank gift. CSRF and the session are the host's; the role is
// checked here as well.
func serveOffline(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil || (r.User.Role != "owner" && r.User.Role != "editor") {
		return forbidden()
	}
	s, ok := loadSettings()
	if !ok {
		return unavailable()
	}
	var b offlineBody
	if r.BodyB64 != "" || len(r.Body) > maxOfflineBody {
		return failReply(http.StatusBadRequest, msgOfflineBody)
	}
	dec := json.NewDecoder(strings.NewReader(r.Body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&b); err != nil {
		return failReply(http.StatusBadRequest, msgOfflineBody)
	}
	if _, err := dec.Token(); err != io.EOF {
		return failReply(http.StatusBadRequest, msgOfflineBody)
	}
	if !offlineMethods[b.Method] {
		return failReply(http.StatusBadRequest, msgOfflineMethod)
	}
	minor, ok := toMinor(b.Amount, s.Currency)
	limit, _ := toMinor(maxOfflineUnits, s.Currency)
	if !ok || minor <= 0 || minor > limit {
		return failReply(http.StatusBadRequest, msgOfflineAmount)
	}
	day, err := time.Parse(dateInput, b.Date)
	today := siteToday()
	todayDate := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	if err != nil || day.After(todayDate) || day.Before(todayDate.AddDate(-maxOfflineYears, 0, 0)) {
		return failReply(http.StatusBadRequest, msgOfflineDate)
	}
	des, ok := resolveDesignation(s, b.For)
	if !ok {
		return failReply(http.StatusBadRequest, msgFor)
	}
	if b.Email != "" && (len(b.Email) > maxEmailLen || !emailRe.MatchString(b.Email)) {
		return failReply(http.StatusBadRequest, msgOfflineEmail)
	}
	if b.SendReceipt && b.Email == "" {
		return failReply(http.StatusBadRequest, msgOfflineNoMail)
	}

	paidAt := day.Add(12 * time.Hour)
	var gift struct {
		ID int64 `json:"id"`
	}
	if err := dbJSON(insertOfflineSQL, &gift, b.Email, minor, s.Currency, des.Kind, des.Ref, des.Label,
		paidAt.Format(time.RFC3339), b.Method, capRunes(r.User.ID, maxEnteredBy), b.SendReceipt); err != nil {
		logWarn("offline " + hostCode(err))
		return unavailable()
	}
	receipt := "none"
	if b.SendReceipt {
		receipt = "sent"
		g := giftView{ID: gift.ID, Email: b.Email, Label: des.Label, Currency: s.Currency, AmountMinor: minor, PaidAt: paidAt}
		if err := sendReceipt(s, g); err != nil {
			logMailStep("receipt", err)
			_ = dbExec(receiptFailedSQL, gift.ID)
			receipt = "queued"
		} else {
			_ = dbExec(receiptSentSQL, gift.ID)
		}
	}
	return jsonReply(http.StatusCreated, map[string]any{"id": "G-" + strconv.FormatInt(gift.ID, 10), "amount": formatAmount(minor, s.Currency),
		"to": des.Label, "receipt": receipt})
}
