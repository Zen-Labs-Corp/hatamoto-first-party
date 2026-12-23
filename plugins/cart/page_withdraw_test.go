package main

import (
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const withdrawRow = `{"id":3,"requested_at":"2026-12-15T14:03:00Z","status":"received","lines":[{"pos":1,"qty":1}]}`

// withdrawHost is a paid order of a DE shop; row is the stored withdrawal ("" none).
func withdrawHost(t *testing.T, mods map[string]any, row string) *coHostT {
	m := map[string]any{"paid_at": "2026-12-28T10:00:00Z"}
	for k, v := range mods {
		m[k] = v
	}
	h := orderHost(t, orderJSON(m))
	h.settings = `{"currency":"GBP","order_prefix":"HL-","shop_country":"DE","return_address":"Returns, 9 <b>Dock</b> Road","stripe_secret_key":"` + coKey + `","stripe_webhook_secret":"` + coHook + `"}`
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlWithdrawalOf {
			if row == "" {
				return "null", nil
			}
			return row, nil
		}
		return inner(c)
	}
	return h
}

func withdrawHTML(t *testing.T, p sdk.PageContext) string {
	t.Helper()
	out := runFilter(t, p)
	if len(out.Blocks) != 1 || out.Blocks[0].Type != secWithdraw {
		t.Fatalf("blocks = %+v", out.Blocks)
	}
	return renderSection(t, secWithdraw, out.Blocks[0].Content)
}

func TestPageWithdrawOfferGolden(t *testing.T) {
	withdrawHost(t, map[string]any{"status": "shipped", "shipped_at": "2026-12-30T12:00:00Z"}, "")
	out := runFilter(t, orderIn(testToken))
	if len(out.Blocks) != 2 || out.Blocks[0].Type != "cart_order" || out.Blocks[1].Type != secWithdraw || out.Blocks[1].ID != withdrawBlockID {
		t.Fatalf("blocks = %+v", out.Blocks)
	}
	html := renderSection(t, secWithdraw, out.Blocks[1].Content)
	wantAll(t, html, "Withdraw from this purchase", "You can withdraw until 20 Jan 2027 without giving a reason.",
		`href="/order?t=`+testToken+`&amp;w=confirm"`, "Withdraw from contract")
	golden(t, "cart_withdraw_offer", html)
}

func TestPageWithdrawOfferNoDateYet(t *testing.T) {
	withdrawHost(t, nil, "")
	out := runFilter(t, orderIn(testToken))
	html := renderSection(t, secWithdraw, out.Blocks[1].Content)
	wantAll(t, html, "You can withdraw without giving a reason.")
}

func TestPageWithdrawConfirmGolden(t *testing.T) {
	withdrawHost(t, map[string]any{
		"name": "Sam <b>Hill</b>", "email": "sam@example.test",
		"lines": []any{
			map[string]any{"pos": 1, "product_id": "p1", "name": "Waffle tea towel", "variant_label": "Moss", "unit_amount": 1400, "qty": 1},
			map[string]any{"pos": 2, "product_id": "p2", "name": "Gift <i>card</i>", "unit_amount": 750, "qty": 2, "no_withdrawal": true},
		}}, "")
	html := withdrawHTML(t, orderIn(testToken, "w", "confirm"))
	wantAll(t, html, `<input type="checkbox" name="line" value="1" checked> Waffle tea towel, Moss`,
		`<input type="checkbox" name="line" value="2" disabled> Gift &lt;i&gt;card&lt;/i&gt; × 2 (no right of withdrawal)`,
		"Sam &lt;b&gt;Hill&lt;/b&gt; · sam@example.test", `action="/p/cart/withdraw"`, `name="t" value="`+testToken+`"`)
	if strings.Contains(html, "<b>") || strings.Contains(html, "<i>") {
		t.Errorf("buyer text reached the page unescaped:\n%s", html)
	}
	golden(t, "cart_withdraw_confirm", html)
	wantAll(t, withdrawHTML(t, orderIn(testToken, "w", "pick")), "Choose at least one item you can withdraw.")
	wantAll(t, withdrawHTML(t, orderIn(testToken, "w", "error")), "Something went wrong. Please try again.")
}

func TestPageWithdrawReceiptGolden(t *testing.T) {
	withdrawHost(t, nil, withdrawRow)
	html := withdrawHTML(t, orderIn(testToken, "w", "done"))
	wantAll(t, html, "Withdrawal received", "We received your withdrawal on 15 Dec 2026 at 14:03 UTC.", "The same receipt is in your email.",
		"Please send the items back within 14 days to Returns, 9 &lt;b&gt;Dock&lt;/b&gt; Road.", "We refund within 14 days of receiving them, to your card.")
	golden(t, "cart_withdraw_receipt", html)
}

func TestPageWithdrawReceiptNoReturnAddress(t *testing.T) {
	h := withdrawHost(t, nil, withdrawRow)
	h.settings = `{"currency":"GBP","shop_country":"DE"}`
	wantAll(t, withdrawHTML(t, orderIn(testToken, "w", "done")), "We will email you the return address.")
}

func TestPageWithdrawReceiptTimeEqualsRow(t *testing.T) {
	var row withdrawal
	if err := jsonInto(withdrawRow, &row); err != nil {
		t.Fatal(err)
	}
	withdrawHost(t, nil, withdrawRow)
	wantAll(t, withdrawHTML(t, orderIn(testToken, "w", "done")), receiptTime(row.RequestedAt))
	// Without w the order page says the same time.
	out := runFilter(t, orderIn(testToken))
	html := renderSection(t, secWithdraw, out.Blocks[1].Content)
	wantAll(t, html, receiptTime(row.RequestedAt), "w=done")
}

func TestPageWithdrawDoneWithoutRowGoesBack(t *testing.T) {
	withdrawHost(t, nil, "")
	wantAll(t, withdrawHTML(t, orderIn(testToken, "w", "done")), "Confirm withdrawal")
}

func TestPageWithdrawGBNoBlock(t *testing.T) {
	h := withdrawHost(t, nil, "")
	h.settings = `{"currency":"GBP","order_prefix":"HL-"}`
	orderHTML(t, orderIn(testToken)) // exactly one cart_order block
	orderHTML(t, orderIn(testToken, "w", "confirm"))
	for _, c := range h.calls {
		if c.sql == sqlWithdrawalOf {
			t.Error("a non-EU shop read withdrawals")
		}
	}
}

func TestPageWithdrawClosed(t *testing.T) {
	withdrawHost(t, map[string]any{"status": "shipped", "shipped_at": "2026-12-01T12:00:00Z"}, "")
	orderHTML(t, orderIn(testToken)) // no offer: one block
	wantAll(t, withdrawHTML(t, orderIn(testToken, "w", "confirm")), "The withdrawal period for this order has ended.")
}

func TestPageWithdrawNotForOtherStatuses(t *testing.T) {
	for _, status := range []string{"pending", "expired", "refunded", "cancelled"} {
		withdrawHost(t, map[string]any{"status": status}, "")
		orderHTML(t, orderIn(testToken))
		orderHTML(t, orderIn(testToken, "w", "confirm"))
	}
}

func TestPageWithdrawAnonymisedNone(t *testing.T) {
	h := withdrawHost(t, map[string]any{"anonymised_at": "2026-12-30T00:00:00Z", "name": "", "email": ""}, "")
	orderHTML(t, orderIn(testToken, "w", "confirm"))
	for _, c := range h.calls {
		if c.sql == sqlWithdrawalOf {
			t.Error("an anonymised order read withdrawals")
		}
	}
}

func TestPageWithdrawNoWritesNoCookies(t *testing.T) {
	h := withdrawHost(t, nil, "")
	runFilter(t, orderIn(testToken, "w", "confirm"))
	for _, c := range h.calls {
		if c.fn == sdk.FnDBExec {
			t.Errorf("the page wrote: %.60s", c.sql)
		}
	}
}

func TestPageWithdrawHostErrorFailsOpen(t *testing.T) {
	h := withdrawHost(t, nil, "")
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlWithdrawalOf {
			return "", errors.New("db down")
		}
		return inner(c)
	}
	orderHTML(t, orderIn(testToken))
	orderHTML(t, orderIn(testToken, "w", "confirm"))
}

func TestPageWithdrawConfirmStartedDownloadDisabled(t *testing.T) {
	withdrawHost(t, map[string]any{
		"method": "delivery",
		"lines": []any{
			map[string]any{"pos": 1, "name": "Tea towel", "unit_amount": 1400, "qty": 1},
			map[string]any{"pos": 2, "name": "Sample pack", "unit_amount": 500, "qty": 1},
		},
		"downloads": []any{map[string]any{"pos": 2, "media_id": "m", "used": 1, "started": true, "max_uses": 5, "until": "2027-02-01T00:00:00Z"}},
	}, "")
	html := withdrawHTML(t, orderIn(testToken, "w", "confirm"))
	wantAll(t, html, `name="line" value="1" checked> Tea towel`, `name="line" value="2" disabled> Sample pack`)
}

func TestReturnTextDigital(t *testing.T) {
	got := returnText(flow{ReturnAddress: "Dock Road"}, &orderView{Method: methodDigital})
	if len(got) != 1 || got[0] != "We refund within 14 days, to your card." {
		t.Errorf("text = %q", got)
	}
}
