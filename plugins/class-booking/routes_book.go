package main

import (
	"net/http"
	"net/url"
	"strconv"

	"hatamoto.dev/sdk"
)

func init() {
	publicRoute("POST /terms/accept", serveTermsAccept)
	publicRoute("POST /book", serveBook)
}

// termsSQL stores the acceptance of one terms version once (the first time
// stays) and, when a name was given, saves it on the customer. $1 customer,
// $2 version, $3 name (” keeps the old one).
const termsSQL = `WITH a AS (INSERT INTO cb_terms_acceptances (customer_id, version) VALUES ($1::bigint, $2::int) ` +
	`ON CONFLICT (customer_id, version) DO NOTHING RETURNING id), ` +
	`n AS (UPDATE cb_customers SET name = $3::text WHERE id = $1::bigint AND $3::text <> '' RETURNING id) ` +
	`SELECT jsonb_build_object('stored', EXISTS (SELECT 1 FROM a))`

// sessionClassSQL is the class entry of a session, null when there is none.
const sessionClassSQL = `SELECT to_jsonb((SELECT class_id FROM cb_sessions WHERE id = $1::bigint))`

// maxCustomerName is the longest name a customer saves, in runes.
const maxCustomerName = 120

// bookPath is the place of a screen of /book.
func bookPath(session int64, step string) string {
	p := "/book?session=" + strconv.FormatInt(session, 10)
	if step != "" {
		p += "&step=" + step
	}
	return p
}

// seeBook is the 303 to a screen of /book.
func seeBook(session int64, step string, cookies []sdk.SetCookie) sdk.HTTPResponse {
	q := url.Values{"session": {strconv.FormatInt(session, 10)}}
	if step != "" {
		q.Set("step", step)
	}
	return see303("/book", q, cookies...)
}

// parseSessionID reads a session id of a form, 1..maxID.
func parseSessionID(s string) (int64, bool) {
	id, err := strconv.ParseInt(s, 10, 64)
	return id, err == nil && id >= 1 && id <= maxID
}

// peekSessionID reads the session of a post before its rules were applied,
// only to say where a sign-in returns to. It decides nothing else.
func peekSessionID(r sdk.HTTPRequest) int64 {
	if r.BodyB64 != "" || len(r.Body) > maxBodyBytes {
		return 0
	}
	v, err := url.ParseQuery(r.Body)
	if err != nil {
		return 0
	}
	id, _ := parseSessionID(v.Get("session"))
	return id
}

// bookingPost is the common start of the booking posts: the signed-in form
// rules, then the session of the form. back is the screen a sign-in returns
// to.
func bookingPost(r sdk.HTTPRequest, backStep string) (url.Values, *customerSession, []sdk.SetCookie, int64, *sdk.HTTPResponse) {
	back := ""
	if id := peekSessionID(r); id > 0 {
		back = bookPath(id, backStep)
	}
	v, sess, cookies, refuse := customerForm(r, back)
	if refuse != nil {
		return nil, nil, nil, 0, refuse
	}
	id, ok := parseSessionID(v.Get("session"))
	if !ok {
		res := plain(http.StatusBadRequest, http.StatusText(http.StatusBadRequest))
		return nil, nil, nil, 0, &res
	}
	return v, sess, cookies, id, nil
}

// serveTermsAccept answers POST /terms/accept: the tick for the current terms
// version and the optional name. A post without the tick goes back to the
// terms screen.
func serveTermsAccept(r sdk.HTTPRequest) sdk.HTTPResponse {
	v, sess, cookies, id, refuse := bookingPost(r, "terms")
	if refuse != nil {
		return *refuse
	}
	waitlist := v.Get("back") == "waitlist"
	if v.Get("accept") != "1" {
		return seeBook(id, "terms", cookies)
	}
	st, err := loadSettings()
	if err != nil {
		logStep("terms settings", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	name := capRunes(plainText(formValue(v, "name"), false), maxCustomerName)
	if err := dbJSON(termsSQL, &struct{}{}, sess.CustomerID, st.TermsVersion, name); err != nil {
		logStep("terms", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	if waitlist {
		return seeBook(id, "waitlist", cookies)
	}
	return seeBook(id, "confirm", cookies)
}

// bookStep is the screen a booking answer sends the customer to.
var bookStep = map[string]string{
	"booked": "booked", "already": "booked", "full": "waitlist", "terms": "terms",
	"no_payment": "pay", "changed": "confirm", "busy": "confirm",
	"places": "places", "age": "age", "included_party": "included_party",
	"closed": "", "members_only": "", // the page says why
}

// serveBook answers POST /book. The form says which source the confirm screen
// showed (expect); the customer is never charged with another one.
func serveBook(r sdk.HTTPRequest) sdk.HTTPResponse {
	v, sess, cookies, id, refuse := bookingPost(r, "")
	if refuse != nil {
		return *refuse
	}
	return bookSource(v, sess, cookies, id, v.Get("expect"))
}

// bookSource books the session of a form for the expected source. A desk
// booking owes the price of the product the form names when that is a drop-in
// or an intro the customer may have; the booked screen shows it (owingProduct).
func bookSource(v url.Values, sess *customerSession, cookies []sdk.SetCookie, id int64, expect string) sdk.HTTPResponse {
	switch expect {
	case "", "membership", "credit", "desk", "included":
		// a value to compare with what the server picks; never a choice
	default:
		return plain(http.StatusBadRequest, http.StatusText(http.StatusBadRequest))
	}
	st, err := loadSettings()
	if err != nil {
		logStep("book settings", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	var saved []savedAttendee
	if err := dbJSON(savedAttendeesSQL, &saved, sess.CustomerID); err != nil {
		logStep("book attendees", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	att, why, ok := parseAttendees(v, saved, st.MaxAttendees, now().In(st.Loc))
	if !ok {
		return plain(http.StatusBadRequest, http.StatusText(http.StatusBadRequest))
	}
	if why != "" {
		return seeBook(id, why, cookies)
	}
	var classID *string
	if err := dbJSON(sessionClassSQL, &classID, id); err != nil {
		logStep("book class", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	if classID == nil {
		return seeBook(id, "", cookies)
	}
	category := classCategory(*classID)
	// A desk booking needs a product that fits it: the server decides, not the form.
	allowDesk, deskID := st.PayAtDesk, int64(0)
	if allowDesk && (expect == "desk" || expect == "") {
		owing, err := deskOwing(sess.CustomerID, v.Get("product"), category, len(att) > 1)
		if err != nil {
			logStep("book products", err)
			if expect == "desk" {
				return plain(http.StatusServiceUnavailable, "try again later")
			}
			owing = nil // not asked for the desk: the booking path decides
		}
		if owing == nil {
			allowDesk = false
		} else {
			deskID = owing.ID
		}
	}
	res, err := bookSeat(bookArgs{
		Session: id, Customer: sess.CustomerID, Category: category, DeskProduct: deskID,
		AllowDesk: allowDesk, TermsVersion: st.TermsVersion, OpensBefore: opensBefore(st, now()),
		TZ: st.Loc.String(), Expect: expect, Level: sess.Level, Tiers: sess.Tiers, Attendees: att,
	})
	if err != nil {
		logStep("book", err)
		return seeBook(id, "", cookies)
	}
	if res.Reason == "booked" && res.Source == "desk" {
		if deskID > 0 {
			q := url.Values{"session": {strconv.FormatInt(id, 10)}, "step": {"booked"}, "owing": {strconv.FormatInt(deskID, 10)}}
			return see303("/book", q, cookies...)
		}
	}
	if res.Reason == "no_payment" && len(att) > 1 {
		return seeBook(id, "credits", cookies) // a party pays with credits or at the desk, never an intro
	}
	return seeBook(id, bookStep[res.Reason], cookies) // closed: no step
}

// deskOwing is the product a desk booking owes (see deskProduct): the product
// of the form when it fits, else the cheapest drop-in, else an intro the
// customer may have; nil when nothing fits. An error means the products or the
// intro check could not be read. A party (more than one attendee) owes a
// drop-in only: an intro is for one person.
func deskOwing(customer int64, raw, category string, party bool) (*product, error) {
	products, err := loadProducts()
	if err != nil {
		return nil, err
	}
	used, err := introBars(products, customer, category)
	if err != nil {
		return nil, err
	}
	named, _ := parseSessionID(raw)
	return deskProduct(products, named, category, used || party), nil
}
