package main

import (
	"net/http"
	"net/url"
	"time"

	"hatamoto.dev/sdk"
)

const (
	// maxHoldVoucherFails is how many wrong codes one hold may try.
	maxHoldVoucherFails = 5
	// maxSiteVoucherFails is how many wrong codes the whole site takes in one
	// window.
	maxSiteVoucherFails = 30
	// voucherFailWindow is the width of the site-wide failure window.
	voucherFailWindow = 15 * time.Minute
)

// voucherCheckSQL answers a typed code for a held booking and, when it is
// good, remembers the voucher and the amount it covers on the booking. It
// never changes a voucher or the ledger: the spend happens where the booking
// is confirmed. The hold and the booking are locked first, so two checks of
// one hold run one after the other and the per-hold counter cannot be
// outrun. The answer is one word:
//
//	gone       the hold or the held booking is not there
//	blocked    the hold or the site is over its failures (no voucher is read)
//	paying     a deposit session is open: its amount was fixed before this check
//	nodeposit  the booking has no deposit to cover
//	cleared    $9 asked to remove the voucher from the booking
//	unknown, currency, expired    counted failures (unknown covers void codes)
//	empty      the voucher has no balance, or none that leaves a card amount
//	           Stripe takes
//	ok         stored
//
// The covered amount is the smaller of balance and deposit, lowered so that a
// card remainder is never below $8 (the Stripe minimum). $1 hold id, $2 the
// normalised code ("" matches nothing), $3 the site-local day, $4 the start
// of the 15-minute window, $5 booking id, $6 and $7 the hold and site caps,
// $8 the card minimum, $9 true to clear, $10 the code with the site prefix put
// in front ($2 as typed; both are tried, $2 first).
const voucherCheckSQL = `WITH h AS (SELECT id, voucher_checks FROM sbk_holds WHERE id = $1::bigint FOR UPDATE),
 s AS (SELECT failures FROM sbk_voucher_fails WHERE bucket = $4::timestamptz),
 bk AS (SELECT b.id, b.deposit_cents, b.payment_mode, b.currency FROM sbk_bookings b, h
   WHERE b.id = $5::bigint AND b.hold_id = h.id AND b.status = 'held' FOR UPDATE OF b),
 g AS (SELECT CASE WHEN NOT EXISTS (SELECT 1 FROM bk) THEN 'gone'
   WHEN (SELECT voucher_checks FROM h) >= $6::int OR COALESCE((SELECT failures FROM s), 0) >= $7::int THEN 'blocked'
   WHEN EXISTS (SELECT 1 FROM sbk_payments y, bk WHERE y.booking_id = bk.id AND y.kind = 'deposit' AND y.status = 'pending'
     AND y.session_expires_at > now()) THEN 'paying'
   WHEN (SELECT payment_mode FROM bk) <> 'deposit' OR (SELECT deposit_cents FROM bk) = 0 THEN 'nodeposit'
   ELSE 'lookup' END AS g),
 v AS (SELECT x.id, x.currency, x.balance_cents, x.expires_on FROM sbk_vouchers x
   WHERE x.code IN ($2::text, $10::text) AND x.status = 'active' AND NOT $9::boolean AND (SELECT g FROM g) = 'lookup'
   ORDER BY (x.code = $2::text) DESC LIMIT 1),
 c AS (SELECT v.id, v.currency, v.balance_cents, v.expires_on,
     CASE WHEN bk.deposit_cents - LEAST(v.balance_cents, bk.deposit_cents) > 0 AND bk.deposit_cents - LEAST(v.balance_cents, bk.deposit_cents) < $8::bigint
       THEN bk.deposit_cents - $8::bigint ELSE LEAST(v.balance_cents, bk.deposit_cents) END AS covered
   FROM v, bk),
 r AS (SELECT CASE WHEN (SELECT g FROM g) <> 'lookup' THEN (SELECT g FROM g)
   WHEN $9::boolean THEN 'cleared'
   WHEN NOT EXISTS (SELECT 1 FROM c) THEN 'unknown'
   WHEN (SELECT currency FROM c) <> (SELECT currency FROM bk) THEN 'currency'
   WHEN (SELECT expires_on FROM c) < $3::date THEN 'expired'
   WHEN (SELECT balance_cents FROM c) <= 0 OR (SELECT covered FROM c) <= 0 THEN 'empty'
   ELSE 'ok' END AS o),
 f AS (UPDATE sbk_holds SET voucher_checks = sbk_holds.voucher_checks + 1 FROM h
   WHERE sbk_holds.id = h.id AND (SELECT o FROM r) IN ('unknown', 'currency', 'expired') RETURNING 1),
 ff AS (INSERT INTO sbk_voucher_fails (bucket, failures) SELECT $4::timestamptz, 1 WHERE (SELECT o FROM r) IN ('unknown', 'currency', 'expired')
   ON CONFLICT (bucket) DO UPDATE SET failures = sbk_voucher_fails.failures + 1 RETURNING 1),
 u AS (UPDATE sbk_bookings SET voucher_id = c.id, voucher_cents = c.covered, updated_at = now() FROM c, bk
   WHERE sbk_bookings.id = bk.id AND (SELECT o FROM r) = 'ok' RETURNING 1),
 x AS (UPDATE sbk_bookings SET voucher_id = NULL, voucher_cents = 0, updated_at = now() FROM bk
   WHERE sbk_bookings.id = bk.id AND (SELECT o FROM r) = 'cleared' RETURNING 1)
SELECT jsonb_build_object('outcome', (SELECT o FROM r), 'expires_on', (SELECT expires_on FROM c))`

type voucherCheckOut struct {
	Outcome   string  `json:"outcome"`
	ExpiresOn *string `json:"expires_on"`
}

// serveVoucherCheck is POST /vouchers/check: the client typed a gift voucher
// code on the pay step. It reads the hold token and the code, answers with a
// step for the pay step to explain, and never says why an unknown, void or
// foreign-currency code failed.
func serveVoucherCheck(r sdk.HTTPRequest) sdk.HTTPResponse {
	p, res := readHoldPost(r)
	if res != nil {
		return *res
	}
	b, h := p.Lookup.Booking, p.Lookup.Hold
	switch {
	case b == nil || h == nil:
		return p.goneAt(stepGone)
	case b.Status == "confirmed" || b.Status == "arrived" || b.Status == "done" || b.Status == "no_show":
		return p.confirmedAt()
	case b.Status != "held" || !h.Live:
		return p.goneAt(stepGone)
	}
	set, bad := loadWriteSettings()
	if bad != nil {
		return formError(http.StatusServiceUnavailable)
	}
	typed := formValue(p.V, "code")
	code, prefixed, clear := "", "", typed == ""
	if !clear {
		code, prefixed, _ = normalizeTypedCode(typed, set.VoucherPrefix) // a code that does not parse counts as a failure
	}
	at := now()
	var out voucherCheckOut
	err := dbJSON(voucherCheckSQL, &out, h.ID, code, at.In(set.Loc).Format(dateLayout), at.UTC().Truncate(voucherFailWindow).Format(time.RFC3339),
		b.ID, maxHoldVoucherFails, maxSiteVoucherFails, stripeMinMinor(set.Currency), clear, prefixed)
	if err != nil {
		return formError(http.StatusServiceUnavailable)
	}
	switch out.Outcome {
	case "gone":
		return p.goneAt(stepGone)
	case "blocked":
		return p.backToDetails(stepVoucherBlocked)
	case "paying":
		return p.backToDetails(stepVoucherPaying)
	case "nodeposit":
		return p.backToDetails(stepVoucherNoDeposit)
	case "cleared":
		return p.backToDetails(stepPay)
	case "ok":
		return p.backToDetails(stepVoucherOK)
	case "expired":
		q := url.Values{qToken: {p.Token}, qStep: {stepVoucherExpired}}
		if out.ExpiresOn != nil {
			q.Set(qDate, *out.ExpiresOn)
		}
		return see303(pathDetails, q)
	}
	return p.backToDetails(stepVoucherBad) // unknown, currency, empty
}

// clearVoucherSQL takes the voucher off a held booking ($1 the booking id).
const clearVoucherSQL = `UPDATE sbk_bookings SET voucher_id = NULL, voucher_cents = 0, updated_at = now() WHERE id = $1::bigint AND status = 'held'`

func clearVoucher(bookingID int64) error { return dbExec(clearVoucherSQL, bookingID) }
