package main

import (
	"net/url"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

// voucherProblems are the texts of the notices the buy page shows after a
// redirect (step=...).
var voucherProblems = map[string]string{
	stepAmount:    "Please choose either one amount, from the list or within the limits, or one treatment, not both.",
	stepExpired:   "The form was open too long. Please fill it in again.",
	stepUsed:      "That form was already sent. Please fill it in again.",
	stepFix:       "Please check the form: a name, your email address and, if you add them, the dates and the message.",
	stepBusy:      "We are busy right now. Please try again in a few minutes.",
	stepRecipient: "We cannot take another voucher for that address today. Please try again tomorrow.",
	stepPayFail:   "We could not open the payment page. Please try again in a moment.",
}

// voucherPageSQL reads the voucher with the view secret $1 for its two pages
// and the newest open payment link of its purchase. Never the secret.
const voucherPageSQL = `SELECT COALESCE((SELECT jsonb_build_object('status', v.status, 'code', v.code, 'currency', v.currency,
   'amount', v.amount_cents, 'balance', v.balance_cents, 'service_name', v.service_name, 'buyer_name', v.buyer_name, 'to_name', v.to_name,
   'to_email', v.to_email, 'message', v.message, 'send_on', v.send_on, 'expires_on', v.expires_on,
   'checkout_url', (SELECT p.checkout_url FROM sbk_payments p WHERE p.voucher_id = v.id AND p.kind = 'voucher' AND p.status = 'pending'
     ORDER BY p.id DESC LIMIT 1))
 FROM sbk_vouchers v WHERE v.secret = $1::text), 'null'::jsonb)`

// voucherServicesSQL lists the services a voucher can be bought for.
const voucherServicesSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', service_id, 'slug', slug, 'name', name,
   'minutes', duration_minutes, 'price', price_from_cents) ORDER BY sort, name), '[]'::jsonb)
 FROM sbk_services WHERE active AND bookable_online AND price_from_cents > 0`

type voucherPage struct {
	Status      string  `json:"status"`
	Code        string  `json:"code"`
	Currency    string  `json:"currency"`
	Amount      int64   `json:"amount"`
	Balance     int64   `json:"balance"`
	ServiceName string  `json:"service_name"`
	BuyerName   string  `json:"buyer_name"`
	ToName      string  `json:"to_name"`
	ToEmail     string  `json:"to_email"`
	Message     string  `json:"message"`
	SendOn      string  `json:"send_on"`
	ExpiresOn   string  `json:"expires_on"`
	CheckoutURL *string `json:"checkout_url"`
}

// voucherByToken is the voucher a page token opens: nil for a bad token or no
// voucher. Both look the same to the caller.
func voucherByToken(key []byte, tok string) (*voucherPage, error) {
	secret, ok := verifyToken(key, kindVoucher, tok)
	if !ok {
		return nil, nil
	}
	var v *voucherPage
	err := dbJSON(voucherPageSQL, &v, secret)
	return v, err
}

// validityText is "Valid for 5 years" or "Valid for 18 months".
func validityText(months int64) string {
	unit, n := "month", months
	if months%12 == 0 {
		unit, n = "year", months/12
	}
	text := "Valid for " + strconv.FormatInt(n, 10) + " " + unit
	if n != 1 {
		text += "s"
	}
	return text
}

// dayText is a date as the voucher pages print it: "19 Dec 2031".
func dayText(day string) string {
	d, ok := parseDate(day)
	if !ok {
		return ""
	}
	return d.Format("2 Jan 2006")
}

// pageGifts is /gift-vouchers: the buy form, and with ?t=<token> the page of
// one purchase (the link to Stripe while it is pending, the thanks once paid).
// It never calls Stripe.
func pageGifts(p sdk.PageContext, set settings) sdk.PageContext {
	key, err := hmacSecret()
	if err != nil {
		return notice(p, set, "error", "", "")
	}
	if tok := p.Query[qToken]; tok != "" {
		v, err := voucherByToken(key, tok)
		switch {
		case err != nil:
			return notice(p, set, "error", "", "")
		case v == nil || (v.Status != "pending" && v.Status != "active"):
			return notice(p, set, "voucher_not_found", pathGifts, "Buy a gift voucher")
		case v.Status == "active":
			return placeBlock(p, "sbk_voucher_buy", voucherThanks(v, tok))
		}
		return placeBlock(p, "sbk_voucher_buy", voucherPending(v, p.Query[qStep]))
	}
	if !loadStripeKeys().ready() {
		return notice(p, set, "gifts_call", "", "")
	}
	var services []struct {
		ID      string `json:"id"`
		Slug    string `json:"slug"`
		Name    string `json:"name"`
		Minutes int    `json:"minutes"`
		Price   int64  `json:"price"`
	}
	if err := dbJSON(voucherServicesSQL, &services); err != nil {
		return notice(p, set, "error", "", "")
	}
	want := strings.TrimSpace(p.Query[qService])
	var treatments []map[string]any
	chosen := false
	for _, s := range services {
		selected := want != "" && (want == s.ID || want == s.Slug)
		chosen = chosen || selected
		treatments = append(treatments, map[string]any{
			"id": s.ID, "name": s.Name, "minutes_text": minutesText(s.Minutes), "price": amountText(s.Price, set.Currency),
			"selected": selected,
		})
	}
	var amounts []map[string]any
	for _, a := range set.voucherAmountsMinor() {
		amounts = append(amounts, map[string]any{"value": plainAmount(a, set.Currency), "label": amountText(a, set.Currency)})
	}
	lo, hi := set.voucherBoundsMinor()
	c := map[string]any{
		"state": "form", "title": "Give a gift voucher", "action": routePrefix + routeVoucherBuy, "ft": formToken(key),
		"amounts": amounts, "services": treatments, "service_chosen": chosen,
		"limits":   "Or choose your own amount, from " + amountText(lo, set.Currency) + " to " + amountText(hi, set.Currency) + ".",
		"validity": validityText(set.VoucherValidityMonths) + ". Paid by card on Stripe's secure page.",
	}
	if problem := voucherProblems[p.Query[qStep]]; problem != "" {
		c["problem"] = problem
	}
	return placeBlock(p, "sbk_voucher_buy", c)
}

// voucherPending is the page of a purchase that is not paid yet.
func voucherPending(v *voucherPage, step string) map[string]any {
	c := map[string]any{
		"state": "pending", "title": "Your gift voucher",
		"summary": "Gift voucher of " + amountText(v.Amount, v.Currency) + voucherFor(v),
		"again":   pathGifts, "again_label": "Start again",
	}
	if v.CheckoutURL != nil && checkoutURLOK(*v.CheckoutURL) && step != stepPayFail {
		c["pay_href"], c["pay_label"] = *v.CheckoutURL, "Continue to Stripe's secure page"
		c["note"] = "The voucher is yours once the payment is made."
	}
	if step == stepPayFail {
		c["problem"] = voucherProblems[stepPayFail]
	}
	return c
}

// voucherThanks is the page of a paid purchase.
func voucherThanks(v *voucherPage, tok string) map[string]any {
	c := map[string]any{
		"state": "thanks", "title": "Thank you",
		"summary":   "Your gift voucher of " + amountText(v.Amount, v.Currency) + voucherFor(v) + " is paid.",
		"view_href": pathVoucher + "?" + url.Values{qToken: {tok}}.Encode(), "view_label": "Open the voucher to print it",
	}
	if v.ToEmail != "" {
		c["sent"] = "We email it to the recipient on " + dayText(v.SendOn) + "."
	}
	return c
}

// voucherFor is " for <name>" when the voucher names a recipient.
func voucherFor(v *voucherPage) string {
	if v.ToName == "" {
		return ""
	}
	return " for " + v.ToName
}

// pageVoucherView is /voucher?t=<token>: the printable voucher. The code is
// shown only for an active voucher that has not expired and has a balance;
// any other token or state shows the same generic notice.
func pageVoucherView(p sdk.PageContext, set settings) sdk.PageContext {
	key, err := hmacSecret()
	if err != nil {
		return notice(p, set, "error", "", "")
	}
	v, err := voucherByToken(key, p.Query[qToken])
	switch {
	case err != nil:
		return notice(p, set, "error", "", "")
	case v == nil || v.Status != "active":
		return notice(p, set, "voucher_not_found", "", "")
	}
	c := map[string]any{"title": "Gift voucher", "amount": amountText(v.Amount, v.Currency)}
	today := now().In(set.Loc).Format(dateLayout)
	switch {
	case v.ExpiresOn < today:
		c["state"] = "expired"
		c["text"] = "This voucher expired on " + dayText(v.ExpiresOn) + "."
	case v.Balance <= 0:
		c["state"] = "used"
		c["text"] = "This voucher has been fully used."
	default:
		c["state"] = "ok"
		c["code"] = v.Code
		c["valid_until"] = "Valid until " + dayText(v.ExpiresOn)
		c["book_href"], c["book_label"] = pathSlots, "Book an appointment"
		c["hint"] = "Enter the code on the payment step when you book, or show it at the salon. You can print this page."
		if v.Balance < v.Amount {
			c["left"] = amountText(v.Balance, v.Currency) + " left"
		}
		if v.ServiceName != "" {
			c["service"] = v.ServiceName
		}
		if v.ToName != "" {
			c["to"] = v.ToName
		}
		if v.BuyerName != "" {
			c["from"] = v.BuyerName
		}
		if v.Message != "" {
			c["message"] = v.Message
		}
	}
	return placeBlock(p, "sbk_voucher_view", c)
}
