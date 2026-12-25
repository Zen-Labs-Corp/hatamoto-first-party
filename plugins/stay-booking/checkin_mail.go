package main

import "time"

// queuePrearrival queues one check-in email for every confirmed booking that
// arrives within checkin_days_before days and has not been mailed or checked
// in. The claim (prearrival_sent_at) and the queue row are one statement, so
// two overlapping runs never queue a booking twice. The email is an opt-in:
// it goes out only when a registration form is chosen (preset other than
// "off") and checkin_days_before is above 0.
func queuePrearrival() error {
	s, ok := loadCheckinSettings()
	if !ok || s.Preset == "off" || s.DaysBefore == 0 {
		return nil
	}
	today := hotelToday(s.Flow.Loc)
	d, err := time.Parse(dateLayout, today)
	if err != nil {
		return err
	}
	until := d.AddDate(0, 0, s.DaysBefore).Format(dateLayout)
	var queued []int64
	return dbJSON(`WITH due AS (SELECT b.id FROM stay_bookings b LEFT JOIN stay_checkin c ON c.booking_id = b.id
  WHERE b.status = 'confirmed' AND b.check_in BETWEEN $1::date AND $2::date
    AND (c.booking_id IS NULL OR (c.status <> 'done' AND c.prearrival_sent_at IS NULL))
  ORDER BY b.check_in, b.id LIMIT 50),
ins AS (INSERT INTO stay_checkin (booking_id, prearrival_sent_at) SELECT id, $3::timestamptz FROM due
  ON CONFLICT (booking_id) DO UPDATE SET prearrival_sent_at = EXCLUDED.prearrival_sent_at
  WHERE stay_checkin.prearrival_sent_at IS NULL AND stay_checkin.status <> 'done'
  RETURNING booking_id),
q AS (INSERT INTO stay_mail_queue (kind, ref_id, payload) SELECT 'checkin_invite', booking_id, '' FROM ins RETURNING ref_id)
SELECT COALESCE(jsonb_agg(ref_id), '[]'::jsonb) FROM q`, &queued, today, until, now().UTC().Format(time.RFC3339))
}

// checkinInviteDoc is the pre-arrival email: the greeting, the stay and the
// link. It carries no guest field and no registration data. A booking that is
// no longer confirmed, or a link that cannot be made, sends nothing.
func checkinInviteDoc(b *bookingView, s flowSettings, f roomFact) (mailDoc, bool) {
	if b.Status != "confirmed" {
		return mailDoc{}, false
	}
	origin := originOf(b.SiteOrigin)
	if origin == "" {
		origin = siteOrigin()
	}
	tok, err := checkinToken(b.Secret)
	if err != nil || origin == "" {
		return mailDoc{}, false
	}
	subject := "Check in online for your stay"
	if s.Base.HotelName != "" {
		subject += " at " + plainText(s.Base.HotelName, false)
	}
	hello := "Hi"
	if first := firstNameOf(b.GuestName); first != "" {
		hello += " " + first
	}
	rows := [][2]string{{"Booking", b.Code}}
	if f.ID != "" {
		label := "Room"
		if f.home() {
			label = "Home"
		}
		rows = append(rows, [2]string{label, plainText(f.Name, false)})
	}
	rows = append(rows, [2]string{"Dates", dateRange(b.CheckIn, b.CheckOut)})
	links := [][2]string{{"Check in online", checkinURL(origin, tok)}}
	if guideReady(f) { // the invite goes first, so it carries the stay link too
		if key, err := hmacSecret(); err == nil {
			links = append(links, [2]string{"Your stay and house guide", stayURL(origin, signCode(key, kindBooking, b.Secret))})
		}
	}
	return mailDoc{Subject: subject,
		Lead:  []string{hello + ", you arrive on " + arriveOn(b.CheckIn) + ".", "Two minutes now saves the queue at the desk."},
		Rows:  rows,
		Links: links,
		Foot:  hotelFoot(s)}, true
}
