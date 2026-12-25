package main

import (
	"time"
)

// The date side of sending a quote and of the quote page: the hold a sent
// quote carries, and what the customer sees about it.

// sendHold is the optional hold of POST /admin/quotes/{id}/send.
type sendHold struct {
	Resource string `json:"resource"`
	Date     string `json:"date"`
}

// followHoldSQL points the hold of the request at the version just sent and
// remembers its resource and day on the quote. It changes a row only when the
// request holds a date.
const followHoldSQL = `WITH h AS (
  UPDATE dates SET hold_version = $2::int, quote_id = $1::bigint, updated_at = $3::timestamptz
  WHERE request_id = (SELECT request_id FROM quotes WHERE id = $1::bigint) AND state = 'held' AND parent_id IS NULL
  RETURNING resource, date)
UPDATE quotes SET date_resource = h.resource, date_on = h.date, updated_at = $3::timestamptz FROM h WHERE quotes.id = $1::bigint`

// holdOnSend keeps the hold in step with a quote that was just sent as
// version, and returns what to tell the owner: "" (dates off or nothing to
// do), "held" or "taken". A hold the request already has follows the new
// version, so paying it keeps matching; otherwise the asked hold is placed. A
// refused hold never fails the send.
func holdOnSend(s settings, q *quoteRow, version int, want *sendHold) string {
	if !datesOn(s) {
		return ""
	}
	at := now()
	n, err := dbExecN(followHoldSQL, q.ID, version, at.UTC().Format(time.RFC3339Nano))
	if err != nil {
		logf("warn", "quotes: hold not moved to version %d", version)
		return ""
	}
	if n > 0 {
		return "held"
	}
	if want == nil {
		return ""
	}
	rs, err := ensureResources(s)
	if err != nil || !knownResource(rs, want.Resource) {
		return "taken"
	}
	ok, err := placeHold(s, want.Resource, want.Date, q.RequestID, version, holdExpiresAt(s, at, siteZone()))
	if err != nil || !ok {
		return "taken"
	}
	return "held"
}

// holdView is the date hold of a quote's request as its customer may see it:
// no name and no request data of anyone else, only how many are waiting.
type holdView struct {
	ID           int64  `json:"id"`
	Date         string `json:"date"`
	Resource     string `json:"resource"`
	ResourceName string `json:"resource_name"`
	ExpiresAt    string `json:"expires_at"`
	State        string `json:"state"`
	Version      int    `json:"version"`
	Queue        int    `json:"queue"`
}

const clientHoldSQL = `SELECT COALESCE((SELECT jsonb_build_object('id', d.id, 'date', d.date, 'resource', d.resource,
    'resource_name', COALESCE(rc.name, d.resource), 'expires_at', d.expires_at, 'state', d.state, 'version', COALESCE(d.hold_version, 0),
    'queue', (SELECT count(*) FROM date_queue dq WHERE dq.resource = d.resource AND dq.date = d.date))
  FROM dates d LEFT JOIN resources_cache rc ON rc.slug = d.resource
  WHERE d.request_id = (SELECT request_id FROM quotes WHERE id = $1::bigint) AND d.state IN ('held', 'booked') AND d.parent_id IS NULL
  ORDER BY d.date LIMIT 1), 'null'::jsonb)`

// attachHold loads the hold of the quote's request into cq. It does nothing,
// with no database call, while dates are off.
func attachHold(cq *clientQuote, s settings) error {
	cq.Hold = nil
	if !datesOn(s) {
		return nil
	}
	return dbJSON(clientHoldSQL, &cq.Hold, cq.ID)
}

// holdContent adds the date notes to the quote page content. A hold that
// already ended (it is released by the hourly job) is not shown.
func holdContent(c map[string]any, h *holdView, at time.Time, zone string) {
	if h == nil || c["show_quote"] != true {
		return
	}
	day := longDate(h.Date)
	switch h.State {
	case "booked":
		c["hold_text"] = "Date secured. " + day + " is yours."
		c["hold_secured"] = true
	case "held":
		exp, err := time.Parse(time.RFC3339Nano, h.ExpiresAt)
		if err != nil || !exp.After(at) {
			return
		}
		c["hold_text"] = "Your date is held for you until " + longDate(siteDateAt(exp.Add(-time.Second), zone)) + "."
		if h.Queue > 0 {
			c["hold_note"] = "Another request is waiting for this date."
		}
	}
}
