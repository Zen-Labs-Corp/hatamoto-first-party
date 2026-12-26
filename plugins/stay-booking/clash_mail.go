package main

import "strings"

// clashMailSQL ($1 event id) reads what the clash email says: the channel, the
// room type's name, the clashing nights and the codes of the bookings that own
// them now (a confirmed or phone booking by its nights, an unpaid one through
// its live hold). The feed address and the event's summary are never selected.
const clashMailSQL = `SELECT COALESCE((SELECT jsonb_build_object('channel', f.channel, 'room', rt.name,
    'first', (SELECT min(k.night) FROM stay_ical_clashes k WHERE k.event_id = e.id),
    'end', (SELECT max(k.night) + 1 FROM stay_ical_clashes k WHERE k.event_id = e.id),
    'codes', (SELECT COALESCE(jsonb_agg(DISTINCT b.code), '[]'::jsonb) FROM stay_ical_clashes k
      JOIN stay_nights n ON n.night = k.night AND n.unit_id IN (SELECT su.id FROM stay_units su WHERE su.room_type_id = f.room_type_id)
      JOIN stay_bookings b ON b.id = n.booking_id OR (n.booking_id IS NULL AND n.hold_id IS NOT NULL AND n.expires_at > now() AND b.hold_id = n.hold_id)
      WHERE k.event_id = e.id))
  FROM stay_ical_events e JOIN stay_ical_feeds f ON f.id = e.feed_id JOIN stay_room_types rt ON rt.id = f.room_type_id
  WHERE e.id = $1), 'null'::jsonb)`

// clashMailInfo is the row of clashMailSQL.
type clashMailInfo struct {
	Channel string   `json:"channel"`
	Room    string   `json:"room"`
	First   string   `json:"first"`
	End     string   `json:"end"`
	Codes   []string `json:"codes"`
}

// composeClashMail builds the owner's email for a channel booking that landed on
// nights already booked here. ref is the event id. ok is false when there is
// nothing to send: the event is gone, no booking owns its clash nights any more,
// or there is no contact email (logged, fixed words).
func composeClashMail(ref int64) (outMail, bool, error) {
	var info *clashMailInfo
	if err := dbJSON(clashMailSQL, &info, ref); err != nil {
		return outMail{}, false, err
	}
	if info == nil || len(info.Codes) == 0 || info.First == "" {
		return outMail{}, false, nil
	}
	s := loadFlowSettings()
	if s.ContactEmail == "" {
		logLine("stay-booking mail " + mailOwnerChannelClash + " skipped: no contact email")
		return outMail{}, false, nil
	}
	channel, room := channelLabel(info.Channel), plainText(info.Room, false)
	codes := strings.Join(info.Codes, ", ")
	nights := fullDate(info.First) + " to " + fullDate(info.End)
	doc := mailDoc{To: s.ContactEmail,
		Subject: "Channel booking on booked nights: " + room,
		Lead: []string{"The " + channel + " calendar for " + room + " has a stay from " + nights +
			" on nights already booked here (" + codes + "). Nothing was changed or cancelled. Please check with the channel and the guest."},
		Rows: [][2]string{{"Channel", channel}, {"Room", room}, {"Nights", nights}, {"Bookings", codes}}}
	return doc.out()
}
