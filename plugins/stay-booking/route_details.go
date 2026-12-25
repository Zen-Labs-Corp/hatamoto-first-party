package main

import (
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const (
	// holdGraceMinutes is how long a held room is kept while the guest pays:
	// the Checkout session's life plus a grace.
	holdGraceMinutes = 35
	// sessionLife is the session's life: Stripe's minimum plus a minute, so
	// the minimum still holds when the call arrives. It ends before the hold.
	sessionLife = stripeMinLife + time.Minute
)

var arrivalRe = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// posted is a details or pay post that passed the shared rules: keys set,
// form rules kept, a held booking behind a valid token.
type posted struct {
	S      flowSettings
	Origin string
	V      url.Values
	B      *bookingView
	Tok    string
}

// back is the booking's own query: the token only.
func (p posted) back() url.Values { return stepState{Token: p.Tok}.query() }

// backStep is back with a step.
func (p posted) backStep(step string) url.Values {
	return stepState{Token: p.Tok, Step: step}.query()
}

// readPost applies the rules both routes share. A non-nil response is the
// answer; nothing was written. Only the token and the guest's own fields are
// ever read from the form, never a price, room, rate, extra or date.
func readPost(r sdk.HTTPRequest) (posted, *sdk.HTTPResponse) {
	var p posted
	reply := func(res sdk.HTTPResponse) (posted, *sdk.HTTPResponse) { return p, &res }
	s, ok := readFlowSettings()
	if !ok || !s.stripeReady() && !s.keylessOpen() {
		return reply(see303(pathBook, nil)) // online booking opens soon
	}
	p.S = s
	p.Origin = siteOrigin()
	if p.Origin == "" {
		return reply(formError(http.StatusServiceUnavailable)) // the site address is not known: closed, not guessed
	}
	v, status := parseForm(r, p.Origin)
	if status != 0 {
		return reply(formError(status))
	}
	p.V = v
	tok := formValue(v, qToken)
	if !tokenRe.MatchString(tok) {
		return reply(see303(pathBook, nil))
	}
	b, ok := bookingByToken(tok, kindBooking)
	if !ok {
		return reply(see303(pathBook, nil))
	}
	p.B, p.Tok = b, tok
	switch b.Status {
	case "held":
		return p, nil
	case "confirmed", "arrived", "departed", "no_show":
		return reply(see303(pathConfirmed, p.back()))
	}
	return reply(see303(pathDetails, p.back())) // the page tells what became of it
}

// guestFrom validates the details form. ok is false for any field that is
// missing or malformed; the guest is sent back to the form.
func guestFrom(v url.Values) (guestIn, bool) {
	g := guestIn{Name: formValue(v, "name"), Email: formValue(v, "email"), Phone: formValue(v, "phone"),
		Arrival: formValue(v, "arrival"), OptIn: v.Get("optin") == "1"}
	switch {
	case g.Name == "" || utf8.RuneCountInString(g.Name) > 100 || hasControl(g.Name):
	case !validEmail(g.Email):
	case utf8.RuneCountInString(g.Phone) > maxPhone || hasControl(g.Phone):
	case g.Arrival != "" && !arrivalRe.MatchString(g.Arrival):
	case v.Get("terms") != "1":
	default:
		return g, true
	}
	return g, false
}

func hasControl(s string) bool { return strings.IndexFunc(s, unicode.IsControl) >= 0 }

func validEmail(e string) bool {
	a, err := mail.ParseAddress(e)
	return err == nil && a.Address == e && len(e) <= 254 && !hasControl(e)
}

// serveDetails is POST /book/details, Screen 4: it stores the guest on the held
// booking, then confirms it at once (pay at hotel) or opens Stripe Checkout.
func serveDetails(r sdk.HTTPRequest) sdk.HTTPResponse {
	p, res := readPost(r)
	if res != nil {
		return *res
	}
	b := p.B
	card, hotel := payButtons(b, p.S)
	choice := p.V.Get("pay")
	g, ok := guestFrom(p.V)
	if !ok || !(choice == "now" && card && b.PayNowCents > 0 || choice == "hotel" && hotel) {
		return see303(pathDetails, p.backStep(stepInvalid))
	}
	if choice == "hotel" { // anyone can type any address: a limit per address and day
		n, err := hotelPayCount(g.Email)
		if err != nil {
			return formError(http.StatusServiceUnavailable)
		}
		if n >= p.S.Base.MaxHotelPayPerEmail {
			return see303(pathDetails, p.backStep(stepHotelCap))
		}
	}
	saved, err := saveGuest(b.ID, g)
	if err != nil {
		return formError(http.StatusServiceUnavailable)
	}
	if !saved {
		return see303(pathDetails, p.back())
	}
	b.GuestEmail = g.Email
	if choice == "hotel" {
		return payAtHotel(p)
	}
	return startPayment(p, nil)
}

// payAtHotel confirms the booking with nothing paid: the pay plan becomes pay
// at hotel (all of the total at the hotel), then the guarded confirmation runs.
// A booking that could not be confirmed gets its stored plan back, so the guest
// may still pay now.
func payAtHotel(p posted) sdk.HTTPResponse {
	b := p.B
	switch closed, err := closeOpenSessions(p.S, b.ID); {
	case err != nil:
		return formError(http.StatusServiceUnavailable)
	case closed == sessionPaid:
		return see303(pathConfirmed, p.back()) // the card payment went through: the confirmation takes it
	case closed == sessionStuck:
		return see303(pathDetails, p.backStep(stepPay)) // a card session could not be closed: no second way to pay
	}
	ok, err := ensureHold(b, 1)
	if err != nil {
		return formError(http.StatusServiceUnavailable)
	}
	if !ok {
		return see303(pathDetails, p.back())
	}
	if set, err := setPayPlan(b.ID, planPayment(b.Quote, ratePlan{}, true)); err != nil || !set {
		return formError(http.StatusServiceUnavailable)
	}
	out, err := confirmBooking(b.ID, 0, b.Currency)
	if err != nil || (out != outConfirmed && out != outDuplicate) {
		_, _ = setPayPlan(b.ID, payPlan{Mode: b.PayMode, PayNow: b.PayNowCents, Balance: b.BalanceCents})
		if err != nil {
			return formError(http.StatusServiceUnavailable)
		}
		return see303(pathDetails, p.back())
	}
	if out == outConfirmed {
		if err := enqueueMail(mailConfirm, b.ID, ""); err != nil {
			return formError(http.StatusServiceUnavailable)
		}
		_ = enqueueMail(mailOwnerNew, b.ID, "")
	} else if err := ensureConfirmMail(b.ID); err != nil { // a repeated post after a crash
		return formError(http.StatusServiceUnavailable)
	}
	return see303(pathConfirmed, p.back())
}

// What closeOpenSessions found.
const (
	sessionsClosed = "closed" // no card session is left open
	sessionPaid    = "paid"   // one was paid at Stripe
	sessionStuck   = "stuck"  // one could not be closed and is not known to be dead
)

// closeOpenSessions closes every open Checkout session of the booking at Stripe
// and in the books, before the booking is confirmed another way. A session that
// Stripe will not close is read: expired counts as closed, paid and anything
// else are reported, and the session stays open in the books.
func closeOpenSessions(s flowSettings, bookingID int64) (string, error) {
	open, err := openPayments(bookingID)
	if err != nil {
		return "", err
	}
	result := sessionsClosed
	for _, o := range open {
		if stripeExpireSession(s, o.SessionID) != nil {
			sess, err := stripeGetSession(s, o.SessionID)
			switch {
			case err == nil && sess.PaymentStatus == "paid":
				return sessionPaid, nil
			case err != nil || sess.Status != "expired":
				result = sessionStuck
				continue
			}
		}
		if err := markPaymentExpired(o.ID); err != nil {
			return "", err
		}
	}
	return result, nil
}

// startPayment keeps the room held for the payment, opens one Checkout session
// for the booking's stored pay-now amount and sends the guest to the pay step.
// A session that is already open is reused, so a repeated post makes no second
// one. A Stripe failure leaves the booking held and the pay step offers a
// restart. replacing is the open session a restart supersedes: it is closed
// only after the new one is recorded, so a failed restart keeps the old link
// and the expiry event of the old session never finds the booking without an
// open one.
func startPayment(p posted, replacing *paymentView) sdk.HTTPResponse {
	b := p.B
	ok, err := ensureHold(b, holdGraceMinutes)
	if err != nil {
		return formError(http.StatusServiceUnavailable)
	}
	if !ok {
		return see303(pathDetails, p.back())
	}
	open, err := openPayment(b.ID)
	if err != nil {
		return formError(http.StatusServiceUnavailable)
	}
	if open != nil && replacing == nil {
		return see303(pathDetails, p.backStep(stepPay))
	}
	title := strings.TrimSpace(p.S.Base.HotelName + " booking " + b.Code)
	id, page, err := stripeCreateSession(p.S, payIn{
		BookingID: b.ID, PayCode: b.PayCode, Email: b.GuestEmail, Title: capRunes(title, 120), Currency: b.Currency,
		Amount:     b.PayNowCents,
		SuccessURL: p.Origin + pathConfirmed + "?" + p.back().Encode(),
		CancelURL:  p.Origin + pathDetails + "?" + p.backStep(stepPay).Encode(),
		ExpiresAt:  now().Add(sessionLife),
	})
	if err == nil && !checkoutURLOK(page) {
		err = errProviderBadAnswer
		_ = stripeExpireSession(p.S, id)
	}
	if err != nil {
		return see303(pathDetails, p.backStep(stepPay)) // held, nothing charged
	}
	if err := recordPayment(b.ID, id, page, b.PayNowCents, b.Currency, payKindDeposit); err != nil {
		_ = stripeExpireSession(p.S, id) // a session the books do not know must not take money
		return formError(http.StatusServiceUnavailable)
	}
	if replacing != nil {
		if stripeExpireSession(p.S, replacing.SessionID) == nil {
			_ = markPaymentExpired(replacing.ID) // closed in the books only once Stripe closed it
		}
	}
	return see303(pathDetails, p.backStep(stepPay))
}

// ensureHold makes sure the booking's room is held for at least the next
// minutes. A lapsed or deleted hold gets one new hold on the same room type;
// when none is free the booking is expired. ok is false when the room is no
// longer held (the booking is expired then, or was not held any more).
func ensureHold(b *bookingView, minutes int) (ok bool, err error) {
	if extended, err := extendRoomHold(b.HoldID, minutes); err != nil || extended {
		return err == nil, err
	}
	h, err := holdRoom(stayQuery{CheckIn: b.CheckIn, CheckOut: b.CheckOut, Adults: b.Adults, Children: b.Children},
		b.RoomTypeID, b.RatePlanID)
	if err != nil {
		return false, err
	}
	if h.Status != "held" {
		_, err = failBooking(b.ID, "expired")
		return false, err
	}
	extended, err := extendRoomHold(h.HoldID, minutes)
	if err == nil && extended {
		var set bool
		if set, err = setBookingHold(b.ID, h.HoldID, h.UnitID); err == nil && set {
			if b.HoldID != 0 {
				_ = releaseRoomHold(b.HoldID) // the lapsed one, best effort
			}
			return true, nil
		}
	}
	_ = releaseRoomHold(h.HoldID)
	return false, err
}

// servePay is POST /book/pay: it starts Checkout again for a held booking
// whose session failed to open, ran out or was left. A session that was paid is
// never replaced: the guest goes to the confirmation instead. The old session
// is closed once the new one exists (startPayment), so one booking never ends
// with two open sessions.
func servePay(r sdk.HTTPRequest) sdk.HTTPResponse {
	p, res := readPost(r)
	if res != nil {
		return *res
	}
	if !p.S.stripeReady() {
		return see303(pathDetails, p.back())
	}
	open, err := openPayment(p.B.ID)
	if err != nil {
		return formError(http.StatusServiceUnavailable)
	}
	if open != nil {
		sess, err := stripeGetSession(p.S, open.SessionID)
		if err != nil {
			return see303(pathDetails, p.backStep(stepPay)) // cannot tell: keep it
		}
		if sess.PaymentStatus == "paid" {
			return see303(pathConfirmed, p.back())
		}
	}
	return startPayment(p, open)
}
