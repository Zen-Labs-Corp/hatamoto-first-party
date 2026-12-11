package main

import (
	"net/url"
	"strconv"
	"time"
)

// stripeMinMinor is the smallest amount Stripe takes for one Checkout payment,
// in minor units of the currency: 50 for a currency of two decimals or none,
// scaled up for three.
func stripeMinMinor(cur string) int64 {
	if exp := currencyExp(cur); exp > 2 {
		return 50 * pow10(exp-2)
	}
	return 50
}

// voucherStartSQL reads what a voucher purchase has so far: the attempt (the
// purchase rows of the voucher, the idempotency key's number) and the newest
// pending row whose session has more than five minutes to run. Only a pending
// voucher can start. $1 the voucher id, $2 the time from the Go clock.
const voucherStartSQL = `WITH v AS (SELECT id, amount_cents, currency FROM sbk_vouchers WHERE id = $1::bigint AND status = 'pending'),
 o AS (SELECT p.checkout_url FROM sbk_payments p, v WHERE p.voucher_id = v.id AND p.kind = 'voucher' AND p.status = 'pending'
   AND p.session_expires_at > $2::timestamptz + interval '5 minutes' ORDER BY p.id DESC LIMIT 1)
SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM v), 'amount', (SELECT amount_cents FROM v), 'currency', (SELECT currency FROM v),
  'attempt', (SELECT count(*) FROM sbk_payments p, v WHERE p.voucher_id = v.id AND p.kind = 'voucher'),
  'open_url', (SELECT checkout_url FROM o))`

// recordVoucherSessionSQL stores the pending row of a voucher's Checkout
// session. Pay's recordSessionSQL names a booking; this names a voucher. A
// second record of the same session changes nothing.
const recordVoucherSessionSQL = `INSERT INTO sbk_payments (voucher_id, kind, method, stripe_session_id, checkout_url, session_expires_at,
   amount_cents, currency, status)
 VALUES ($1::bigint, 'voucher', 'card', $2::text, $3::text, $4::timestamptz, $5::bigint, $6::text, 'pending')
 ON CONFLICT ON CONSTRAINT sbk_payments_session_key DO NOTHING`

type voucherStart struct {
	Found    bool    `json:"found"`
	Amount   int64   `json:"amount"`
	Currency string  `json:"currency"`
	Attempt  int     `json:"attempt"`
	OpenURL  *string `json:"open_url"`
}

// startVoucherPay opens the Checkout session of a pending voucher, or reuses
// the open one, and returns the page to send the buyer to. ok is false when
// the voucher is not pending or Stripe or the database failed; the voucher
// then stays pending and is pruned later.
func startVoucherPay(keys stripeKeys, origin string, voucherID int64, token string) (pageURL string, ok bool) {
	var st voucherStart
	at := now()
	if err := dbJSON(voucherStartSQL, &st, voucherID, at.UTC().Format(time.RFC3339)); err != nil || !st.Found {
		return "", false
	}
	if st.OpenURL != nil && checkoutURLOK(*st.OpenURL) {
		return *st.OpenURL, true
	}
	back := origin + pathGifts + "?" + url.Values{qToken: {token}}.Encode()
	expires := at.Add(stripeMinLife + time.Minute)
	ref := strconv.FormatInt(voucherID, 10)
	dl := newDeadline(8 * time.Second)
	sid, pageURL, err := stripeCreateSession(keys, sessionIn{
		Mode: "payment", Kind: kindVoucher, Ref: ref, Amount: st.Amount, Currency: st.Currency, Label: "Gift voucher",
		Success: back, Cancel: back, ExpiresAt: expires, Idem: idemKey(kindVoucher, voucherID, st.Attempt),
	}, dl)
	if err != nil || !checkoutURLOK(pageURL) {
		return "", false
	}
	if err := dbExec(recordVoucherSessionSQL, voucherID, sid, pageURL, expires.UTC().Format(time.RFC3339), st.Amount, st.Currency); err != nil {
		_ = stripeExpireSession(keys, sid, dl)
		return "", false
	}
	return pageURL, true
}
