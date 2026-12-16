package main

import (
	"net/http"
	"net/url"
	"strings"

	"hatamoto.dev/sdk"
)

func init() {
	adminRoute("POST /admin/giftcards", serveGiftIssue)
	adminRoute("POST /admin/giftcards/{id}/adjust", serveGiftAdjust)
	adminRoute("POST /admin/giftcards/{id}/void", serveGiftVoid)
}

// issueDeskGiftSQL stores a money card sold at the desk, active at once, with
// its issue ledger line, in one statement: $1 currency, $2 amount, $3 prefix,
// $4 code tail, $5 code hash, $6 token hash, $7 recipient name, $8 recipient
// email, $9 message, $10 months of validity, $11 the owner's user id, $12
// reason. The delivery time stays at infinity until the sealed pair is
// attached, so the mail cron cannot pick the card up without it. It answers
// the new id.
const issueDeskGiftSQL = `WITH c AS (INSERT INTO tb_gift_cards (kind, state, source, currency, amount_cents, balance_cents, prefix, code_tail, code_hash, token_hash,
   recipient_name, recipient_email, message, send_at, paid_at, valid_until)
  VALUES ('money', 'active', 'desk', $1::text, $2::bigint, $2::bigint, $3::text, $4::text, $5::text, $6::text,
   NULLIF($7::text, ''), NULLIF($8::text, ''), NULLIF($9::text, ''), 'infinity'::timestamptz, now(), now() + make_interval(months => $10::int))
  RETURNING id, balance_cents),
l AS (INSERT INTO tb_gift_ledger (card_id, kind, amount_cents, balance_after, by_role, by_user, reason)
  SELECT id, 'issue', balance_cents, balance_cents, 'owner', $11::text, $12::text FROM c RETURNING id)
SELECT to_jsonb(id) FROM c`

// attachDeskSealedSQL keeps the sealed pair of the desk card $1 and sets its
// delivery time $3 (now when there is no date).
const attachDeskSealedSQL = `UPDATE tb_gift_cards SET secret_sealed = $2::text, send_at = $3::timestamptz
 WHERE id = $1::bigint AND source = 'desk' AND secret_sealed IS NULL`

// giftCurrencySQL answers the currency of card $1, JSON null for none.
const giftCurrencySQL = `SELECT COALESCE((SELECT to_jsonb(currency) FROM tb_gift_cards WHERE id = $1::bigint), 'null'::jsonb)`

// errNoSiteAddress is the desk refusal to issue a card before the site address
// and the Reserve page exist; the admin page words it for the owner.
const errNoSiteAddress = "no site address"

// serveGiftIssue is POST /admin/giftcards: the owner issues a money card at
// the desk. The answer is the only one besides the card page that carries the
// full code, so the owner can hand it over. The code is never logged.
func serveGiftIssue(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !isOwner(r.User) {
		return forbidden()
	}
	var in struct {
		Amount         string `json:"amount"`
		RecipientName  string `json:"recipient_name"`
		RecipientEmail string `json:"recipient_email"`
		Message        string `json:"message"`
		SendOn         string `json:"send_on"`
		Reason         string `json:"reason"`
	}
	if !decodeBody(r, &in) {
		return badRequest()
	}
	in.Amount, in.RecipientName, in.RecipientEmail = strings.TrimSpace(in.Amount), strings.TrimSpace(in.RecipientName), strings.TrimSpace(in.RecipientEmail)
	in.Message, in.SendOn, in.Reason = strings.TrimSpace(in.Message), strings.TrimSpace(in.SendOn), strings.TrimSpace(in.Reason)
	s, err := readGiftSettings()
	if err != nil {
		logStep("gift issue", err)
		return unavailable()
	}
	cents, ok := toMinor(in.Amount, s.Currency)
	if !ok || cents < 1 {
		return badRequest()
	}
	if (in.RecipientName != "" && !validText(in.RecipientName, 100)) || (in.Reason != "" && !validText(in.Reason, 200)) ||
		len([]rune(in.Message)) > giftMessageRunes {
		return badRequest()
	}
	if in.RecipientEmail != "" {
		if in.RecipientEmail, ok = giftEmail(in.RecipientEmail); !ok {
			return badRequest()
		}
	}
	sendAt, bad := giftSendAt(in.SendOn, s)
	if bad != "" {
		return badRequest()
	}
	origin := siteOrigin()
	if origin == "" {
		return failReply(http.StatusServiceUnavailable, errNoSiteAddress)
	}
	key, kerr := hmacKey()
	if kerr != nil {
		return unavailable()
	}
	tok, err := newSecret()
	if err != nil {
		return unavailable()
	}
	var id int64
	var body string
	for range giftCodeTries {
		if body, err = newGiftCode(); err != nil {
			return unavailable()
		}
		err = dbJSON(issueDeskGiftSQL, &id, s.Currency, cents, s.Prefix, body[len(body)-4:], codeHash(key, body), giftTokenHash(key, tok),
			in.RecipientName, in.RecipientEmail, in.Message, s.ValidityMonths, r.User.ID, in.Reason)
		if err == nil || !strings.Contains(err.Error(), "tb_gift_cards_code_key") {
			break
		}
	}
	if err != nil {
		logStep("gift issue", err)
		return unavailable()
	}
	code := formatCode(s.Prefix, body)
	sealed, err := sealGiftPair(id, tok, body)
	if err == nil {
		err = dbExec(attachDeskSealedSQL, id, sealed, sendAt)
	}
	if err != nil {
		// A card nobody can open must not stay usable.
		logStep("gift issue seal", err)
		if _, verr := void(id, "issue failed", "owner", r.User.ID); verr != nil {
			logStep("gift issue void", verr)
		}
		return unavailable()
	}
	return jsonReply(http.StatusOK, map[string]any{
		"ok": true, "id": id, "code": code, "link": origin + pathGiftCard + "?" + url.Values{"t": {tok}}.Encode(),
	})
}

// reasonOf reads a body that holds a reason of 1..200 characters.
func reasonOf(s string) (string, bool) {
	s = strings.TrimSpace(s)
	return s, validText(s, 200)
}

// serveGiftAdjust is POST /admin/giftcards/{id}/adjust: the owner adds or
// takes off a signed amount of a money card, with a reason.
func serveGiftAdjust(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !isOwner(r.User) {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	var in struct {
		Amount string `json:"amount"`
		Reason string `json:"reason"`
	}
	if !decodeBody(r, &in) {
		return badRequest()
	}
	reason, ok := reasonOf(in.Reason)
	if !ok {
		return badRequest()
	}
	amount := strings.TrimSpace(in.Amount)
	neg := strings.HasPrefix(amount, "-")
	amount = strings.TrimPrefix(strings.TrimPrefix(amount, "-"), "+")
	var cur *string
	if err := dbJSON(giftCurrencySQL, &cur, id); err != nil {
		logStep("gift adjust", err)
		return unavailable()
	}
	if cur == nil {
		return notFound()
	}
	cents, ok := toMinor(amount, *cur)
	if !ok || cents < 1 {
		return badRequest()
	}
	if neg {
		cents = -cents
	}
	left, ok, err := adjust(id, cents, reason, "owner", r.User.ID)
	if err != nil {
		logStep("gift adjust", err)
		return unavailable()
	}
	if !ok {
		return failReply(http.StatusConflict, "refused")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "left": left, "left_text": amountText(left, *cur)})
}

// serveGiftVoid is POST /admin/giftcards/{id}/void: the owner ends an active
// card, with a reason.
func serveGiftVoid(r sdk.HTTPRequest) sdk.HTTPResponse {
	if !isOwner(r.User) {
		return forbidden()
	}
	id, ok := pathID(r)
	if !ok {
		return notFound()
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if !decodeBody(r, &in) {
		return badRequest()
	}
	reason, ok := reasonOf(in.Reason)
	if !ok {
		return badRequest()
	}
	done, err := void(id, reason, "owner", r.User.ID)
	if err != nil {
		logStep("gift void", err)
		return unavailable()
	}
	if !done {
		return failReply(http.StatusConflict, "refused")
	}
	return jsonReply(http.StatusOK, map[string]any{"ok": true})
}
