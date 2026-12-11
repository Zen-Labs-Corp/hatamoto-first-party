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
	if h := p.Lookup.Hold; h != nil {
		for _, it := range h.Items {
			if it.Kind == itemKindTest {
				continue
			}
			services = append(services, it.ServiceID)
		}
	}
	return see303(pathSlots, holdQuery(services, "", "", step))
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
func guestFrom(v url.Values) (guestIn, bool) {
	g := guestIn{Name: formValue(v, "name"), Email: formValue(v, "email"), Phone: formValue(v, "phone"), OptIn: v.Get("optin") == "1"}
	switch {
	case !validName(g.Name, maxGuestName):
	case g.Email == "" || !validEmail(g.Email):
	case utf8.RuneCountInString(g.Phone) > maxGuestPhone || hasControl(g.Phone):
	case v.Get("policy") != "1":
	default:
		return g, true
	}
	return g, false
}

// serveDetails is POST /book/details: the client's details on a live hold.
// It adds the test visit when the rule needs one, writes the held booking and
// confirms it (no online payment in this part).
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
	g, ok := guestFrom(p.V)
	if !ok {
		return p.backToDetails(stepFix)
	}
	set, bad := loadWriteSettings()
	if bad != nil {
		return formError(http.StatusServiceUnavailable)
	}
	if step, err := ensureTest(p, hold, set, g.Email); err != nil {
		return formError(http.StatusServiceUnavailable)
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
		saved, err = saveDetails(hold.ID, ref, p.Secret, testRef, g, set.Currency)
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
	out, err := confirmBooking(*saved.ID, set.ContactEmail)
	return p.afterConfirm(out, err)
}

// ensureTest applies the test visit rule (contract section 10) to the hold
// before the booking is written. step is "" when the hold is fine as it is,
// or the step to send the client back to. A valid pass record for the email
// skips the test even when a time was picked.
func ensureTest(p publicPost, hold *heldVisit, set settings, email string) (step string, err error) {
	var ids []string
	for _, it := range hold.Items {
		if it.Kind == itemKindTest {
			return "", nil // the test is in the hold already (a repeated post)
		}
		ids = append(ids, it.ServiceID)
	}
	if len(ids) == 0 {
		return stepGone, nil
	}
	first, perr := time.Parse(time.RFC3339, hold.Items[0].StartsAt)
	if perr != nil {
		return stepGone, nil
	}
	l := first.In(set.Loc)
	from := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, set.Loc)
	a, err := readAvailability(ids, 0, from, from.AddDate(0, 0, 2), 0)
	if err != nil {
		return "", err
	}
	svc := map[string]availService{}
	for _, s := range a.Services {
		svc[s.ID] = s
	}
	n := needsTest(hold.Items, svc, set)
	if n == nil {
		return "", nil
	}
	valid, err := hasValidTest(email, n.ServiceID, n.Day(set.Loc), n.ValidDays)
	if err != nil || valid {
		return "", err
	}
	start, terr := time.Parse(time.RFC3339, formValue(p.V, "test_start"))
	if terr != nil {
		return stepTest, nil // no record found and no time picked: pick one
	}
	slot, ok, err := testSlotAt(*n, set, start.UTC())
	if err != nil {
		return "", err
	}
	if !ok {
		return stepTest, nil
	}
	added, err := addTestToHold(hold.ID, slot)
	switch {
	case isLostRace(err):
		return stepTest, nil // the time was taken meanwhile
	case err != nil:
		return "", err
	case !added:
		return stepGone, nil
	}
	return "", nil
}

// serveConfirm is POST /book/confirm: confirm the held booking of a hold
// whose details are saved (a retry; pay and vouchers reuse it). A hold whose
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
	set, bad := loadWriteSettings()
	if bad != nil {
		return formError(http.StatusServiceUnavailable)
	}
	out, err := confirmBooking(b.ID, set.ContactEmail)
	return p.afterConfirm(out, err)
}
