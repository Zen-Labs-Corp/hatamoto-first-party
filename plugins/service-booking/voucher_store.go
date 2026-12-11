package main

import (
	"errors"
	"strings"

	"hatamoto.dev/sdk"
)

// spendSQL takes cents off a voucher in one conditional statement: the UPDATE
// is the spend (balance, status, expiry and currency are checked in its WHERE,
// so of two racing spends the second finds the new balance and updates
// nothing), the ledger row and the audit row follow from its result. The
// answer says what happened; "why" is read beside the spend and never decides
// it. $1 voucher id, $2 cents, $3 the site-local day (YYYY-MM-DD), $4 the
// currency, $5 the booking id (0 = none), $6 the actor's role. Client spends
// are audited by the booking itself, so only staff roles write an audit row.
const spendSQL = `WITH v0 AS (SELECT id, status, balance_cents, expires_on, currency FROM sbk_vouchers WHERE id = $1::bigint),
 u AS (UPDATE sbk_vouchers SET balance_cents = balance_cents - $2::bigint, updated_at = now()
   WHERE id = $1::bigint AND $2::bigint > 0 AND status = 'active' AND balance_cents >= $2::bigint AND expires_on >= $3::date AND currency = $4::text
   RETURNING id, balance_cents),
 l AS (INSERT INTO sbk_voucher_ledger (voucher_id, booking_id, delta_cents, reason, by_role)
   SELECT id, NULLIF($5::bigint, 0), -$2::bigint, 'redeem', $6::text FROM u RETURNING id),
 a AS (INSERT INTO sbk_audit (actor_role, action, booking_id, voucher_id)
   SELECT $6::text, 'voucher_redeem', NULLIF($5::bigint, 0), $1::bigint FROM l WHERE $6::text <> 'client' RETURNING 1)
SELECT jsonb_build_object('spent', (SELECT count(*) FROM l), 'balance', COALESCE((SELECT balance_cents FROM u), (SELECT balance_cents FROM v0)),
  'expires_on', (SELECT expires_on FROM v0),
  'why', CASE WHEN EXISTS (SELECT 1 FROM u) THEN '' WHEN NOT EXISTS (SELECT 1 FROM v0) THEN 'unknown'
    WHEN (SELECT status FROM v0) <> 'active' THEN 'void' WHEN (SELECT expires_on FROM v0) < $3::date THEN 'expired'
    WHEN (SELECT currency FROM v0) <> $4::text THEN 'currency' ELSE 'short' END)`

// voucherColumns is one voucher as the lookups answer it (never the secret).
const voucherColumns = `jsonb_build_object('id', id, 'code', code, 'status', status, 'currency', currency, 'amount', amount_cents,
  'balance', balance_cents, 'service_name', service_name, 'buyer_name', buyer_name, 'to_name', to_name, 'send_on', send_on, 'expires_on', expires_on)`

// voucherByCodeSQL answers the voucher with the normalised code $1, or else the
// one with $2 (the same code with the site prefix), or null.
const voucherByCodeSQL = `SELECT COALESCE((SELECT ` + voucherColumns + ` FROM sbk_vouchers WHERE code IN ($1::text, $2::text)
  ORDER BY (code = $1::text) DESC LIMIT 1), 'null'::jsonb)`

// voucherBySecretSQL answers the voucher with the view secret $1, or null.
const voucherBySecretSQL = `SELECT COALESCE((SELECT ` + voucherColumns + ` FROM sbk_vouchers WHERE secret = $1::text), 'null'::jsonb)`

// voucherBalanceSQL reads the balance of voucher $1 (-1 when it is gone).
const voucherBalanceSQL = `SELECT jsonb_build_object('balance', COALESCE((SELECT balance_cents FROM sbk_vouchers WHERE id = $1::bigint), -1))`

// voucherRow is what voucherByCodeSQL and voucherBySecretSQL answer.
type voucherRow struct {
	ID          int64  `json:"id"`
	Code        string `json:"code"`
	Status      string `json:"status"`
	Currency    string `json:"currency"`
	Amount      int64  `json:"amount"`
	Balance     int64  `json:"balance"`
	ServiceName string `json:"service_name"`
	BuyerName   string `json:"buyer_name"`
	ToName      string `json:"to_name"`
	SendOn      string `json:"send_on"`
	ExpiresOn   string `json:"expires_on"`
}

type redeemIn struct {
	VoucherID int64  // the voucher; 0 = look it up by Code
	Code      string // as typed; used when VoucherID is 0
	Cents     int64
	BookingID int64 // 0 = none
	Role      string
}

type redeemOut struct {
	Spent     bool
	Balance   int64  // after the spend, or what is left when it was refused
	Why       string // "" when spent, else unknown, void, expired, currency, short or amount
	ExpiresOn string
}

// voucherIDByCode answers the id of the voucher a typed code names, 0 when
// there is none.
func voucherIDByCode(typed, prefix string) (int64, error) {
	code, prefixed, ok := normalizeTypedCode(typed, prefix)
	if !ok {
		return 0, nil
	}
	var v *voucherRow
	if err := dbJSON(voucherByCodeSQL, &v, code, prefixed); err != nil || v == nil {
		return 0, err
	}
	return v.ID, nil
}

// redeemVoucher spends in.Cents of a voucher. It is the one way staff take
// value off a voucher (the admin route calls it, and so can the front desk).
// A refusal is an answer, not an error; err is a host or settings failure.
func redeemVoucher(in redeemIn) (redeemOut, error) {
	if in.Cents <= 0 {
		return redeemOut{Why: "amount"}, nil
	}
	set, err := loadSettingsStrict()
	if err != nil {
		return redeemOut{}, err
	}
	if in.VoucherID == 0 {
		id, err := voucherIDByCode(in.Code, set.VoucherPrefix)
		if err != nil {
			return redeemOut{}, err
		}
		if id == 0 {
			return redeemOut{Why: "unknown"}, nil
		}
		in.VoucherID = id
	}
	var res struct {
		Spent     int64  `json:"spent"`
		Balance   int64  `json:"balance"`
		ExpiresOn string `json:"expires_on"`
		Why       string `json:"why"`
	}
	today := now().In(set.Loc).Format(dateLayout)
	if err := dbJSON(spendSQL, &res, in.VoucherID, in.Cents, today, set.Currency, in.BookingID, in.Role); err != nil {
		return redeemOut{}, err
	}
	out := redeemOut{Spent: res.Spent == 1, Balance: res.Balance, Why: res.Why, ExpiresOn: res.ExpiresOn}
	if !out.Spent && out.Why == "short" {
		// The refusal was read from the statement's snapshot: a spend that
		// won the race a moment before is not in it. Report the real balance.
		var bal struct {
			Balance int64 `json:"balance"`
		}
		if err := dbJSON(voucherBalanceSQL, &bal, in.VoucherID); err == nil && bal.Balance >= 0 {
			out.Balance = bal.Balance
		}
	}
	return out, nil
}

// isVoucherCodeTaken reports a second voucher with the same code.
func isVoucherCodeTaken(err error) bool { return violates(err, "sbk_vouchers_code_key") }

// isVoucherFormUsed reports a second voucher with the same buy-form token.
func isVoucherFormUsed(err error) bool { return violates(err, "sbk_vouchers_form_token_key") }

func violates(err error, constraint string) bool {
	var he *sdk.HostError
	return errors.As(err, &he) && he.Code == sdk.ErrInvalidArgument && strings.Contains(he.Message, constraint)
}
