package main

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

func init() {
	publicRoute("POST /my-booking/cancel", serveCancel)
	publicRoute("POST /my-booking/change", serveChange)
}

// cancelSQL ($1 booking, $2 cut-off minutes, $3 owner mail wanted, $4 the
// seq the caller read) cancels a
// confirmed booking, frees its claims, gives its counters back and queues the
// mails, in ONE statement. The cut-off is in the WHERE of the UPDATE, so a
// page left open past it cannot cancel; a repeat finds nothing to update.
// The counters change by one pre-aggregated delta per (service, cell). A paid
// deposit or prepaid row of a booking cancelled before its cancel_by becomes
// refund_due in the same statement (the window is tested here, never trusted
// from the page), and a gift card that paid part of it gets that part (money or
// the one use) back with a restore line in the same window; a saved card is left alone and is chargeable only when the
// cancel came at or after cancel_by.
const cancelSQL = `WITH b AS (UPDATE tb_bookings SET status = 'cancelled', cancelled_at = now(), updated_at = now(), seq = seq + 1
    WHERE id = $1::bigint AND status = 'confirmed' AND seq = $4::int AND starts_at - make_interval(mins => $2::int) > now()
    RETURNING id, service_id, party, slots, cancel_by, gift_card_id, gift_cents),
r AS (UPDATE tb_payments p SET status = 'refund_due', updated_at = now() FROM b
  WHERE p.booking_id = b.id AND p.kind IN ('deposit', 'prepaid') AND p.status = 'paid'
    AND b.cancel_by IS NOT NULL AND now() < b.cancel_by RETURNING p.id),
gu AS (UPDATE tb_gift_cards c SET balance_cents = c.balance_cents + CASE WHEN c.kind = 'money' THEN b.gift_cents ELSE 0 END,
    uses_left = CASE WHEN c.kind = 'experience' THEN 1 ELSE c.uses_left END, closed_at = NULL, updated_at = now()
  FROM b WHERE c.id = b.gift_card_id AND c.state = 'active' AND b.cancel_by IS NOT NULL AND now() < b.cancel_by AND b.gift_cents > 0
    AND NOT EXISTS (SELECT 1 FROM tb_gift_ledger g WHERE g.booking_id = b.id AND g.kind = 'restore')
  RETURNING c.id, c.kind, c.balance_cents, b.id AS booking_id, b.gift_cents),
gl AS (INSERT INTO tb_gift_ledger (card_id, kind, amount_cents, uses_delta, balance_after, booking_id, by_role)
  SELECT id, 'restore', CASE WHEN kind = 'money' THEN gift_cents ELSE 0 END, CASE WHEN kind = 'experience' THEN 1 ELSE 0 END, balance_cents, booking_id, 'system' FROM gu RETURNING 1),
cl AS (DELETE FROM tb_table_claims WHERE booking_id IN (SELECT id FROM b) RETURNING 1),
dec AS (SELECT b.service_id, x.c AS slot_at, sum(b.party)::int AS covers, sum(CASE WHEN x.o = 1 THEN b.party ELSE 0 END)::int AS arrivals
  FROM b, unnest(b.slots) WITH ORDINALITY AS x(c, o) GROUP BY b.service_id, x.c),
sc AS (UPDATE tb_slot_counts k SET covers = GREATEST(0, k.covers - dec.covers), arrivals = GREATEST(0, k.arrivals - dec.arrivals)
  FROM dec WHERE k.service_id = dec.service_id AND k.slot_at = dec.slot_at RETURNING 1),
q AS (INSERT INTO tb_mail_queue (kind, booking_id) SELECT 'cancel', id FROM b UNION ALL SELECT 'owner', id FROM b WHERE $3::bool RETURNING 1)
SELECT jsonb_build_object('cancelled', EXISTS (SELECT 1 FROM b), 'refund', (SELECT count(*) FROM r), 'gift', (SELECT count(*) FROM gl))`

// changeSQL moves a confirmed booking to a new time, party or table set in
// ONE statement. The booking row is locked first; the new claims are
// upserted (a row is won when it is free, a lapsed hold's, or already this
// booking's); the old claims that are not part of the new set are deleted by
// key, so no row is touched twice; the counters change by ONE signed delta
// per (service, cell) with the caps in the WHERE of the upsert (a cell already over its cap may only shrink; the insert tuple
// is clamped at zero because the check constraint sees it before the conflict); and the
// booking's taken counts are checked by tb_bookings_taken_chk against what
// was won. The cut-off of the old start is in the lock's WHERE.
// Arguments: $1 booking, $2 cut-off minutes, $3 service id, $4 service
// name, $5 area id (or null), $6 area name, $7 start, $8 end, $9 party,
// $10 table ids (JSON), $11 cells (JSON, the first is the arrival cell),
// $12 covers cap per cell, $13 arrivals cap per cell, $14 reminder hours,
// $15 owner mail wanted, $16 the seq the caller read (see cancelSQL), $17..$19
// the pay kind, total and no-show fee the booking was agreed on (the lock
// finds the booking only while they are still stored, so a move never lands on
// another plan; a paid booking past its cancel_by is not found either, or the
// move would reset the free-cancel window), $20 the new cancel_by (null = none).
const changeSQL = `WITH n AS (SELECT $3::bigint AS sid, $9::int AS party, $12::int AS cap, $13::int AS pace,
  ARRAY(SELECT x::bigint FROM jsonb_array_elements_text($10::jsonb) WITH ORDINALITY AS a(x, o) ORDER BY o) AS tids,
  ARRAY(SELECT x::timestamptz FROM jsonb_array_elements_text($11::jsonb) WITH ORDINALITY AS a(x, o) ORDER BY o) AS cells),
b AS (SELECT id, service_id, party, slots FROM tb_bookings
  WHERE id = $1::bigint AND status = 'confirmed' AND seq = $16::int AND starts_at - make_interval(mins => $2::int) > now()
    AND pay_kind = $17::text AND pay_cents = $18::bigint AND noshow_fee_cents = $19::bigint
    AND (pay_kind = 'none' OR cancel_by IS NULL OR now() < cancel_by) FOR UPDATE),
cl AS (INSERT INTO tb_table_claims (table_id, slot_at, booking_id, expires_at)
  SELECT t, c, b.id, now() FROM n, b, unnest(n.tids) AS t, unnest(n.cells) AS c
  ON CONFLICT (table_id, slot_at) DO UPDATE SET booking_id = EXCLUDED.booking_id, hold_id = NULL, expires_at = EXCLUDED.expires_at
    WHERE (tb_table_claims.booking_id IS NULL AND tb_table_claims.expires_at <= now()) OR tb_table_claims.booking_id = EXCLUDED.booking_id
  RETURNING 1),
fr AS (DELETE FROM tb_table_claims c USING b WHERE c.booking_id = b.id AND NOT EXISTS
  (SELECT 1 FROM n, unnest(n.tids) AS t, unnest(n.cells) AS x WHERE t = c.table_id AND x = c.slot_at) RETURNING 1),
dl AS (SELECT sid, slot_at, sum(covers)::int AS covers, sum(arrivals)::int AS arrivals FROM (
    SELECT n.sid, x.c AS slot_at, n.party AS covers, CASE WHEN x.o = 1 THEN n.party ELSE 0 END AS arrivals FROM n, b, unnest(n.cells) WITH ORDINALITY AS x(c, o)
    UNION ALL
    SELECT b.service_id, x.c, -b.party, CASE WHEN x.o = 1 THEN -b.party ELSE 0 END FROM b, unnest(b.slots) WITH ORDINALITY AS x(c, o)) u
  GROUP BY sid, slot_at HAVING sum(covers) <> 0 OR sum(arrivals) <> 0),
sc AS (INSERT INTO tb_slot_counts AS k (service_id, slot_at, covers, arrivals) SELECT sid, slot_at, GREATEST(covers, 0), GREATEST(arrivals, 0) FROM dl
  WHERE GREATEST(covers, 0) <= (SELECT cap FROM n) AND GREATEST(arrivals, 0) <= (SELECT pace FROM n)
  ON CONFLICT (service_id, slot_at) DO UPDATE SET
    covers = k.covers + (SELECT d.covers FROM dl d WHERE d.sid = k.service_id AND d.slot_at = k.slot_at),
    arrivals = k.arrivals + (SELECT d.arrivals FROM dl d WHERE d.sid = k.service_id AND d.slot_at = k.slot_at)
    WHERE k.covers + (SELECT d.covers FROM dl d WHERE d.sid = k.service_id AND d.slot_at = k.slot_at) <= GREATEST((SELECT cap FROM n), k.covers)
      AND k.arrivals + (SELECT d.arrivals FROM dl d WHERE d.sid = k.service_id AND d.slot_at = k.slot_at) <= GREATEST((SELECT pace FROM n), k.arrivals)
  RETURNING 1),
u AS (UPDATE tb_bookings k SET service_id = n.sid, service_name = $4::text, area_id = $5::bigint, area_name = $6::text,
    starts_at = $7::timestamptz, ends_at = $8::timestamptz, party = n.party, table_ids = n.tids, slots = n.cells,
    claims_expected = cardinality(n.tids) * cardinality(n.cells), claims_taken = (SELECT count(*) FROM cl),
    counts_expected = cardinality(n.cells), counts_taken = cardinality(n.cells) - ((SELECT count(*) FROM dl) - (SELECT count(*) FROM sc)),
    seq = k.seq + 1, reminder_queued_at = CASE WHEN $7::timestamptz - make_interval(hours => $14::int) <= now() THEN now() END,
    cancel_by = $20::timestamptz, updated_at = now()
  FROM n, b WHERE k.id = b.id RETURNING k.id),
q AS (INSERT INTO tb_mail_queue (kind, booking_id) SELECT 'change', id FROM u UNION ALL SELECT 'owner', id FROM u WHERE $15::bool RETURNING 1)
SELECT jsonb_build_object('changed', EXISTS (SELECT 1 FROM u))`

// cutoffOpen reports whether a booking can still be changed or cancelled by
// the guest: its start is further away than the cut-off.
func cutoffOpen(b *bookingView, s engineSettings) bool {
	return b.Starts().Add(-time.Duration(s.CutoffMin) * time.Minute).After(now())
}

// cancel cancels a booking. The outcome is cancelled, already (it was
// cancelled before), stale (the booking changed since it was read) or
// too_late (past the cut-off, or not a confirmed booking).
func cancel(b *bookingView) (string, error) {
	s, err := readEngineSettings()
	if err != nil {
		return "", err
	}
	var out struct {
		Cancelled bool `json:"cancelled"`
		Refund    int  `json:"refund"`
	}
	if err := dbJSON(cancelSQL, &out, b.ID, s.CutoffMin, s.Contact != "", b.Seq); err != nil {
		return "", err
	}
	if out.Cancelled {
		if out.Refund > 0 {
			// Before the cancel mail is composed, so it sees the refund. An error
			// is swallowed: the row waits as refund_due and the cron retries.
			if err := refundNow(b.ID); err != nil {
				logStep("cancel refund", err)
			}
		}
		return "cancelled", nil
	}
	var status string
	if err := dbJSON(bookingStatusSQL, &status, b.ID); err != nil {
		return "", err
	}
	switch {
	case status == "cancelled":
		return "already", nil
	case status == "confirmed" && cutoffOpen(b, s):
		return "stale", nil
	}
	return "too_late", nil
}

// manageTries is how often a cancel or change reads the booking again when
// it changed under it.
const manageTries = 3

// cancelByToken cancels the booking behind a manage secret, reading it again
// when it changed under the call. The outcome is cancel's, or notfound.
func cancelByToken(tok string) (string, *bookingView, error) {
	for range manageTries {
		b, ok := bookingByToken(tok, "manage")
		if !ok {
			return "notfound", nil, nil
		}
		out, err := cancel(b)
		if err != nil || out != "stale" {
			return out, b, err
		}
	}
	return "too_late", nil, nil
}

// changeByToken is cancelByToken for a change.
func changeByToken(tok string, r changeRequest) (string, *bookingView, error) {
	for range manageTries {
		b, ok := bookingByToken(tok, "manage")
		if !ok {
			return "notfound", nil, nil
		}
		out, err := change(b, r)
		if err != errNotChanged {
			return out, b, err
		}
	}
	return "too_late", nil, nil
}

// changeRequest is the new time asked for.
type changeRequest struct {
	Date      string
	Time      string
	Party     int
	ServiceID int64
}

// change moves a booking. The outcome is changed, same (nothing to change),
// unavailable, too_late, invalid, nochange (an experience is not changed
// online) or rebook (the new time or party falls under another payment plan:
// nothing moves, the guest cancels and books again). Candidate table sets are tried like a
// hold's, the booking's own area first.
func change(b *bookingView, r changeRequest) (string, error) {
	day, ok := parseDate(r.Date)
	s, err := readEngineSettings()
	if err != nil {
		return "", err
	}
	if !ok || r.Party < 1 || r.Party > s.PartyMax || r.ServiceID < 1 {
		return "invalid", nil
	}
	if b.Status != "confirmed" || !cutoffOpen(b, s) {
		return "too_late", nil
	}
	if b.PayKind != "none" && b.CancelByUnix != 0 && !now().Before(time.Unix(b.CancelByUnix, 0)) {
		return "too_late", nil // a move would give a paid booking a new free-cancel window
	}
	v, err := loadDay(day, s, b.ID)
	if err != nil {
		return "", err
	}
	var svc *service
	for i := range v.Services {
		if v.Services[i].ID == r.ServiceID {
			svc = &v.Services[i]
		}
	}
	if svc == nil {
		return "unavailable", nil
	}
	var start time.Time
	for _, at := range seatings(*svc, day, s.Loc) {
		if at.Format("15:04") == r.Time {
			start = at
		}
	}
	if start.IsZero() {
		return "invalid", nil
	}
	if start.Equal(b.Starts()) && r.Party == b.Party && svc.ID == b.ServiceID {
		return "same", nil
	}
	if b.ExperienceID != nil {
		return "nochange", nil
	}
	rules, err := loadRules() // once per request
	if err != nil {
		return "", err
	}
	np := planFor(rules, svc.ID, start, r.Party, s)
	if np.Kind != b.PayKind || np.PayCents != b.PayCents || np.NoShowFee != b.NoShowFee || np.Currency != b.Currency {
		return "rebook", nil // nothing moves
	}
	if !bookable(start, s) || !v.countsAllow(*svc, start, r.Party) {
		return "unavailable", nil
	}
	dwell := turnFor(*svc, r.Party)
	cs := cells(start, dwell)
	options := v.candidates(*svc, start, r.Party, "")
	if b.AreaID != nil { // keep the booking's area when a table there is free
		var same, other [][]int64
		for _, o := range options {
			if id, _ := v.areaOf(o); id == *b.AreaID {
				same = append(same, o)
			} else {
				other = append(other, o)
			}
		}
		options = append(same, other...)
	}
	for _, tables := range options[:min(maxHoldAttempts, len(options))] {
		areaID, areaName := v.areaOf(tables)
		err := runChange(b, *svc, areaID, areaName, start, dwell, r.Party, tables, cs, np.CancelBy, v, s)
		if isLostRace(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		return "changed", nil
	}
	return "unavailable", nil
}

var errNotChanged = fmt.Errorf("booking not changed")

// runChange runs changeSQL once. It returns errNotChanged when the
// statement found no booking to change (the cut-off passed meanwhile, or it
// was cancelled).
func runChange(b *bookingView, svc service, areaID any, areaName string, start time.Time, dwell time.Duration, party int,
	tables []int64, cs []time.Time, cancelBy time.Time, v dayView, s engineSettings) error {
	a := holdArgs{Tables: tables, Cells: cs}
	ids, cellText := a.normalised()
	var out struct {
		Changed bool `json:"changed"`
	}
	var newCancelBy any
	if !cancelBy.IsZero() {
		newCancelBy = cancelBy.UTC().Format(time.RFC3339)
	}
	err := dbJSON(changeSQL, &out, b.ID, s.CutoffMin, svc.ID, svc.Name, areaID, areaName, start.UTC().Format(time.RFC3339),
		start.Add(dwell).UTC().Format(time.RFC3339), party, jsonText(ids), jsonText(cellText), v.coverCap(svc), paceCap(svc),
		s.ReminderHours, s.Contact != "", b.Seq, b.PayKind, b.PayCents, b.NoShowFee, newCancelBy)
	if err == nil && !out.Changed {
		return errNotChanged
	}
	return err
}

// pageManage is /my-reservation: the booking, the cancel form and the change
// search. Any problem with the token shows the notice an unknown token gets.
func pageManage(p sdk.PageContext, s engineSettings) sdk.PageContext {
	t := p.Query["t"]
	b, ok := bookingByToken(t, "manage")
	if !ok || (b.Status != "confirmed" && b.Status != "cancelled") {
		return notice(p, s, "not_found", pathReserve, "Start a new search")
	}
	if b.Status == "cancelled" {
		return notice(p, s, "cancelled", pathReserve, "Book again")
	}
	key, err := hmacKey()
	if err != nil {
		return p
	}
	open := cutoffOpen(b, s)
	c := map[string]any{
		"venue": venueName(s), "heading": "Your booking", "t": t, "ref": b.Ref,
		"when_label":  b.Starts().In(s.Loc).Format("Monday 2 January 15:04"),
		"party_label": fmt.Sprintf("%d guests%s", b.Party, areaSuffix(b)),
		"ics_href":    "/p/table-booking/ics/" + icsToken(key, t),
		"message":     stepText(p.Query["step"]),
		"can_change":  open,
	}
	if m := cancelMoneyText(b); m != "" {
		c["cancel_money"] = m
	}
	if p.Query["step"] == "rebook" {
		if f := readFlow(func(k string) string { return p.Query[k] }); f.HasDate && f.Party >= 1 && f.Party <= s.PartyMax {
			c["rebook_href"] = pathReserve + "?" + url.Values{"date": {f.Date.String()}, "party": {strconv.Itoa(f.Party)}}.Encode()
		}
	}
	if !open {
		c["late_text"] = noticeText["too_late"][0] + ". " + noticeText["too_late"][1]
		return placeBlock(p, "tb_manage", c)
	}
	f := readFlow(func(k string) string { return p.Query[k] })
	if !f.HasDate {
		f.Date, f.HasDate = dateOf(b.Starts().In(s.Loc)), true
	}
	if f.Party == 0 {
		f.Party = b.Party
	}
	c["date"], c["party"] = f.Date.String(), f.Party
	if p.Query["date"] == "" && p.Query["party"] == "" {
		return placeBlock(p, "tb_manage", c)
	}
	if f.Party > s.PartyMax {
		c["enquire_text"] = fmt.Sprintf("%d or more?", s.PartyMax+1)
		c["enquire_href"] = pathEnquire + "?" + url.Values{"date": {f.Date.String()}, "party": {strconv.Itoa(f.Party)}}.Encode()
		return placeBlock(p, "tb_manage", c)
	}
	v, err := loadDay(f.Date, s, b.ID)
	if err != nil {
		logStep("page", err)
		return p
	}
	var services []map[string]any
	for _, st := range listTimes(v, f.Party, "", s) {
		times := make([]map[string]any, len(st.Times))
		for i, tm := range st.Times {
			times[i] = map[string]any{"time": tm.In(s.Loc).Format("15:04")}
		}
		services = append(services, map[string]any{"id": st.Service.ID, "name": st.Service.Name, "times": times})
	}
	c["searched"] = true
	c["empty_text"] = "No tables are free for that date and party. Please try another day or time."
	if len(services) > 0 {
		c["services"] = services
	}
	return placeBlock(p, "tb_manage", c)
}

// cancelMoneyText says before the cancel button what cancelling now does to
// the money of a paid booking, from cancel_by and the clock (the statement
// decides again when the guest cancels). "" when the booking pays nothing.
func cancelMoneyText(b *bookingView) string {
	if !b.Pays() {
		return ""
	}
	free := b.CancelByUnix != 0 && now().Before(time.Unix(b.CancelByUnix, 0))
	switch {
	case b.PayKind == "guarantee" && free:
		return "Cancel now: no no-show fee will be charged."
	case b.PayKind == "guarantee":
		return "Cancel now: the no-show fee of " + amountText(b.NoShowFee, b.Currency) + " may still be charged."
	case b.PayKind == "prepaid" && free:
		return "Cancel now: your payment of " + amountText(b.PayCents, b.Currency) + " is refunded."
	case free:
		return "Cancel now: your " + amountText(b.PayCents, b.Currency) + " deposit is refunded."
	case b.PayKind == "prepaid":
		return "Cancel now: your payment of " + amountText(b.PayCents, b.Currency) + " is kept."
	}
	return "Cancel now: your " + amountText(b.PayCents, b.Currency) + " deposit is kept."
}

// manageBack is the redirect to the manage page, with a step code.
func manageBack(t, step string, extra url.Values) sdk.HTTPResponse {
	q := url.Values{}
	if t != "" {
		q.Set("t", t)
	}
	for k, v := range extra {
		q[k] = v
	}
	if step != "" {
		q.Set("step", step)
	}
	return see303(pathManage, q)
}

// manageBooking reads a manage post: the form, the booking by its secret, or
// the answer to give. A wrong token goes to the manage page without a token,
// which shows the same notice as an unknown one.
func manageBooking(r sdk.HTTPRequest) (url.Values, *bookingView, *sdk.HTTPResponse) {
	origin := siteOrigin()
	if origin == "" {
		res := plain(http.StatusServiceUnavailable, "unavailable")
		return nil, nil, &res
	}
	v, status := parseForm(r, origin)
	if status != 0 {
		res := formError(status)
		return nil, nil, &res
	}
	b, ok := bookingByToken(v.Get("t"), "manage")
	if !ok {
		res := manageBack("", "", nil)
		return nil, nil, &res
	}
	return v, b, nil
}

// serveCancel is POST /my-booking/cancel.
func serveCancel(r sdk.HTTPRequest) sdk.HTTPResponse {
	v, _, res := manageBooking(r)
	if res != nil {
		return *res
	}
	t := v.Get("t")
	out, b, err := cancelByToken(t)
	switch {
	case err != nil:
		logStep("cancel", err)
		return manageBack(t, "error", nil)
	case out == "notfound":
		return manageBack("", "", nil)
	case out == "too_late":
		return manageBack(t, "late", nil)
	}
	if out == "cancelled" {
		afterCancel(b.ID)
	}
	return manageBack(t, "cancelled", nil)
}

// afterCancel and afterChange run once a booking is cancelled or changed; the
// mail part delivers the mail now instead of waiting for the cron.
var (
	afterCancel = deliverBooking(mailCancel)
	afterChange = deliverBooking(mailChange)
)

// serveChange is POST /my-booking/change.
func serveChange(r sdk.HTTPRequest) sdk.HTTPResponse {
	v, _, res := manageBooking(r)
	if res != nil {
		return *res
	}
	t := v.Get("t")
	f := readFlow(v.Get)
	s, err := readEngineSettings()
	if err != nil {
		return manageBack(t, "error", nil)
	}
	if f.Party > s.PartyMax {
		return f.enquire()
	}
	if !f.HasDate || f.Party < 1 || f.Service < 1 || f.Time == "" {
		return manageBack(t, "invalid", nil)
	}
	search := url.Values{"date": {f.Date.String()}, "party": {strconv.Itoa(f.Party)}}
	out, b, err := changeByToken(t, changeRequest{Date: f.Date.String(), Time: f.Time, Party: f.Party, ServiceID: f.Service})
	switch {
	case err != nil:
		logStep("change", err)
		return manageBack(t, "error", nil)
	}
	switch out {
	case "changed":
		afterChange(b.ID)
		return manageBack(t, "changed", nil)
	case "same":
		return manageBack(t, "same", nil)
	case "rebook":
		return manageBack(t, "rebook", search)
	case "nochange":
		return manageBack(t, "nochange", nil)
	case "too_late":
		return manageBack(t, "late", nil)
	case "notfound":
		return manageBack("", "", nil)
	case "unavailable":
		return manageBack(t, "taken", search)
	}
	return manageBack(t, "invalid", nil)
}
