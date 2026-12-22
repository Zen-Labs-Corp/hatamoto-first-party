package main

import (
	"bytes"
	"strings"
	"time"
)

// Reminder and thank-you mails of slot bookings. They are timed from the slot
// (slots.starts_at, slots.ends_at) and email_sends.ref_id holds slots.id, so a
// guest with bookings on two times gets one mail for each. Plain events keep
// ref_id 0 and the fan-outs of automations.go.

// composeTimed sends a reminder or thank-you: slot bookings (ref_id = slots.id) get the time of
// their slot in the slot's zone; 0.6 events (ref_id 0) keep composeAuto.
func composeTimed(s sendRow) (outMail, bool, error) {
	if s.RefID > 0 {
		return composeSlotAuto(s)
	}
	return composeAuto(s)
}

// fanoutSlotReminders mails the people of times that start within the reminder
// window. Orders placed inside the window are left out: their confirmation
// just told them.
func fanoutSlotReminders(a automations, over func() bool) {
	if !a.Reminder || over() {
		return
	}
	_ = dbExec(slotFanoutSQL("reminder", `sl.starts_at > now() AND sl.starts_at <= now() + make_interval(hours => $1)
  AND o.created_at < sl.starts_at - make_interval(hours => $1)`, "$2"), a.ReminderHours, fanoutLimit)
}

// fanoutSlotThanks mails the people of times that ended in the last 48 hours.
func fanoutSlotThanks(a automations, over func() bool) {
	if !a.Thanks || over() {
		return
	}
	_ = dbExec(slotFanoutSQL("thanks", `sl.ends_at <= now() AND sl.ends_at > now() - interval '48 hours'`, "$1"), fanoutLimit)
}

func slotFanoutSQL(kind, slotWhere, limitArg string) string {
	return `INSERT INTO email_sends (kind, ref_id, event_id, order_id, email_hash, code)
SELECT DISTINCT ON (sl.id, lower(o.email)) '` + kind + `', sl.id, sl.entity_id, o.id, ` + hashSQL + `, ` + codeSQL + `
FROM slots sl JOIN orders o ON o.slot_id = sl.id
WHERE sl.status <> 'cancelled' AND ` + slotWhere + ` AND ` + recipientSQL + `
  AND NOT EXISTS (SELECT 1 FROM email_sends s WHERE s.kind = '` + kind + `' AND s.ref_id = sl.id AND s.email_hash = ` + hashSQL + `)
ORDER BY sl.id, lower(o.email), o.id
LIMIT ` + limitArg + `
ON CONFLICT DO NOTHING`
}

// slotFacts is a slot as a mail needs it.
type slotFacts struct {
	Starts    time.Time `json:"starts_at"`
	Ends      time.Time `json:"ends_at"`
	Status    string    `json:"status"`
	Taken     int       `json:"taken"`
	MinGuests int       `json:"min_guests"`
	Reason    string    `json:"reason"` // the owner's words for a cancelled time
	TZ        string    `json:"tz"`     // the zone of the slot's schedule, else of the entry's first schedule, else empty
}

// readSlotFacts reads one slot; nil when it is gone.
func readSlotFacts(id int64) (*slotFacts, error) {
	var f *slotFacts
	err := dbJSON(`SELECT coalesce((SELECT jsonb_build_object('starts_at', sl.starts_at, 'ends_at', sl.ends_at, 'status', sl.status, 'taken', sl.taken,
    'min_guests', coalesce(sc.min_guests, 0), 'reason', coalesce(sl.cancel_reason, ''), 'tz', coalesce(sc.time_zone, ''))
  FROM slots sl LEFT JOIN schedules sc ON sc.id = coalesce(sl.schedule_id, (SELECT min(x.id) FROM schedules x WHERE x.entity_id = sl.entity_id))
  WHERE sl.id = $1), 'null'::jsonb)`, &f, id)
	return f, err
}

// slotZone is the zone of the time zone rule: the slot's schedule, else the
// entry's first schedule (both in f.TZ), else the entry's time_zone, else UTC.
func slotZone(f slotFacts, e slotEntry) *time.Location {
	for _, name := range []string{f.TZ, e.TimeZone} {
		if name == "" {
			continue
		}
		if loc, err := time.LoadLocation(name); err == nil {
			return loc
		}
	}
	return time.UTC
}

// zoneCity names a zone by its city: Europe/Lisbon is Lisbon.
func zoneCity(loc *time.Location) string {
	name := loc.String()
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	return strings.ReplaceAll(name, "_", " ")
}

// slotWhen says when a slot takes place, in the zone, and the zone's city.
func slotWhen(f slotFacts, loc *time.Location) (when, zone string) {
	const layout = "Mon 2 Jan 2006, 15:04"
	s, e := f.Starts.In(loc), f.Ends.In(loc)
	when = s.Format(layout) + " to " + e.Format("15:04")
	if s.YearDay() != e.YearDay() || s.Year() != e.Year() {
		when = s.Format(layout) + " to " + e.Format(layout)
	}
	return when, "All times are in " + zoneCity(loc) + " time."
}

// composeSlotAuto builds the reminder or thank-you of one booked time. It is
// not sent, and its queued row is deleted, when the entry or the order is
// gone, the time is cancelled, or the window of the mail no longer holds.
func composeSlotAuto(s sendRow) (m outMail, ok bool, err error) {
	o, err := readOrderMail(s.OrderID)
	if err != nil || o == nil || o.Anonymised || o.Email == "" || len(o.Tickets) == 0 {
		return outMail{}, false, err
	}
	key, err := hmacSecret()
	if err != nil {
		return outMail{}, false, err
	}
	set := loadSettings()
	f, err := readSlotFacts(s.RefID)
	if err != nil {
		return outMail{}, false, err
	}
	var entry slotEntry
	var found bool
	if f != nil {
		if entry, found, err = readSlotEntry(s.EventID); err != nil {
			return outMail{}, false, err
		}
	}
	origin := originOf(entry.URL, set.SiteURL)
	if f != nil && found && origin == "" {
		return outMail{}, false, nil
	}
	// A guest who moved to another time gets no reminder for the old one.
	due := f != nil && found && f.Status != "cancelled" && o.SlotID == s.RefID
	if due && s.Kind == "thanks" {
		due = !f.Ends.After(now())
	} else if due {
		a, err := loadAutomations()
		if err != nil {
			return outMail{}, false, err
		}
		due = f.Starts.After(now()) && !f.Starts.After(now().Add(time.Duration(a.ReminderHours)*time.Hour))
	}
	if !due {
		// Deleted, not skipped: a skipped row counts as sent for the fan-out.
		return outMail{}, false, dbExec(`DELETE FROM email_sends WHERE id = $1 AND status = 'queued'`, s.ID)
	}
	loc := slotZone(*f, entry)
	when, zoneLine := slotWhen(*f, loc)
	title := entry.Name
	d := autoData{Greeting: greeting(o.Name), Signature: set.SenderName, Note: unsubscribeNote, Unsub: unsubscribeURL(origin, key, s.Code)}
	var subject string
	switch s.Kind {
	case "reminder":
		subject = "Reminder: " + title + ", " + when
		d.Lines = append(d.Lines, "A reminder that your time for "+title+" is coming up.", "When: "+when, zoneLine)
		if meet := entry.Meet; !meet.empty() {
			if text := meet.text(); text != "" {
				d.Lines = append(d.Lines, "Meet at "+text+".")
			}
			if meet.Directions != "" {
				d.Lines = append(d.Lines, meet.Directions)
			}
		}
		for _, t := range o.Tickets {
			d.Links = append(d.Links, pageLink{ticketURL(origin, signCode(key, kindTicket, t.Code)), "Your ticket (" + plainText(t.TypeName, false) + ")"})
		}
		if u := entry.Meet.mapURL(); u != "" {
			d.Links = append(d.Links, pageLink{u, "Open in maps"})
		}
		d.Links = append(d.Links, pageLink{ticketURL(origin, signCode(key, kindTicket, o.Tickets[0].Code)) + "/event.ics", "Add to calendar"})
	case "thanks":
		subject = "Thank you for coming to " + title
		d.Lines = append(d.Lines, "Thank you for coming to "+title+" on "+when+". We hope to see you again.", zoneLine)
		if set.ReviewURL != "" {
			d.Lines = append(d.Lines, "Tell others how it went:")
			d.Links = append(d.Links, pageLink{set.ReviewURL, "Leave a review"})
		}
	default:
		return outMail{}, false, nil
	}
	var buf bytes.Buffer
	if err := autoTmpl.Execute(&buf, d); err != nil {
		return outMail{}, false, err
	}
	return outMail{To: o.Email, Subject: subject, Text: d.text(), HTML: buf.String()}, true, nil
}
