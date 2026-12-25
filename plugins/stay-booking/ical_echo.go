package main

import (
	"strings"
	"time"
)

// echoes is what our own export of one room type says: the runs of nights that
// a channel may read back from it, and the events of the feed stored already.
// A run key is the first night and the end (exclusive), both YYYY-MM-DD.
type echoes struct {
	ranges map[[2]string]bool
	stored map[string]bool
}

// loadEchoes reads the exported runs of a room type from today up to the import
// horizon, without live holds (a hold is not something a channel has read, and
// a guest who books the same dates on the channel is a real double booking).
// Runs are only used for a whole home: on a room type with several units a run
// exists only when all are taken, and a channel booking on those dates is an
// overbooking. It also reads the UIDs already stored for the feed: those are
// never reclassified. An error gives a set without date runs (fail open: every
// event is imported). It is called once per feed read, before any event of the
// read is stored.
func loadEchoes(f feedRow, today string) echoes {
	t, err := time.Parse(dateLayout, today)
	if err != nil {
		return echoes{}
	}
	var info struct {
		Kind string   `json:"kind"`
		UIDs []string `json:"uids"`
	}
	if err := dbJSON(`SELECT jsonb_build_object(
  'kind', (SELECT stay_kind FROM stay_room_types WHERE id = $1),
  'uids', (SELECT coalesce(jsonb_agg(uid), '[]'::jsonb) FROM stay_ical_events WHERE feed_id = $2))`,
		&info, f.RoomTypeID, f.ID); err != nil || info.Kind != "entire_place" {
		return echoes{}
	}
	runs, err := exportRanges(f.RoomTypeID, today, t.AddDate(0, 0, icalHorizonDays).Format(dateLayout), false)
	if err != nil {
		return echoes{}
	}
	e := echoes{ranges: make(map[[2]string]bool, len(runs)), stored: make(map[string]bool, len(info.UIDs))}
	for _, r := range runs {
		e.ranges[[2]string{r.First.Format(dateLayout), r.End.Format(dateLayout)}] = true
	}
	for _, u := range info.UIDs {
		e.stored[u] = true
	}
	return e
}

// isEcho reports our own event coming back: a UID in our export domain, or,
// for an event not stored yet, feed dates (or the dates cut to the import
// window, win) equal to one exported run.
func (e echoes) isEcho(st, win icalStay) bool {
	if strings.HasSuffix(strings.ToLower(st.UID), "@"+icsUIDDomain) {
		return true
	}
	if e.stored[st.UID] {
		return false
	}
	return e.ranges[[2]string{st.CheckIn.Format(dateLayout), st.CheckOut.Format(dateLayout)}] ||
		e.ranges[[2]string{win.CheckIn.Format(dateLayout), win.CheckOut.Format(dateLayout)}]
}
