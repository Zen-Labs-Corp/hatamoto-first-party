package main

import (
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// maxVoucherNote is the longest message on a voucher, in runes.
const maxVoucherNote = 300

// voucherListSQL lists the newest vouchers, filtered by a fragment of the
// code, a name or an address. $1 the lower-cased fragment ("" = all), $2 a
// voucher id whose ledger is added (0 = none). The secret is never selected.
const voucherListSQL = `SELECT jsonb_build_object(
 'vouchers', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', x.id, 'code', x.code, 'status', x.status, 'currency', x.currency,
     'amount', x.amount_cents, 'balance', x.balance_cents, 'service_name', x.service_name, 'buyer_name', x.buyer_name,
     'buyer_email', x.buyer_email, 'to_name', x.to_name, 'to_email', x.to_email, 'send_on', x.send_on, 'expires_on', x.expires_on,
     'sold_by', x.sold_by, 'created_at', x.created_at) ORDER BY x.id DESC)
   FROM (SELECT * FROM sbk_vouchers v
     WHERE $1::text = '' OR position($1::text IN lower(v.code || ' ' || replace(v.code, '-', '') || ' ' || v.buyer_name || ' ' || v.buyer_email
       || ' ' || v.to_name || ' ' || v.to_email)) > 0
     ORDER BY v.id DESC LIMIT 200) x), '[]'::jsonb),
 'ledger', COALESCE((SELECT jsonb_agg(jsonb_build_object('delta', l.delta_cents, 'reason', l.reason, 'by_role', l.by_role,
     'booking_id', l.booking_id, 'created_at', l.created_at) ORDER BY l.id DESC)
   FROM sbk_voucher_ledger l WHERE l.voucher_id = $2::bigint), '[]'::jsonb))`

type voucherListRow struct {
	ID          int64     `json:"id"`
	Code        string    `json:"code"`
	Status      string    `json:"status"`
	Currency    string    `json:"currency"`
	Amount      int64     `json:"amount"`
	Balance     int64     `json:"balance"`
	ServiceName string    `json:"service_name"`
	BuyerName   string    `json:"buyer_name"`
	BuyerEmail  string    `json:"buyer_email"`
	ToName      string    `json:"to_name"`
	ToEmail     string    `json:"to_email"`
	SendOn      string    `json:"send_on"`
	ExpiresOn   string    `json:"expires_on"`
	SoldBy      string    `json:"sold_by"`
	CreatedAt   time.Time `json:"created_at"`
}

type voucherLedgerRow struct {
	Delta     int64     `json:"delta"`
	Reason    string    `json:"reason"`
	ByRole    string    `json:"by_role"`
	BookingID *int64    `json:"booking_id"`
	CreatedAt time.Time `json:"created_at"`
}

// serveVoucherList is GET /admin/vouchers?q=<fragment>&id=<n>: the newest 200
// vouchers, and with id the ledger of that voucher.
func serveVoucherList(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	q := ""
	if v := r.Query["q"]; len(v) > 0 {
		q = strings.ToLower(strings.TrimSpace(capRunes(v[0], 100)))
	}
	var id int64
	if v := r.Query["id"]; len(v) > 0 && v[0] != "" {
		n, err := strconv.ParseInt(v[0], 10, 64)
		if err != nil || n <= 0 {
			return failReply(http.StatusBadRequest, "bad id")
		}
		id = n
	}
	var out struct {
		Vouchers []voucherListRow   `json:"vouchers"`
		Ledger   []voucherLedgerRow `json:"ledger"`
	}
	if err := dbJSON(voucherListSQL, &out, q, id); err != nil {
		return unavailable()
	}
	if out.Vouchers == nil {
		out.Vouchers = []voucherListRow{}
	}
	if out.Ledger == nil {
		out.Ledger = []voucherLedgerRow{}
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "vouchers": out.Vouchers, "ledger": out.Ledger})
}

// voucherSellRow is the row of {"op":"sell","row":{...}}. amount is in minor
// units; method is how it was paid at the desk.
type voucherSellRow struct {
	Amount     int64  `json:"amount"`
	ServiceID  string `json:"service_id"`
	BuyerName  string `json:"buyer_name"`
	BuyerEmail string `json:"buyer_email"`
	ToName     string `json:"to_name"`
	ToEmail    string `json:"to_email"`
	Message    string `json:"message"`
	SendOn     string `json:"send_on"`
	Method     string `json:"method"`
}

// sellVoucherSQL writes a voucher bought at the desk: active at once, its
// sale ledger row, the desk payment, the audit row and the mails for the
// addresses given, in one statement. $1 code, $2 service id ("" = none),
// $3 secret, $4 currency, $5 amount, $6 buyer name, $7 buyer email, $8 to
// name, $9 to email, $10 message, $11 send on, $12 expires on, $13 role,
// $14 method, $15 gift mail time. It answers the new id, or null when the
// service does not exist.
const sellVoucherSQL = `WITH s AS (SELECT service_id, name FROM sbk_services WHERE service_id = $2::text),
 ok AS (SELECT 1 AS one WHERE $2::text = '' OR EXISTS (SELECT 1 FROM s)),
 v AS (INSERT INTO sbk_vouchers (code, secret, status, currency, amount_cents, balance_cents, service_id, service_name, buyer_name, buyer_email,
     to_name, to_email, message, send_on, expires_on, sold_by, activated_at)
   SELECT $1::text, $3::text, 'active', $4::text, $5::bigint, $5::bigint, (SELECT service_id FROM s), COALESCE((SELECT name FROM s), ''),
     $6::text, $7::text, $8::text, $9::text, $10::text, $11::date, $12::date, $13::text, now() FROM ok RETURNING id),
 l AS (INSERT INTO sbk_voucher_ledger (voucher_id, delta_cents, reason, by_role) SELECT id, $5::bigint, 'sale', $13::text FROM v RETURNING 1),
 p AS (INSERT INTO sbk_payments (voucher_id, kind, method, amount_cents, currency, status)
   SELECT id, 'desk', $14::text, $5::bigint, $4::text, 'paid' FROM v RETURNING 1),
 a AS (INSERT INTO sbk_audit (actor_role, action, voucher_id) SELECT $13::text, 'voucher_sell', id FROM v RETURNING 1),
 m AS (INSERT INTO sbk_mail_queue (kind, ref, to_email, send_after)
   SELECT 'voucher_receipt', id::text, $7::text, now() FROM v WHERE $7::text <> ''
   UNION ALL SELECT 'voucher_gift', id::text, $9::text, $15::timestamptz FROM v WHERE $9::text <> ''
   ON CONFLICT ON CONSTRAINT sbk_mail_queue_kind_ref_key DO NOTHING RETURNING 1)
SELECT jsonb_build_object('id', (SELECT id FROM v))`

// validVoucherText accepts a message of at most max runes; line breaks are fine.
func validVoucherText(s string, max int) bool {
	if utf8.RuneCountInString(s) > max || !utf8.ValidString(s) {
		return false
	}
	return strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\n' }) < 0
}

// optName accepts an empty name or a valid one.
func optName(s string, max int) bool { return s == "" || validName(s, max) }

// voucherAmountOK: a listed amount, or any amount within the bounds.
func voucherAmountOK(set settings, amount int64) bool {
	lo, hi := set.voucherBoundsMinor()
	if amount >= lo && amount <= hi {
		return true
	}
	for _, a := range set.voucherAmountsMinor() {
		if a == amount {
			return true
		}
	}
	return false
}

// giftMailTime is when the gift mail may go: 08:00 on send_on in the site's
// zone, or now when that is not in the future.
func giftMailTime(sendOn time.Time, set settings, at time.Time) time.Time {
	if t := localInstant(sendOn, 480, set.Loc); t.After(at) {
		return t.UTC()
	}
	return at.UTC()
}

// serveVoucherSell is POST /admin/vouchers with {"op":"sell","row":{...}}.
func serveVoucherSell(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	var b opBody[voucherSellRow]
	if msg := decodeBody(r, &b); msg != "" || b.Op != "sell" {
		return failReply(http.StatusBadRequest, "op is sell")
	}
	in := b.Row
	in.BuyerName, in.ToName = strings.TrimSpace(in.BuyerName), strings.TrimSpace(in.ToName)
	in.BuyerEmail, in.ToEmail = strings.TrimSpace(in.BuyerEmail), strings.TrimSpace(in.ToEmail)
	in.Message = strings.TrimSpace(in.Message)
	switch {
	case in.Method != "cash" && in.Method != "card":
		return failReply(http.StatusBadRequest, "method is cash or card")
	case !optName(in.BuyerName, 100) || !optName(in.ToName, 100):
		return failReply(http.StatusBadRequest, "check the names")
	case !validEmail(in.BuyerEmail) || !validEmail(in.ToEmail):
		return failReply(http.StatusBadRequest, "check the email addresses")
	case !validVoucherText(in.Message, maxVoucherNote):
		return failReply(http.StatusBadRequest, "the message is too long")
	case len(in.ServiceID) > 64:
		return failReply(http.StatusBadRequest, "service not found")
	}
	set, bad := loadWriteSettings()
	if bad != nil {
		return *bad
	}
	if !voucherAmountOK(set, in.Amount) {
		return failReply(http.StatusBadRequest, "the amount is outside what vouchers may be sold for")
	}
	at := now()
	local := at.In(set.Loc)
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC) // the site's date
	sendOn := today
	if in.SendOn != "" {
		d, ok := parseDate(in.SendOn)
		if !ok || d.Before(today) || d.After(today.AddDate(0, 0, 365)) {
			return failReply(http.StatusBadRequest, "the send date is not within the next year")
		}
		sendOn = d
	}
	expires := today.AddDate(0, int(set.VoucherValidityMonths), 0)
	secret, err := newCode()
	if err != nil {
		return unavailable()
	}
	var out struct {
		ID *int64 `json:"id"`
	}
	var code string
	for try := 0; try < 5; try++ {
		if code, err = newVoucherCode(set.VoucherPrefix); err != nil {
			return unavailable()
		}
		out.ID = nil
		err = dbJSON(sellVoucherSQL, &out, code, in.ServiceID, secret, set.Currency, in.Amount, in.BuyerName, in.BuyerEmail,
			in.ToName, in.ToEmail, in.Message, sendOn.Format(dateLayout), expires.Format(dateLayout), r.User.Role, in.Method,
			giftMailTime(sendOn, set, at).Format("2006-01-02T15:04:05Z"))
		if !isVoucherCodeTaken(err) {
			break
		}
	}
	if err != nil {
		return unavailable()
	}
	if out.ID == nil {
		return failReply(http.StatusNotFound, "service not found")
	}
	viewURL := ""
	if origin := siteOrigin(); origin != "" {
		if key, err := hmacSecret(); err == nil {
			viewURL = origin + pathVoucher + "?t=" + signCode(key, kindVoucher, secret)
		}
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "id": *out.ID, "code": code, "view_url": viewURL})
}

// voucherRedeemRow is the row of {"op":"redeem","row":{...}}.
type voucherRedeemRow struct {
	Cents     int64 `json:"cents"`
	BookingID int64 `json:"booking_id"`
}

// serveVoucherRedeem is POST /admin/vouchers/{id}/redeem: staff take cents
// off a voucher. A refusal answers 409 with one word (void, expired,
// currency or short); an unknown voucher 404.
func serveVoucherRedeem(r sdk.HTTPRequest) sdk.HTTPResponse {
	if r.User == nil {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return failReply(http.StatusNotFound, "not found")
	}
	var b opBody[voucherRedeemRow]
	if msg := decodeBody(r, &b); msg != "" || b.Op != "redeem" || b.Row.Cents <= 0 || b.Row.BookingID < 0 {
		return failReply(http.StatusBadRequest, "op is redeem, with an amount above zero")
	}
	out, err := redeemVoucher(redeemIn{VoucherID: id, Cents: b.Row.Cents, BookingID: b.Row.BookingID, Role: r.User.Role})
	switch {
	case hostMessageHas(err, "violates foreign key"):
		return failReply(http.StatusBadRequest, "booking not found")
	case err != nil:
		return unavailable()
	case out.Spent:
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "balance": out.Balance})
	case out.Why == "unknown":
		return failReply(http.StatusNotFound, "not found")
	case out.Why == "amount":
		return failReply(http.StatusBadRequest, "op is redeem, with an amount above zero")
	}
	return failReply(http.StatusConflict, out.Why)
}
