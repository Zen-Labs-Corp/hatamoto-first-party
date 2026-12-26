package main

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

func init() { publicRoute("POST /book/pay", servePay) }

// servePay is POST /book/pay: the guest asks to pay on the pay step. It reads
// only the token, the tick and (for an experience) the price option; the kind,
// the amount and the booking come from the held booking and the published
// entry. It keeps the hold for the payment, opens one Checkout session (or
// reuses the open one) and sends the guest back to the pay step, which links to
// it. It never confirms: the payment event does.
func servePay(r sdk.HTTPRequest) sdk.HTTPResponse {
	origin := siteOrigin()
	if origin == "" {
		return plain(http.StatusServiceUnavailable, "unavailable")
	}
	v, status := parseForm(r, origin)
	if status != 0 {
		return formError(status)
	}
	t := v.Get("t")
	b, ok := bookingByToken(t, "manage")
	if !ok {
		return flowParams{}.back("lapsed")
	}
	step := func(code string) sdk.HTTPResponse {
		q := url.Values{"t": {t}, "step": {"pay"}}
		if code != "" {
			q.Set("step", code)
		}
		return see303(pathDetails, q)
	}
	s, err := readEngineSettings()
	if err != nil {
		return step("error")
	}
	switch {
	case b.Status == "confirmed":
		return see303(pathConfirmed, url.Values{"t": {t}})
	case b.Status != "held":
		return b.flow(s.Loc).back("lapsed")
	case !b.Pays(), !b.DetailsSaved:
		return see303(pathDetails, url.Values{"t": {t}})
	}
	if b.PayKind == "guarantee" && v.Get("agree") != "1" {
		return step("agree")
	}
	// The price of an experience is the entry's, by the option label; an
	// unknown label asks again and never reaches Stripe. A gift card applied
	// earlier fixed the price: the posted option is ignored then.
	var plan payPlan
	var lines []sessionLine
	switch {
	case b.PayKind == "prepaid" && b.GiftCents > 0:
		plan = payPlan{Kind: "prepaid", Option: b.PriceOption, PerGuest: b.PerGuest, PayCents: b.PayCents}
	case b.PayKind == "prepaid":
		x, ok := loadExperience(b.ExperienceCode, s)
		if !ok {
			return step("call")
		}
		if len(b.PartyOptions) > 0 {
			// The stored counts and the live entry price it; the posted option is ignored.
			if plan, lines, ok = expPlanQty(x, b.PartyOptions, b.Starts(), b.Party, s); !ok {
				return see303(pathDetails, url.Values{"t": {t}, "step": {"qty"}})
			}
		} else if plan, ok = expPlan(x, v.Get("option"), b.Starts(), b.Party, s); !ok || plan.Kind != "prepaid" {
			return step("option")
		}
	}
	// A gift card pays a deposit or a prepaid price; the code is never put in
	// a redirect or a log line.
	giftCents, owed := b.GiftCents, b.PayCents
	if plan.Kind == "prepaid" {
		owed = plan.PayCents
	}
	if code := strings.TrimSpace(v.Get("gift")); code != "" && b.GiftCents == 0 {
		if b.PayKind == "guarantee" {
			return step("giftnotdeposit")
		}
		switch allowed, err := giftTryAllowed(b.ID); {
		case err != nil:
			logStep("pay gift count", err)
			return step("error")
		case !allowed:
			return step("giftlimit")
		}
		hash, ok := giftHashOf(code)
		if !ok {
			return step("gift")
		}
		got, err := applyGift(b.ID, hash, owed, plan)
		switch {
		case err != nil:
			logStep("pay gift", err)
			return formError(http.StatusServiceUnavailable)
		case !got.Found:
			return b.flow(s.Loc).back("lapsed")
		case got.Open:
			return step("giftopen")
		case !got.Applied || got.GiftCents == nil || got.PayCents == nil:
			return step("gift")
		}
		giftCents, owed = *got.GiftCents, *got.PayCents
	}
	if giftCents > 0 && giftCents >= owed {
		// The card covers it all: no Stripe. The expired-booking sweep gives the
		// card back if the booking is lost before this confirms.
		switch out, err := confirmStored(b.ID); {
		case err != nil:
			logStep("pay gift confirm", err)
			return step("error")
		case out == "confirmed", out == "confirmed_no_note", out == "duplicate":
			return see303(pathConfirmed, url.Values{"t": {t}})
		default:
			return step("error")
		}
	}
	keys := loadStripeKeys()
	if !keys.ready() {
		return step("call")
	}
	kind := b.PayKind
	expires := now().Add(stripeMinLife + time.Minute)
	start, err := startPay(b.ID, kind, expires.Add(holdSlack), plan)
	switch {
	case err != nil:
		logStep("pay start", err)
		return formError(http.StatusServiceUnavailable)
	case !start.Found:
		return b.flow(s.Loc).back("lapsed")
	case start.Open:
		return step("")
	}
	dl := newDeadline(8 * time.Second)
	customer := ""
	if start.Customer != nil {
		customer = *start.Customer
	}
	if kind == "guarantee" && customer == "" {
		idem, err := idemKey("customer", b.ID, 0)
		if err == nil {
			customer, err = stripeCreateCustomer(keys, b.ID, idem, dl)
		}
		if err != nil {
			logStep("pay customer", err)
			return formError(http.StatusServiceUnavailable)
		}
		if err := setCustomer(b.ID, customer); err != nil {
			logStep("pay customer save", err)
			return formError(http.StatusServiceUnavailable)
		}
	}
	idem, err := idemKey(kind, b.ID, start.Attempt)
	if err != nil {
		logStep("pay install", err)
		return formError(http.StatusServiceUnavailable)
	}
	in := sessionIn{
		Kind: kind, Booking: b.ID, Currency: start.Currency,
		Success:   origin + pathConfirmed + "?" + url.Values{"t": {t}}.Encode(),
		Cancel:    origin + pathDetails + "?" + url.Values{"t": {t}, "step": {"paycancelled"}}.Encode(),
		ExpiresAt: expires, Idem: idem,
		Promo: s.Promo && kind != "guarantee",
	}
	amount := int64(0)
	if kind == "guarantee" {
		in.Mode, in.Customer = "setup", customer
		in.Submit = "If you miss your booking without cancelling in time, a " + amountText(start.Cents, start.Currency) + " no-show fee is charged."
	} else {
		in.Mode, in.Amount, amount = "payment", start.Cents, start.Cents
		in.Label = "Deposit for your table"
		if kind == "prepaid" {
			in.Label = b.ExperienceName
			if in.Label == "" {
				in.Label = "Experience"
			}
			var sum int64
			for _, l := range lines {
				sum += l.Unit * int64(l.Qty)
			}
			// A gift card lowers the amount: then it stays one line.
			if len(lines) > 0 && start.Cents == plan.PayCents && sum == start.Cents {
				in.Lines = lines
			}
		}
	}
	id, pageURL, err := stripeCreateSession(keys, in, dl)
	if err != nil || !checkoutURLOK(pageURL) {
		logStep("pay session", err)
		return formError(http.StatusServiceUnavailable)
	}
	if err := recordSession(b.ID, kind, id, pageURL, expires, amount, start.Currency); err != nil {
		logStep("pay record", err)
		_ = stripeExpireSession(keys, id, dl)
		return formError(http.StatusServiceUnavailable)
	}
	return step("")
}
