package main

import (
	"net/http"
	"strings"

	"hatamoto.dev/sdk"
)

func init() {
	adminRoute("GET /admin/giftcards", serveGiftList)
	adminRoute("POST /admin/giftcards/check", serveGiftCheck)
	adminRoute("POST /admin/giftcards/redeem", serveGiftRedeem)
}

// serveGiftList is GET /admin/giftcards: the outstanding value and the newest
// cards (?q narrows to a code tail or a recipient name). ?format=csv answers
// the export as a download. No code and no address leave here.
func serveGiftList(r sdk.HTTPRequest) sdk.HTTPResponse {
	s, err := readEngineSettings()
	if err != nil {
		logStep("gift list", err)
		return unavailable()
	}
	q := ""
	if v := r.Query["q"]; len(v) > 0 {
		q = capRunes(v[0], 100)
	}
	csv := false
	if v := r.Query["format"]; len(v) > 0 {
		if v[0] != "csv" {
			return badRequest()
		}
		csv = true
	}
	limit := giftListDefault
	if csv {
		limit = giftExportMax
	}
	rows, err := giftList(limit, q, false)
	if err != nil {
		logStep("gift list", err)
		return unavailable()
	}
	if csv {
		return sdk.HTTPResponse{Status: http.StatusOK, Body: string(giftCSV(rows, s.Currency)), Headers: map[string]string{
			"Content-Type":        "text/csv; charset=utf-8",
			"Content-Disposition": "attachment; filename=gift-cards.csv",
			"Cache-Control":       "no-store",
		}}
	}
	out, err := liability()
	if err != nil {
		logStep("gift list", err)
		return unavailable()
	}
	if rows == nil {
		rows = []giftRow{}
	}
	return jsonReply(http.StatusOK, map[string]any{"outstanding": out, "currency": s.Currency, "cards": rows})
}

// staffCard finds the card a typed code belongs to. A pending card is not a
// card yet. It answers a reply when the request is to end here.
func staffCard(raw string) (c *giftCard, hash string, res *sdk.HTTPResponse) {
	reply := func(r sdk.HTTPResponse) (*giftCard, string, *sdk.HTTPResponse) { return nil, "", &r }
	body := normaliseCode(raw)
	if body == "" {
		return reply(failReply(http.StatusNotFound, "not_found"))
	}
	key, err := hmacKey()
	if err != nil {
		logStep("gift staff", err)
		return reply(unavailable())
	}
	hash = codeHash(key, body)
	if c, err = cardByCode(hash); err != nil {
		logStep("gift staff", err)
		return reply(unavailable())
	}
	if c == nil || c.State == "pending" {
		return reply(failReply(http.StatusNotFound, "not_found"))
	}
	return c, hash, nil
}

// serveGiftCheck is POST /admin/giftcards/check: what a code is worth now.
func serveGiftCheck(r sdk.HTTPRequest) sdk.HTTPResponse {
	var in struct {
		Code string `json:"code"`
	}
	if !decodeBody(r, &in) {
		return badRequest()
	}
	c, _, res := staffCard(in.Code)
	if res != nil {
		return *res
	}
	return jsonReply(http.StatusOK, map[string]any{
		"ok": true, "id": c.ID, "tail": c.Tail, "kind": c.Kind, "state": c.State, "balance": c.Balance,
		"balance_text": amountText(c.Balance, c.Currency), "uses_left": c.UsesLeft, "experience": c.Experience, "party": c.Party,
		"valid_until": c.ValidUntil, "expired": c.Expired(now()), "currency": c.Currency,
	})
}

// refusal names why a change was refused, from the card as it is now.
func refusal(c *giftCard) string {
	switch {
	case c.State == "void":
		return "void"
	case c.Expired(now()):
		return "expired"
	}
	return "insufficient"
}

// serveGiftRedeem is POST /admin/giftcards/redeem: take {"amount"} off a
// money card or, with {"use":true}, spend an experience card. The amount is a
// decimal string in the card's currency. The code is read from the body only
// and never logged.
func serveGiftRedeem(r sdk.HTTPRequest) sdk.HTTPResponse {
	var in struct {
		Code   string `json:"code"`
		Amount string `json:"amount"`
		Use    bool   `json:"use"`
	}
	if !decodeBody(r, &in) || in.Use == (in.Amount != "") {
		return badRequest()
	}
	c, hash, res := staffCard(in.Code)
	if res != nil {
		return *res
	}
	if in.Use != (c.Kind == "experience") {
		return badRequest()
	}
	role, user := r.User.Role, r.User.ID
	if in.Use {
		party, exp, ok, err := useCard(hash, 0, role, user)
		if err != nil {
			logStep("gift use", err)
			return unavailable()
		}
		if !ok {
			return redeemRefused(hash)
		}
		return jsonReply(http.StatusOK, map[string]any{"ok": true, "experience": exp, "party": party})
	}
	cents, ok := toMinor(strings.TrimSpace(in.Amount), c.Currency)
	if !ok || cents < 1 {
		return badRequest()
	}
	left, ok, err := redeem(hash, cents, 0, role, user)
	if err != nil {
		logStep("gift redeem", err)
		return unavailable()
	}
	if !ok {
		return redeemRefused(hash)
	}
	return jsonReply(http.StatusOK, map[string]any{
		"ok": true, "left": left, "left_text": amountText(left, c.Currency),
		"message": "Done. " + amountText(left, c.Currency) + " left.",
	})
}

// redeemRefused answers 409 with the reason, read from the card again.
func redeemRefused(hash string) sdk.HTTPResponse {
	c, err := cardByCode(hash)
	if err != nil {
		logStep("gift staff", err)
		return unavailable()
	}
	if c == nil {
		return failReply(http.StatusNotFound, "not_found")
	}
	return failReply(http.StatusConflict, refusal(c))
}
