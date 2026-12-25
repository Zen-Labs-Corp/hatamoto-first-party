package main

import "time"

// venueSlug is the content type of venue entities.
const venueSlug = "calendar-venue"

// bulkMin is how many distinct events (or venues) a feed must name before
// their details are read by listing instead of one read each.
const bulkMin = 8

// prefillDetails lists the published events once and puts what each gives in
// details. With a complete listing an indexed id that was not listed is no
// longer published: it is left out (the reconcile repairs the index, a GET
// never writes). With an incomplete one, unlisted ids stay unknown and
// fillDetails reads them one by one while the budget lasts.
func prefillDetails(evs []Event, s settings, deadline time.Time, details detailMemo) {
	want := map[string]bool{}
	for _, e := range evs {
		if e.indexed && e.ID != "" {
			want[e.ID] = true
		}
	}
	if len(want) <= bulkMin {
		return
	}
	complete, err := pagePublished(s.slugs(), deadline, func(raw entityDTO) bool {
		if !want[raw.ID] || raw.SchemaSlug != "" && !s.accepts(raw.SchemaSlug) {
			return false
		}
		if _, seen := details[raw.ID]; seen {
			return false
		}
		full, ok := eventFromEntity(raw, s)
		details[raw.ID] = detail{full: full, hasFull: ok, keep: true}
		return false
	})
	if err != nil || !complete {
		return
	}
	for id := range want {
		if _, ok := details[id]; !ok {
			details[id] = detail{}
		}
	}
}

// prefillVenues does the same for the venues the events name: more than
// bulkMin distinct ones are listed instead of read one by one. A complete
// listing makes an unlisted id an unpublished venue (nil, as loadRef reports).
func prefillVenues(evs []Event, deadline time.Time, venues venueMemo) {
	want := map[string]bool{}
	for _, e := range evs {
		if e.VenueID != "" {
			want[e.VenueID] = true
		}
	}
	if len(want) <= bulkMin {
		return
	}
	complete, err := pagePublished([]string{venueSlug}, deadline, func(raw entityDTO) bool {
		if _, seen := venues[raw.ID]; want[raw.ID] && !seen {
			v := venueFromDTO(raw)
			venues[raw.ID] = &v
		}
		return false
	})
	if err != nil || !complete {
		return
	}
	for id := range want {
		if _, ok := venues[id]; !ok {
			venues[id] = nil
		}
	}
}
