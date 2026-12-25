package main

import (
	"encoding/json"
	"time"
)

// homeTypesSQL lists the active whole-home room types (a JSON array of ids).
// A hotel has none.
const homeTypesSQL = `SELECT COALESCE(jsonb_agg(id ORDER BY id), '[]'::jsonb) FROM stay_room_types WHERE stay_kind = 'entire_place' AND active`

// stayInfoIDsSQL lists the room types that have a stay info row (a JSON array of ids).
const stayInfoIDsSQL = `SELECT COALESCE(jsonb_agg(room_type_id ORDER BY room_type_id), '[]'::jsonb) FROM stay_info`

// queueGuideSQL queues one guide_ready email for every confirmed booking of a
// guide-ready home that arrives inside the window and has had no check-in
// email. The once-marker is the stay_meta key 'gm:<booking id>', inserted in
// the same statement (markers of stays that ended over 30 days ago are pruned).
// When the check-in email is on ($5), the same statement claims
// prearrival_sent_at, so the check-in step does not send a second email.
// $1 is the hotel-local today (date), $2 today plus guide_days_before (date),
// $3 a JSON array of the guide-ready room type ids, $4 now (RFC 3339),
// $5 whether the check-in email is on (a preset is chosen and days before > 0).
const queueGuideSQL = `WITH gone AS (DELETE FROM stay_meta m WHERE m.key LIKE 'gm:%' AND NOT EXISTS (
    SELECT 1 FROM stay_bookings b WHERE 'gm:' || b.id = m.key AND b.check_out >= $1::date - 30) RETURNING 1),
due AS (SELECT b.id FROM stay_bookings b LEFT JOIN stay_checkin c ON c.booking_id = b.id
  WHERE b.status = 'confirmed' AND b.check_in BETWEEN $1::date AND $2::date
    AND b.room_type_id IN (SELECT jsonb_array_elements_text($3::jsonb))
    AND (c.booking_id IS NULL OR c.prearrival_sent_at IS NULL)
    AND NOT EXISTS (SELECT 1 FROM stay_meta m WHERE m.key = 'gm:' || b.id)
  ORDER BY b.check_in, b.id LIMIT 50),
mark AS (INSERT INTO stay_meta (key, value) SELECT 'gm:' || id, $4::text FROM due ON CONFLICT (key) DO NOTHING RETURNING substr(key, 4)::bigint AS id),
ck AS (INSERT INTO stay_checkin (booking_id, prearrival_sent_at) SELECT id, $4::timestamptz FROM mark WHERE $5::bool
  ON CONFLICT (booking_id) DO UPDATE SET prearrival_sent_at = EXCLUDED.prearrival_sent_at WHERE stay_checkin.prearrival_sent_at IS NULL RETURNING 1)
INSERT INTO stay_mail_queue (kind, ref_id, payload) SELECT 'guide_ready', id, '' FROM mark`

// queueGuideMail queues the guide_ready emails (at most 50 per run). A hotel
// has no whole home: one read and no write. Homes with neither a house guide
// nor stay info are skipped. The step runs before queuePrearrival, so a booking
// gets either this email (which claims the check-in email) or the check-in
// invitation, never both.
func queueGuideMail() error {
	var homes []string
	if err := dbJSON(homeTypesSQL, &homes); err != nil || len(homes) == 0 {
		return err
	}
	facts, err := roomFacts(homes)
	if err != nil {
		return err
	}
	var withInfo []string
	if err := dbJSON(stayInfoIDsSQL, &withInfo); err != nil {
		return err
	}
	has := map[string]bool{}
	for _, id := range withInfo {
		has[id] = true
	}
	ready := []string{}
	for _, id := range homes {
		if f, ok := facts[id]; ok && (len(f.Guide) > 0 || has[id]) {
			ready = append(ready, id)
		}
	}
	if len(ready) == 0 {
		return nil
	}
	list, err := json.Marshal(ready)
	if err != nil {
		return err
	}
	s := loadFlowSettings()
	today := hotelToday(s.Loc)
	d, err := time.Parse(dateLayout, today)
	if err != nil {
		return err
	}
	until := d.AddDate(0, 0, int(s.Base.GuideDaysBefore)).Format(dateLayout)
	cs, ok := loadCheckinSettings()
	checkinOn := ok && cs.Preset != "off" && cs.DaysBefore > 0
	return dbExec(queueGuideSQL, today, until, string(list), now().UTC().Format(time.RFC3339), checkinOn)
}

// guideReadyDoc is the pre-arrival email of a whole home: the greeting, the
// stay and the links to the stay page and, when the booking can check in, to
// online check-in. It carries no address, code or wifi, only links. A booking
// that is no longer confirmed, or links that cannot be made, send nothing.
func guideReadyDoc(b *bookingView, s flowSettings, f roomFact) (mailDoc, bool) {
	if b.Status != "confirmed" {
		return mailDoc{}, false
	}
	origin := originOf(b.SiteOrigin)
	if origin == "" {
		origin = siteOrigin()
	}
	key, err := hmacSecret()
	if err != nil || origin == "" {
		return mailDoc{}, false
	}
	home := plainText(f.Name, false)
	if home == "" {
		home = "your home"
	}
	hello := "Hi"
	if first := firstNameOf(b.GuestName); first != "" {
		hello += " " + first
	}
	links := [][2]string{{"Your stay and house guide", stayURL(origin, signCode(key, kindBooking, b.Secret))}}
	if href := newCheckinLinker(hotelToday(s.Loc)).url(b.Secret, b.Status, b.CheckOut, b.SiteOrigin); href != "" {
		links = append(links, [2]string{"Check in online", href})
	}
	return mailDoc{Subject: "Your stay at " + home,
		Lead:  []string{hello + ", you arrive on " + arriveOn(b.CheckIn) + ".", "Your arrival details and the house guide are on your stay page."},
		Rows:  [][2]string{{"Booking", b.Code}, {"Home", home}, {"Dates", dateRange(b.CheckIn, b.CheckOut)}},
		Links: links,
		Foot:  hotelFoot(s)}, true
}
