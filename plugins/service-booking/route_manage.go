package main

import (
	"net/http"
	"net/url"
	"time"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/service-booking/slots"
	"hatamoto.dev/sdk"
)

// managePost is the checked start of a post on the manage page: the site
// origin is known, the form parses, and its token is a booking token. Booking
// is nil for a token that opens nothing.
type managePost struct {
	V       url.Values
	Key     []byte
	Token   string
	Booking *flowBooking
}

func readManagePost(r sdk.HTTPRequest) (managePost, *sdk.HTTPResponse) {
	var g managePost
	reply := func(res sdk.HTTPResponse) (managePost, *sdk.HTTPResponse) { return g, &res }
	origin := siteOrigin()
	if origin == "" {
		return reply(formError(http.StatusServiceUnavailable)) // the site address is not known: closed, not guessed
	}
	v, status := parseForm(r, origin)
	if status != 0 {
		return reply(formError(status))
	}
	g.V = v
	key, err := hmacSecret()
	if err != nil {
		return reply(formError(http.StatusServiceUnavailable))
	}
	g.Key, g.Token = key, formValue(v, qToken)
	b, _, err := bookingByToken(key, kindBooking, g.Token)
	if err != nil {
		return reply(formError(http.StatusServiceUnavailable))
	}
	g.Booking = b
	return g, nil
}

// back is the redirect to the manage page of the booking, with a step and the
// day the client was looking at.
func (g managePost) back(step, date string) sdk.HTTPResponse {
	q := url.Values{qToken: {g.Token}}
	if step != "" {
		q.Set(qStep, step)
	}
	if _, ok := parseDate(date); ok {
		q.Set(qDate, date)
	}
	return see303(pathManage, q)
}

// serviceIDs are the services of the visit, in order.
func (b *flowBooking) serviceIDs() []string {
	ids := make([]string, 0, len(b.Items))
	for _, it := range b.Items {
		ids = append(ids, it.ServiceID)
	}
	return ids
}

// testFloor is the earliest start the treatment may move to: the end of its
// test visit plus the lead time its service asks for. The zero time when there
// is no test visit.
func (b *flowBooking) testFloor(services []availService, set settings) time.Time {
	var floor time.Time
	for _, t := range b.Tests {
		if end := parseUTC(t.EndsAt); end.After(floor) {
			floor = end
		}
	}
	if floor.IsZero() {
		return floor
	}
	lead := set.TestLeadHours
	for _, s := range services {
		if s.RequiresServiceID != "" && s.RequiresLeadHours != nil {
			lead = *s.RequiresLeadHours
		}
	}
	return floor.Add(time.Duration(lead) * time.Hour)
}

// serveMove is POST /my-booking/move: the client picked another time for the
// same person. Every refusal is a redirect to the manage page with a step; a
// time that is taken leaves the old time as it was.
func serveMove(r sdk.HTTPRequest) sdk.HTTPResponse {
	g, res := readManagePost(r)
	if res != nil {
		return *res
	}
	b, date := g.Booking, formValue(g.V, qDate)
	if b == nil {
		return g.back("", "")
	}
	set, bad := loadWriteSettings()
	if bad != nil {
		return formError(http.StatusServiceUnavailable)
	}
	switch {
	case b.Status != "confirmed" || len(b.Items) == 0:
		return g.back(stepGone, "")
	case !b.start().After(now()):
		return g.back(stepPast, "")
	case inWindow(b.start(), set):
		return g.back(stepCall, "")
	}
	start, err := time.Parse(time.RFC3339, formValue(g.V, "start"))
	if err != nil || start.Unix()%300 != 0 {
		return g.back(stepTaken, date)
	}
	start = start.UTC()
	day := localMidnight(start.In(set.Loc), set.Loc)
	avail, err := readAvailability(b.serviceIDs(), b.StaffID, day, day.AddDate(0, 0, 2), b.ID)
	if err != nil {
		return formError(http.StatusServiceUnavailable)
	}
	if !avail.complete(len(b.Items)) {
		return g.back(stepGone, "")
	}
	candidates := slots.At(avail.input(set, b.StaffID), start)
	if len(candidates) == 0 {
		return g.back(stepTaken, date)
	}
	slot := candidates[0]
	if start.Before(b.testFloor(avail.Services, set)) {
		return g.back(stepTest, date)
	}
	if slot.Start.Equal(b.start()) {
		return g.back(stepMoved, "") // already there: a repeated post
	}
	moved, err := moveBooking(b.ID, slot, b.Moves, set.ContactEmail)
	switch {
	case isLostRace(err):
		return g.back(stepTaken, date)
	case err != nil:
		return formError(http.StatusServiceUnavailable)
	case !moved:
		// The booking changed since it was read. If it now sits at the chosen
		// time (a double post), that is the answer; else the time is not ours.
		if cur, _, err := bookingByToken(g.Key, kindBooking, g.Token); err == nil && cur != nil && cur.Status == "confirmed" && cur.start().Equal(slot.Start) {
			return g.back(stepMoved, "")
		}
		return g.back(stepGone, "")
	}
	return g.back(stepMoved, "")
}

// serveCancelBooking is POST /my-booking/cancel. A cancel is allowed until the visit starts;
// a repeat is the same answer.
func serveCancelBooking(r sdk.HTTPRequest) sdk.HTTPResponse {
	g, res := readManagePost(r)
	if res != nil {
		return *res
	}
	b := g.Booking
	if b == nil {
		return g.back("", "")
	}
	set, bad := loadWriteSettings()
	if bad != nil {
		return formError(http.StatusServiceUnavailable)
	}
	switch b.Status {
	case "cancelled":
		return g.back(stepCancelled, "")
	case "confirmed":
	default:
		return g.back(stepGone, "")
	}
	if !b.start().After(now()) {
		return g.back(stepPast, "")
	}
	// Outside the window the deposit is given back, inside it is kept: the same
	// clock and window as the page text.
	cancelled, err := cancelBooking(b.ID, set.ContactEmail, !inWindow(b.start(), set))
	if err != nil {
		return formError(http.StatusServiceUnavailable)
	}
	if cancelled { // the cancel is committed: Stripe is asked after, and never decides the answer
		logRefund(runRefunds(newDeadline(6*time.Second), b.ID))
	}
	if !cancelled { // someone else got there first: say what the booking is now
		if cur, _, err := bookingByToken(g.Key, kindBooking, g.Token); err != nil || cur == nil || cur.Status != "cancelled" {
			return g.back(stepGone, "")
		}
	}
	return g.back(stepCancelled, "")
}
