package main

import (
	"strings"
	"time"
)

// echoes is what our own export of one room type says: the runs of nights that
// a channel may read back from it. A key is the first night and the end
// (exclusive), both YYYY-MM-DD.
type echoes struct{ ranges map[[2]string]bool }

// loadEchoes reads the exported runs of a room type from today up to the import
// horizon. An error gives an empty set (fail open: every event is imported as
// before). It is called once per feed read, before any event of the read is
// stored.
func loadEchoes(roomTypeID, today string) echoes {
	t, err := time.Parse(dateLayout, today)
	if err != nil {
		return echoes{}
	}
	runs, err := exportRanges(roomTypeID, today, t.AddDate(0, 0, icalHorizonDays).Format(dateLayout))
	if err != nil {
		return echoes{}
	}
	e := echoes{ranges: make(map[[2]string]bool, len(runs))}
	for _, r := range runs {
		e.ranges[[2]string{r.First.Format(dateLayout), r.End.Format(dateLayout)}] = true
	}
	return e
}

// isEcho reports our own event coming back: a UID in our export domain, or
// feed dates (or the dates cut to the import window, win) equal to one exported run.
func (e echoes) isEcho(st, win icalStay) bool {
	if strings.HasSuffix(strings.ToLower(st.UID), "@"+icsUIDDomain) {
		return true
	}
	return e.ranges[[2]string{st.CheckIn.Format(dateLayout), st.CheckOut.Format(dateLayout)}] ||
		e.ranges[[2]string{win.CheckIn.Format(dateLayout), win.CheckOut.Format(dateLayout)}]
}
