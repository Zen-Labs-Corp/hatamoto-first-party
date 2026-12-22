package main

import (
	"crypto/sha256"
	"encoding/hex"
	stdhtml "html"
	"strconv"
	"strings"
)

// The minimum alert: when a time is the schedule's decide_hours away and fewer
// than min_guests places are taken, the owner gets one mail at the alert
// address. The time is judged once (slots.alerted_at, set even when no mail is
// written). The plugin never cancels or closes a time by itself.

const (
	slotMinBatch = 100
	slotMinLoops = 5
)

func init() {
	composers["min_guests"] = composeMinGuests
}

// judgeMinimum judges the times that are due, in up to slotMinLoops batches.
// With alert empty the times are still marked judged, so setting an address
// later does not mail old times. Errors end the run; the next one goes on.
func judgeMinimum(alert string, over func() bool) {
	for range slotMinLoops {
		if over() {
			return
		}
		var res struct {
			Judged int `json:"judged"`
		}
		err := dbJSON(`WITH due AS (SELECT s.id, s.entity_id, s.taken, sc.min_guests
    FROM slots s JOIN schedules sc ON sc.id = coalesce(s.schedule_id, (SELECT min(x.id) FROM schedules x WHERE x.entity_id = s.entity_id))
    WHERE s.alerted_at IS NULL AND s.status = 'open' AND sc.min_guests IS NOT NULL AND sc.decide_hours IS NOT NULL
      AND s.starts_at - make_interval(hours => sc.decide_hours) <= now() AND s.starts_at > now()
    ORDER BY s.starts_at LIMIT $2 FOR UPDATE OF s SKIP LOCKED),
 a AS (UPDATE slots SET alerted_at = now() FROM due WHERE slots.id = due.id RETURNING slots.id),
 i AS (INSERT INTO email_sends (kind, ref_id, event_id, order_id, email_hash, code)
    SELECT 'min_guests', due.id, due.entity_id, 0, encode(sha256(convert_to(lower($1::text), 'UTF8')), 'hex'), `+codeSQL+`
    FROM due WHERE $1::text <> '' AND due.taken < due.min_guests ON CONFLICT DO NOTHING RETURNING id)
SELECT jsonb_build_object('judged', (SELECT count(*) FROM a), 'mailed', (SELECT count(*) FROM i))`, &res, alert, slotMinBatch)
		if err != nil || res.Judged == 0 {
			return
		}
	}
}

// composeMinGuests builds the owner's mail for a time below its minimum. It
// names no guest. ok is false when the alert address is empty or is not the
// one the send was queued for.
func composeMinGuests(s sendRow) (outMail, bool, error) {
	to := loadSettings().AlertEmail
	if to == "" || s.EmailHash != addrHash(to) {
		return outMail{}, false, nil
	}
	f, err := readSlotFacts(s.RefID)
	if err != nil || f == nil {
		return outMail{}, false, err
	}
	e, found, err := readSlotEntry(s.EventID)
	if err != nil || !found {
		return outMail{}, false, err
	}
	when, zoneLine := slotWhen(*f, slotZone(*f, e))
	name := plainText(e.Name, false)
	taken, least := strconv.Itoa(f.Taken), strconv.Itoa(f.MinGuests)
	subject := "Below minimum: " + name + ", " + when
	lines := []string{
		name + " on " + when + " has " + taken + " places taken; the minimum is " + least + ".",
		zoneLine,
		"Nothing is cancelled by itself. Decide whether to keep or cancel this time.",
	}
	var html strings.Builder
	for _, l := range lines {
		html.WriteString("<p>" + stdhtml.EscapeString(l) + "</p>\n")
	}
	return outMail{To: to, Subject: subject, Text: strings.Join(lines, "\n") + "\n", HTML: html.String()}, true, nil
}

// addrHash is hashSQL for an address held in Go.
func addrHash(addr string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(addr)))
	return hex.EncodeToString(sum[:])
}
