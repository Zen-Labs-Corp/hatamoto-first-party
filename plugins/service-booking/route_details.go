package main

import (
	"net/http"
	"net/url"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const (
	maxGuestName  = 100
	maxGuestPhone = 40
	detailsTries  = 3
)

// publicPost is the checked start of a post on the booking flow: the site
// origin is known, the form parses, and its token is a hold token of this
// site. A non-nil response is the answer; nothing was written.
type publicPost struct {
	V      url.Values
	Key    []byte
	Token  string
	Secret string
	Lookup holdLookup
}

func readHoldPost(r sdk.HTTPRequest) (publicPost, *sdk.HTTPResponse) {
	var p publicPost
	reply := func(res sdk.HTTPResponse) (publicPost, *sdk.HTTPResponse) { return p, &res }
	origin := siteOrigin()
	if origin == "" {
		return reply(formError(http.StatusServiceUnavailable)) // the site address is not known: closed, not guessed
	}
	v, status := parseForm(r, origin)
	if status != 0 {
		return reply(formError(status))
	}
	p.V = v
	key, err := hmacSecret()
	if err != nil {
		return reply(formError(http.StatusServiceUnavailable))
	}
	p.Key = key
	p.Token = formValue(v, qToken)
	secret, ok := verifyToken(key, kindHold, p.Token)
	if !ok {
		return reply(see303(pathSlots, holdQuery(nil, "", "", stepGone)))
	}
	p.Secret = secret
	if p.Lookup, err = lookupHold(secret); err != nil {
		return reply(formError(http.StatusServiceUnavailable))
	}
	return p, nil
}

// confirmedAt is the redirect to the confirmed page of the booking made from
// this hold token's secret.
func (p publicPost) confirmedAt() sdk.HTTPResponse {
	return see303(pathConfirmed, url.Values{qToken: {signCode(p.Key, kindBooking, p.Secret)}})
}

// goneAt is the redirect back to the slots page for a hold that is gone,
// keeping the services of its lines.
func (p publicPost) goneAt(step string) sdk.HTTPResponse {
	var services []string
	video := false
	if h := p.Lookup.Hold; h != nil {
		for _, it := range h.Items {
			if it.Kind == itemKindTest {
				continue
			}
			services = append(services, it.ServiceID)
			video = video || it.Mode == modeVideo
		}
	}
	q := holdQuery(services, "", "", step)
	if video {
		q.Set(qMode, modeVideo)
	}
	return see303(pathSlots, q)
}

func (p publicPost) backToDetails(step string) sdk.HTTPResponse {
	q := url.Values{qToken: {p.Token}}
	if step != "" {
		q.Set(qStep, step)
	}
	return see303(pathDetails, q)
}

// afterConfirm turns the outcome of confirmBooking into the answer.
func (p publicPost) afterConfirm(out string, err error) sdk.HTTPResponse {
	switch {
	case isLostRace(err):
		return p.goneAt(stepTaken)
	case err != nil:
		return formError(http.StatusServiceUnavailable)
	case out == outConfirmed || out == outDuplicate:
		return p.confirmedAt()
	}
	return p.goneAt(stepGone)
}

// guestFrom validates the details form; ok is false for a field that is
// missing or malformed (the client is sent back to the form).
// needPolicy is false when the visit is paid: the pay step carries the tick.
func guestFrom(v url.Values, needPolicy bool) (guestIn, bool) {
	g := guestIn{Name: formValue(v, "name"), Email: formValue(v, "email"), Phone: formValue(v, "phone"), OptIn: v.Get("optin") == "1"}
	switch {
	case !validName(g.Name, maxGuestName):
	case g.Email == "" || !validEmail(g.Email):
	case utf8.RuneCountInString(g.Phone) > maxGuestPhone || hasControl(g.Phone):
	case needPolicy && v.Get("policy") != "1":
	default:
		return g, true
	}
	return g, false
}

// birthFrom reads the birth date of the details form. mode is the
// ask_birth_date setting: with "off" the field is ignored. step is "" when the
// value is fine (it may be empty unless required), else the step to go back to.
func birthFrom(v url.Values, mode string, today time.Time) (date, step string) {
	if mode == "off" {
		return "", ""
	}
	raw := formValue(v, "birth_date")
	if raw == "" {
		if mode == "required" {
			return "", stepBirth
		}
		return "", ""
	}
	d, err := time.Parse("2006-01-02", raw)
	if err != nil || d.Year() < 1900 || d.After(today) {
		return "", stepBadDate
	}
	return raw, ""
}

// serveDetails is POST /book/details: the client's details on a live hold.
// It adds the test visit when the rule needs one and writes the held booking
// with the payment plan the server computed from the hold. A visit with no
// payment is confirmed here; a paid one goes on to the pay step.
func serveDetails(r sdk.HTTPRequest) sdk.HTTPResponse {
	p, res := readHoldPost(r)
	if res != nil {
		return *res
	}
	if b := p.Lookup.Booking; p.Lookup.Hold == nil && b != nil && (b.Status == "confirmed" || b.Status == "arrived") {
		return p.confirmedAt() // a repeated post after the confirmation
	}
	hold := p.Lookup.Hold
	if hold == nil || !hold.Live {
		return p.goneAt(stepGone)
	}
	set, bad := loadWriteSettings()
	if bad != nil {
		return formError(http.StatusServiceUnavailable)
	}
	rules, err := loadPayRules(lineServiceIDs(hold.Items))
	if err != nil {
		return formError(http.StatusServiceUnavailable)
	}
	plan := planPayment(hold.Items, rules, set.DepositPercentDefault)
	if plan.paid() && !loadStripeKeys().ready() {
		return p.goneAt(stepCall)
	}
	g, ok := guestFrom(p.V, !plan.paid())
	if !ok {
		return p.backToDetails(stepFix)
	}
	var step string
	if g.BirthDate, step = birthFrom(p.V, set.AskBirthDate, now().UTC()); step != "" {
		return p.backToDetails(step)
	}
	if step, first, err := ensureTest(p, hold, set, g.Email); err != nil {
		return formError(http.StatusServiceUnavailable)
	} else if step == stepFirst {
		return see303(pathSlots, holdQuery([]string{first}, "", "", stepFirst))
	} else if step != "" {
		return p.backToDetails(step)
	}

	var saved detailsOut
	for try := 0; try < detailsTries; try++ {
		ref, err1 := newBookingRef()
		testRef, err2 := newBookingRef()
		if err1 != nil || err2 != nil {
			return formError(http.StatusServiceUnavailable)
		}
		var err error
		saved, err = saveDetails(hold.ID, ref, p.Secret, testRef, g, set.Currency, plan)
		// A reference collision gets a new reference; a concurrent post of the
		// same hold won the unique hold or secret: run again and read its booking.
		if hostMessageHas(err, "sbk_bookings_ref_key") || hostMessageHas(err, "sbk_bookings_hold_key") ||
			hostMessageHas(err, "sbk_bookings_secret_key") {
			saved = detailsOut{}
			continue
		}
		if err != nil {
			return formError(http.StatusServiceUnavailable)
		}
		break
	}
	if saved.ID == nil {
		return p.goneAt(stepGone)
	}
	if !saved.Repeat && g.BirthDate != "" && saved.ClientID > 0 {
		keepBirth(saved.ClientID, g.Name, g.BirthDate)
	}
	paid := plan.paid()
	if saved.Repeat { // the booking written first decides, not a rule changed since
		paid = p.Lookup.Booking != nil && p.Lookup.Booking.PaymentMode != "none"
	}
	if paid {
		return p.backToDetails("") // the pay step
	}
	out, err := confirmBooking(*saved.ID, set.ContactEmail)
	return p.afterConfirm(out, err)
}

// lineServiceIDs are the services of the service lines of a hold.
func lineServiceIDs(items []holdItem) []string {
	ids := []string{}
	for _, it := range serviceLines(items) {
		ids = append(ids, it.ServiceID)
	}
	return ids
}

// ensureTest applies the test visit rule (contract section 10) to the hold
// before the booking is written. step is "" when the hold is fine as it is,
// or the step to send the client back to. A valid pass record for the email
// skips the test even when a time was picked. For a follow-up that is
// only_after there is no test time to pick: without a record the step is
// stepFirst and first the prerequisite service to book.
func ensureTest(p publicPost, hold *heldVisit, set settings, email string) (step, first string, err error) {
	var ids []string
	for _, it := range hold.Items {
		if it.Kind == itemKindTest {
			return "", "", nil // the test is in the hold already (a repeated post)
		}
		ids = append(ids, it.ServiceID)
	}
	if len(ids) == 0 {
		return stepGone, "", nil
	}
	startAt, perr := time.Parse(time.RFC3339, hold.Items[0].StartsAt)
	if perr != nil {
		return stepGone, "", nil
	}
	l := startAt.In(set.Loc)
	from := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, set.Loc)
	a, err := readAvailability(ids, 0, from, from.AddDate(0, 0, 2), 0)
	if err != nil {
		return "", "", err
	}
	svc := map[string]availService{}
	for _, s := range a.Services {
		svc[s.ID] = s
	}
	n := needsTest(hold.Items, svc, set)
	if n == nil {
		return "", "", nil
	}
	if n.OnlyAfter {
		ok, err := hasRecord(email, n.ServiceID, n.Day(set.Loc), n.ValidDays)
		if err != nil || ok {
			return "", "", err
		}
		return stepFirst, n.ServiceID, nil
	}
	valid, err := hasValidTest(email, n.ServiceID, n.Day(set.Loc), n.ValidDays)
	if err != nil || valid {
		return "", "", err
	}
	start, terr := time.Parse(time.RFC3339, formValue(p.V, "test_start"))
	if terr != nil {
		return stepTest, "", nil // no record found and no time picked: pick one
	}
	slot, ok, err := testSlotAt(*n, set, start.UTC())
	if err != nil {
		return "", "", err
	}
	if !ok {
		return stepTest, "", nil
	}
	added, err := addTestToHold(hold.ID, slot)
	switch {
	case isLostRace(err):
		return stepTest, "", nil // the time was taken meanwhile
	case err != nil:
		return "", "", err
	case !added:
		return stepGone, "", nil
	}
	return "", "", nil
}

// serveConfirm is POST /book/confirm: confirm the held booking of a hold
// whose details are saved (a retry), or a booking whose deposit a gift voucher
// covers in full. A held booking with a payment is never confirmed here
// otherwise. A hold whose
// time has lapsed still confirms when nobody took the time.
func serveConfirm(r sdk.HTTPRequest) sdk.HTTPResponse {
	p, res := readHoldPost(r)
	if res != nil {
		return *res
	}
	b := p.Lookup.Booking
	switch {
	case b == nil && p.Lookup.Hold != nil && p.Lookup.Hold.Live:
		return p.backToDetails("") // the details are not saved yet
	case b == nil:
		return p.goneAt(stepGone)
	}
	if b.Status == "held" && b.PaymentMode == "deposit" && b.DepositCents > 0 && b.PaidCents == 0 && b.VoucherCents >= b.DepositCents {
		return p.confirmByVoucher(b) // a gift voucher covers the whole deposit: there is no payment to wait for
	}
	if b.Status == "held" && b.PaymentMode != "none" {
		return p.backToDetails("") // a paid booking is confirmed by its payment only
	}
	set, bad := loadWriteSettings()
	if bad != nil {
		return formError(http.StatusServiceUnavailable)
	}
	out, err := confirmBooking(b.ID, set.ContactEmail)
	return p.afterConfirm(out, err)
}

// confirmByVoucher is the confirmation of a held booking whose gift voucher
// covers the deposit. It needs the policy tick, as the payment would. The
// voucher is spent in the statement that confirms; when it cannot pay any more
// (spent at the desk, expired meanwhile) nothing changes, the voucher is taken
// off the booking and the client is told on the pay step.
func (p publicPost) confirmByVoucher(b *bookingRef) sdk.HTTPResponse {
	if p.V.Get("agree") != "1" {
		return p.backToDetails("agree")
	}
	set, bad := loadWriteSettings()
	if bad != nil {
		return formError(http.StatusServiceUnavailable)
	}
	out, err := confirmByVoucher(b.ID, set.ContactEmail)
	if err == nil && out == outVoucher {
		if err := clearVoucher(b.ID); err != nil {
			return formError(http.StatusServiceUnavailable)
		}
		return p.backToDetails(stepVoucherChanged)
	}
	return p.afterConfirm(out, err)
}

// keepBirth seals the birth date and stores it for a client that has none yet
// and whose stored name is the typed one (case-insensitive): a client found by
// email alone is never given a date typed for another person.
// It fails open: a seal or database error leaves the booking as made, and
// nothing is logged (the value is never in a log line).
func keepBirth(clientID int64, name, birth string) {
	sealed, err := sealClient(clientID, sealBirth, birth)
	if err != nil || sealed == "" {
		return
	}
	_ = dbExec(`UPDATE sbk_clients SET birth_date = $2::text WHERE id = $1::bigint AND birth_date IS NULL AND lower(btrim(name)) = lower(btrim($3::text))`, clientID, sealed, name)
}
