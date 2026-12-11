package main

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const (
	// maxPendingVouchers is how many vouchers may be started on the whole site
	// in one hour, paid or not.
	maxPendingVouchers = 20
	// maxGiftsPerRecipient is how many vouchers one address may be sent per
	// site-local day.
	maxGiftsPerRecipient = 3
)

// insertPendingVoucherSQL writes a voucher bought online, pending until the
// paid event. It writes nothing (null id) when the site already started
// maxPendingVouchers unpaid online vouchers in the last hour (paid, void and
// desk-sold ones do not count) or the recipient already has
// maxGiftsPerRecipient today. created_at comes from the Go clock so the
// windows and the prune use one clock. $1 code, $2 secret, $3 form token
// hash, $4 currency, $5 amount, $6 service id ("" = none), $7 service name,
// $8 buyer name, $9 buyer email, $10 to name, $11 to email, $12 message,
// $13 send on, $14 expires on, $15 now, $16 start of the site-local day,
// $17 and $18 the two caps. busy is true when the site cap, not the recipient
// cap, refused it.
const insertPendingVoucherSQL = `WITH ok AS (SELECT 1 AS one WHERE
   (SELECT count(*) FROM sbk_vouchers WHERE status = 'pending' AND sold_by = 'online' AND created_at > $15::timestamptz - interval '1 hour') < $17::bigint
   AND ($11::text = '' OR (SELECT count(*) FROM sbk_vouchers WHERE lower(to_email) = lower($11::text) AND created_at >= $16::timestamptz) < $18::bigint)),
 v AS (INSERT INTO sbk_vouchers (code, secret, form_token_hash, status, currency, amount_cents, service_id, service_name, buyer_name,
     buyer_email, to_name, to_email, message, send_on, expires_on, sold_by, created_at, updated_at)
   SELECT $1::text, $2::text, $3::text, 'pending', $4::text, $5::bigint, NULLIF($6::text, ''), $7::text, $8::text, $9::text, $10::text,
     $11::text, $12::text, $13::date, $14::date, 'online', $15::timestamptz, $15::timestamptz FROM ok RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM v), 'busy',
 (SELECT count(*) FROM sbk_vouchers WHERE status = 'pending' AND sold_by = 'online' AND created_at > $15::timestamptz - interval '1 hour') >= $17::bigint)`

// voucherSecretByFormSQL finds the voucher a form token already made.
const voucherSecretByFormSQL = `SELECT jsonb_build_object('secret', (SELECT secret FROM sbk_vouchers WHERE form_token_hash = $1::text))`

// voucherServiceSQL reads a service a voucher may be bought for: active, online
// and priced. $1 the service id.
const voucherServiceSQL = `SELECT jsonb_build_object('name', (SELECT name FROM sbk_services
   WHERE service_id = $1::text AND active AND bookable_online AND price_from_cents > 0),
 'price', (SELECT price_from_cents FROM sbk_services WHERE service_id = $1::text AND active AND bookable_online AND price_from_cents > 0))`

// parseAmountText reads a decimal amount in whole currency units ("50",
// "12.50") as minor units. It accepts digits and at most one point, with no
// more decimals than the currency has.
func parseAmountText(s, cur string) (int64, bool) {
	whole, frac, _ := strings.Cut(s, ".")
	exp := currencyExp(cur)
	if whole == "" || len(whole) > 7 || len(frac) > exp || strings.Trim(whole+frac, "0123456789") != "" {
		return 0, false
	}
	frac += strings.Repeat("0", exp-len(frac))
	n, err := strconv.ParseInt(whole+frac, 10, 64)
	return n, err == nil
}

// voucherBuyBack redirects to the buy page with a notice.
func voucherBuyBack(step string) sdk.HTTPResponse {
	return see303(pathGifts, url.Values{qStep: {step}})
}

// voucherView redirects to the buy page of the voucher with this secret.
func voucherView(key []byte, secret, step string) sdk.HTTPResponse {
	q := url.Values{qToken: {signCode(key, kindVoucher, secret)}}
	if step != "" {
		q.Set(qStep, step)
	}
	return see303(pathGifts, q)
}

// serveVoucherBuy is POST /vouchers/buy: a visitor buys a gift voucher. It
// stores a pending voucher, opens a Checkout session for its amount and sends
// the visitor to the buy page, which links to Stripe. Nothing is active, and
// no mail is sent, before the paid event.
func serveVoucherBuy(r sdk.HTTPRequest) sdk.HTTPResponse {
	origin := siteOrigin()
	if origin == "" {
		return formError(http.StatusServiceUnavailable)
	}
	v, status := parseForm(r, origin)
	if status != 0 {
		return formError(status)
	}
	if v.Get("website") != "" { // a bot: no signal
		return voucherBuyBack(stepFix)
	}
	key, err := hmacSecret()
	if err != nil {
		return formError(http.StatusServiceUnavailable)
	}
	ft := v.Get("ft")
	if !tokenFresh(key, ft) {
		return voucherBuyBack(stepExpired)
	}
	set, bad := loadWriteSettings()
	if bad != nil {
		return formError(http.StatusServiceUnavailable)
	}
	keys := loadStripeKeys()
	if !keys.ready() {
		return voucherBuyBack(stepCall)
	}

	amount, serviceID, serviceName := int64(0), "", ""
	// One radio group picks the kind: "service" takes the treatment, a number or
	// "other" takes the amount and ignores the treatment, and no choice with a
	// treatment selected (a ?service= link) takes the treatment.
	choice, id := formValue(v, "amount"), formValue(v, "service")
	if choice == "service" || (choice == "" && id != "") {
		if id == "" {
			return voucherBuyBack(stepAmount)
		}
		var svc struct {
			Name  *string `json:"name"`
			Price int64   `json:"price"`
		}
		if !serviceIDPattern.MatchString(id) {
			return voucherBuyBack(stepFix)
		}
		if err := dbJSON(voucherServiceSQL, &svc, id); err != nil {
			return formError(http.StatusServiceUnavailable)
		}
		if svc.Name == nil {
			return voucherBuyBack(stepFix)
		}
		amount, serviceID, serviceName = svc.Price, id, *svc.Name
	} else {
		text := choice
		custom := text == "other"
		if custom {
			text = formValue(v, "custom")
		}
		var ok bool
		if amount, ok = parseAmountText(text, set.Currency); !ok || !voucherAmountChosen(set, amount, custom) {
			return voucherBuyBack(stepAmount)
		}
	}
	if amount < stripeMinMinor(set.Currency) || amount > maxTotalCents {
		return voucherBuyBack(stepAmount)
	}

	buyerName, buyerEmail := formValue(v, "buyer_name"), formValue(v, "buyer_email")
	toName, toEmail := formValue(v, "to_name"), formValue(v, "to_email")
	message := strings.TrimSpace(v.Get("message"))
	if !validName(buyerName, 100) || buyerEmail == "" || !validEmail(buyerEmail) || !optName(toName, 100) || !validEmail(toEmail) ||
		!validVoucherText(message, maxVoucherNote) {
		return voucherBuyBack(stepFix)
	}
	at := now()
	local := at.In(set.Loc)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC) // the site's date
	sendOn := today
	if text := formValue(v, "send_on"); text != "" {
		d, ok := parseDate(text)
		if !ok || d.Before(today) || d.After(today.AddDate(0, 0, 365)) {
			return voucherBuyBack(stepFix)
		}
		sendOn = d
	}
	expires := today.AddDate(0, int(set.VoucherValidityMonths), 0)
	dayStart := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, set.Loc).UTC()
	secret, err := newCode()
	if err != nil {
		return formError(http.StatusServiceUnavailable)
	}

	var out struct {
		ID   *int64 `json:"id"`
		Busy bool   `json:"busy"`
	}
	for try := 0; try < 5; try++ {
		code, err := newVoucherCode(set.VoucherPrefix)
		if err != nil {
			return formError(http.StatusServiceUnavailable)
		}
		out.ID, out.Busy = nil, false
		err = dbJSON(insertPendingVoucherSQL, &out, code, secret, hashSecret(ft), set.Currency, amount, serviceID, serviceName,
			buyerName, buyerEmail, toName, toEmail, message, sendOn.Format(dateLayout), expires.Format(dateLayout),
			at.UTC().Format(time.RFC3339), dayStart.Format(time.RFC3339), maxPendingVouchers, maxGiftsPerRecipient)
		switch {
		case isVoucherCodeTaken(err):
			continue
		case isVoucherFormUsed(err): // one voucher per page view
			var seen struct {
				Secret *string `json:"secret"`
			}
			if dbJSON(voucherSecretByFormSQL, &seen, hashSecret(ft)) == nil && seen.Secret != nil {
				return voucherView(key, *seen.Secret, "")
			}
			return voucherBuyBack(stepUsed)
		case err != nil:
			return formError(http.StatusServiceUnavailable)
		}
		break
	}
	if out.ID == nil {
		if out.Busy {
			return voucherBuyBack(stepBusy)
		}
		return voucherBuyBack(stepRecipient)
	}
	if _, ok := startVoucherPay(keys, origin, *out.ID, signCode(key, kindVoucher, secret)); !ok {
		return voucherView(key, secret, stepPayFail)
	}
	return voucherView(key, secret, "")
}

// voucherAmountChosen: the amount picked from the list, or typed in and within
// the bounds.
func voucherAmountChosen(set settings, amount int64, custom bool) bool {
	if custom {
		lo, hi := set.voucherBoundsMinor()
		return amount >= lo && amount <= hi
	}
	return slices.Contains(set.voucherAmountsMinor(), amount)
}
