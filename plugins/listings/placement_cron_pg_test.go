package main

import (
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// atClock runs the placements job with the clock at t and returns the mails it sent.
func atClock(t *testing.T, at time.Time, sent *[]outMail) {
	t.Helper()
	orig := now
	now = func() time.Time { return at }
	defer func() { now = orig }()
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn != sdk.FnMailSend {
			return inner(fn, args, out)
		}
		a, _ := args.(map[string]any)
		to, _ := a["to"].([]string)
		*sent = append(*sent, outMail{To: to[0]})
		return nil
	}
	defer func() { callHost = inner }()
	if err := onPlacements(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
}

func pgStatus(t *testing.T, e *pgEnvT, id int64) string {
	t.Helper()
	var st string
	if err := e.pool.QueryRow(t.Context(), `SELECT status FROM `+e.schema+`.lst_placements WHERE id = $1`, id).Scan(&st); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestPGPlacementCronExpiresHoldsAndFreesTheSlot(t *testing.T) {
	e := openPG(t)
	plan := pgPlan(t, e, 1)
	hold := now()
	id := pgHeld(t, e, "held")
	seed(t, e, `UPDATE lst_placements SET plan_id = $2, hold_until = $3::timestamptz WHERE id = $1`, id, plan, stamp(hold))

	var sent []outMail
	atClock(t, hold.Add(-time.Minute), &sent)
	if st := pgStatus(t, e, id); st != "held" {
		t.Fatalf("before hold_until: %s, want held", st)
	}
	atClock(t, hold.Add(time.Minute), &sent)
	if st := pgStatus(t, e, id); st != "cancelled" {
		t.Fatalf("after hold_until: %s, want cancelled", st)
	}
	if _, err := takeSlot(plan, "cafes", "p2", nil, false, hold.Add(time.Hour), hold.Add(time.Minute)); err != nil {
		t.Errorf("slot not free again: %v", err)
	}
}

func TestPGPlacementCronRemindsOnceThenEnds(t *testing.T) {
	e := openPG(t)
	who := pgContributor(t, e, "jo@shop.example.org")
	id := pgHeld(t, e, "active")
	start := now()
	end := start.AddDate(0, 0, 30)
	seed(t, e, `UPDATE lst_placements SET hold_until = NULL, contributor_id = $2, starts_at = $3::timestamptz, ends_at = $4::timestamptz WHERE id = $1`,
		id, who, stamp(start), stamp(end))

	var sent []outMail
	atClock(t, end.AddDate(0, 0, -8), &sent)
	if len(sent) != 0 {
		t.Fatalf("8 days out: %d mails, want none", len(sent))
	}
	atClock(t, end.AddDate(0, 0, -7), &sent)
	if len(sent) != 1 || sent[0].To != "jo@shop.example.org" {
		t.Fatalf("7 days out: %+v, want one", sent)
	}
	atClock(t, end.AddDate(0, 0, -6), &sent)
	if len(sent) != 1 {
		t.Fatalf("second run mailed again: %d", len(sent))
	}
	if st := pgStatus(t, e, id); st != "active" {
		t.Fatalf("before the end: %s", st)
	}
	atClock(t, end.Add(time.Minute), &sent)
	if st := pgStatus(t, e, id); st != "ended" {
		t.Errorf("after the end: %s, want ended", st)
	}
	if len(sent) != 1 {
		t.Errorf("an ended placement was mailed: %d", len(sent))
	}
}

func TestPGPlacementCronRetention(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO lst_stripe_events (event_id, type, received_at) VALUES ('evt_old', 'x', $1::timestamptz), ('evt_new', 'x', $2::timestamptz)`,
		stamp(now().AddDate(0, 0, -91)), stamp(now().AddDate(0, 0, -89)))
	old := pgHeld(t, e, "ended")
	seed(t, e, `UPDATE lst_placements SET starts_at = $2::timestamptz, ends_at = $3::timestamptz WHERE id = $1`, old, stamp(now().AddDate(-8, 0, 0)), stamp(now().AddDate(-8, 0, 30)))
	recent := pgHeld(t, e, "ended")
	seed(t, e, `UPDATE lst_placements SET ends_at = $2::timestamptz WHERE id = $1`, recent, stamp(now().AddDate(-1, 0, 0)))

	var sent []outMail
	atClock(t, now(), &sent)
	if n := count(t, e, `SELECT count(*) FROM lst_stripe_events WHERE event_id = 'evt_old'`); n != 0 {
		t.Error("the 91 day old event was kept")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_stripe_events WHERE event_id = 'evt_new'`); n != 1 {
		t.Error("the 89 day old event was deleted")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_placements WHERE id = $1`, old); n != 0 {
		t.Error("the 8 year old placement was kept")
	}
	if n := count(t, e, `SELECT count(*) FROM lst_placements WHERE id = $1`, recent); n != 1 {
		t.Error("a recent placement was deleted")
	}
}
