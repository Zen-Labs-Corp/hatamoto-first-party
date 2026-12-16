package main

import (
	"net/mail"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

// enquiryIn is a validated enquiry form.
type enquiryIn struct {
	Day                                         civilDate
	Time                                        string
	Party                                       int
	Space                                       spaceView
	HasSpace                                    bool
	Occasion, Budget, Name, Email, Phone, Notes string
}

// enquiryHorizonDays is how far ahead an enquiry may ask for a date.
const enquiryHorizonDays = 730

// enquiryFrom validates the form. It returns the enquiry, or the code of the
// first field that is wrong (a key of enquiryText or fieldText) and the zero
// value. The space must be a published one; the name, email and phone follow
// the rules of the booking details form.
func enquiryFrom(v url.Values, s engineSettings) (enquiryIn, string) {
	var e enquiryIn
	day, ok := parseDate(v.Get("date"))
	t := today(s.Loc)
	if !ok || day.key() < t.key() || day.key() > t.addDays(enquiryHorizonDays).key() {
		return enquiryIn{}, "date"
	}
	e.Day = day
	if tm := strings.TrimSpace(v.Get("time")); tm != "" {
		if _, ok := minutes(tm); !ok {
			return enquiryIn{}, "error"
		}
		e.Time = tm
	}
	party := readFlow(v.Get).Party // 1..1000 or 0
	if party < 1 {
		return enquiryIn{}, "party"
	}
	e.Party = party
	if slug := strings.TrimSpace(v.Get("space")); slug != "" {
		sp, found, err := spaceBySlug(slug)
		switch {
		case err != nil:
			logStep("enquiry spaces", err)
			return enquiryIn{}, "error"
		case !found:
			return enquiryIn{}, "space"
		}
		e.Space, e.HasSpace = sp, true
	}
	e.Occasion = strings.TrimSpace(v.Get("occasion"))
	e.Budget = strings.TrimSpace(v.Get("budget"))
	e.Notes = strings.TrimSpace(strings.ReplaceAll(v.Get("notes"), "\r\n", "\n"))
	if !freeText(e.Occasion, 80, false) {
		return enquiryIn{}, "occasion"
	}
	if !freeText(e.Budget, 40, false) {
		return enquiryIn{}, "budget"
	}
	if !freeText(e.Notes, 1000, true) {
		return enquiryIn{}, "notes"
	}
	e.Name = strings.TrimSpace(v.Get("name"))
	e.Email = strings.TrimSpace(v.Get("email"))
	e.Phone = strings.TrimSpace(v.Get("phone"))
	if !validText(e.Name, 100) {
		return enquiryIn{}, "name"
	}
	addr, err := mail.ParseAddress(e.Email)
	if err != nil || addr.Address != e.Email || len(e.Email) > 254 || !strings.Contains(e.Email[strings.LastIndex(e.Email, "@"):], ".") {
		return enquiryIn{}, "email"
	}
	e.Email = strings.ToLower(e.Email)
	if len(e.Phone) > 30 || strings.IndexFunc(e.Phone, func(r rune) bool { return !phoneChars(r) }) >= 0 {
		return enquiryIn{}, "phone"
	}
	return e, ""
}

// freeText accepts valid UTF-8 of at most max runes with no control character
// (a newline only when lines is set). Empty is fine.
func freeText(s string, max int, lines bool) bool {
	if utf8.RuneCountInString(s) > max || !utf8.ValidString(s) {
		return false
	}
	return strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) && !(lines && r == '\n') }) < 0
}

const (
	maxEnquiriesPerEmailDay = 3
	maxEnquiriesPerHour     = 30
)

// insertEnquirySQL ($1 day, $2 time, $3 party, $4 space slug, $5 space name,
// $6 area code, $7 exclusive, $8 occasion, $9 budget, $10 name, $11 email, $12
// phone, $13 notes, $14 cap per email and day, $15 cap per hour) inserts the
// enquiry only under both caps, in one statement, and tells the counts.
const insertEnquirySQL = `WITH c AS (SELECT (SELECT count(*) FROM tb_enquiries WHERE email = lower($11::text) AND created_at > now() - interval '24 hours') AS mine,
  (SELECT count(*) FROM tb_enquiries WHERE created_at > now() - interval '1 hour') AS recent),
i AS (INSERT INTO tb_enquiries (day, at_time, party, space_slug, space_name, area_code, exclusive, occasion, budget, name, email, phone, notes)
  SELECT $1::date, $2::text, $3::int, $4::text, $5::text, $6::text, $7::bool, $8::text, $9::text, $10::text, lower($11::text), $12::text, $13::text
  FROM c WHERE c.mine < $14::int AND c.recent < $15::int RETURNING id)
SELECT jsonb_build_object('id', (SELECT id FROM i), 'mine', (SELECT mine FROM c), 'recent', (SELECT recent FROM c))`

// markMailedSQL ($1 id, $2 owner mailed, $3 guest mailed) records which mails
// went out.
const markMailedSQL = `UPDATE tb_enquiries SET owner_mailed = $2::bool, guest_mailed = $3::bool, updated_at = now() WHERE id = $1::bigint`

// insertEnquiry stores the enquiry. The outcome is stored, limit (too many from
// this email) or busy (too many on the site this hour).
func insertEnquiry(e enquiryIn) (id int64, outcome string, err error) {
	var res struct {
		ID     *int64 `json:"id"`
		Mine   int    `json:"mine"`
		Recent int    `json:"recent"`
	}
	err = dbJSON(insertEnquirySQL, &res, e.Day.String(), e.Time, e.Party, e.Space.Slug, e.Space.Name, e.Space.AreaCode, e.Space.Exclusive,
		e.Occasion, e.Budget, e.Name, e.Email, e.Phone, e.Notes, maxEnquiriesPerEmailDay, maxEnquiriesPerHour)
	switch {
	case err != nil:
		return 0, "", err
	case res.ID != nil:
		return *res.ID, "stored", nil
	case res.Mine >= maxEnquiriesPerEmailDay:
		return 0, "limit", nil
	}
	return 0, "busy", nil
}
