package main

// slotBooking is what every guest-facing view of a booked time shows: the
// time in its zone and the meeting point of the entry.
type slotBooking struct {
	Entry    slotEntry
	Facts    slotFacts
	When     string // slotWhen, in the zone
	ZoneLine string // "All times are in Lisbon time."
	Origin   string
	Found    bool // the entry is readable and published
}

// readSlotBooking reads the slot and its entry. ok is false when the slot is
// gone; an entry that is gone leaves Found false and the name empty, with the
// time still told from the slot. err is a host or database error worth retrying.
func readSlotBooking(entryID string, slotID int64, siteURL string) (b slotBooking, ok bool, err error) {
	f, err := readSlotFacts(slotID)
	if err != nil || f == nil {
		return slotBooking{}, false, err
	}
	entry, found, err := readSlotEntry(entryID)
	if err != nil {
		return slotBooking{}, false, err
	}
	loc := slotZone(*f, entry)
	b = slotBooking{Entry: entry, Facts: *f, Found: found, Origin: originOf(entry.URL, siteURL)}
	b.When, b.ZoneLine = slotWhen(*f, loc)
	return b, true, nil
}
