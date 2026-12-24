package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// paidRow is one member of the audience test: the plan columns as access.check
// reads them, with dates in days from clock0.
type paidRow struct {
	email    string
	status   string // plan_status; "" is none
	tier     string
	pdSince  *float64 // past_due_since
	periodTo *float64 // current_period_end
	compTier string
	compTo   *float64 // comp_until
}

func days(d float64) *float64 { return &d }

func (r paidRow) at(d *float64) *time.Time {
	if d == nil {
		return nil
	}
	t := clock0.Add(time.Duration(*d * 24 * float64(time.Hour)))
	return &t
}

func (r paidRow) plan() planState {
	return planState{Tier: r.tier, Status: r.status, PastDueSince: r.at(r.pdSince), PeriodEnd: r.at(r.periodTo), CompTier: r.compTier, CompUntil: r.at(r.compTo)}
}

var paidRows = []paidRow{
	{email: "free@example.com"},
	{email: "active@example.com", status: "active", tier: "gold"},
	{email: "trial@example.com", status: "trialing", tier: "silver"},
	{email: "pd-in@example.com", status: "past_due", tier: "bronze", pdSince: days(-2)},
	{email: "pd-out@example.com", status: "past_due", tier: "gold", pdSince: days(-8)},
	{email: "pd-none@example.com", status: "past_due", tier: "gold"},
	{email: "cx-in@example.com", status: "canceled", tier: "gold", periodTo: days(1)},
	{email: "cx-out@example.com", status: "canceled", tier: "gold", periodTo: days(-1)},
	{email: "cx-none@example.com", status: "canceled", tier: "gold"},
	{email: "unpaid@example.com", status: "unpaid", tier: "gold", periodTo: days(30)},
	{email: "incomplete@example.com", status: "incomplete", tier: "gold"},
	{email: "paused@example.com", status: "paused", tier: "gold"},
	{email: "comp-dated@example.com", compTo: days(1)},
	{email: "comp-past@example.com", compTo: days(-1)},
	{email: "comp-tier-open@example.com", compTier: "gold"},
	{email: "comp-tier-ended@example.com", compTier: "gold", compTo: days(-1)},
	{email: "comp-tier-dated@example.com", compTier: "silver", compTo: days(1)},
	{email: "both@example.com", status: "canceled", tier: "silver", periodTo: days(1), compTier: "gold"},
}

func seedPaidRows(t *testing.T, e *pgEnv) {
	t.Helper()
	for _, r := range paidRows {
		seed(t, e, `INSERT INTO members (email, status, source, added_by, plan_status, tier_slug, past_due_since, current_period_end, comp_tier, comp_until) `+
			`VALUES ($1, 'active', '', 'form', nullif($2, ''), nullif($3, ''), $4, $5, nullif($6, ''), $7)`,
			r.email, r.status, r.tier, r.at(r.pdSince), r.at(r.periodTo), r.compTier, r.at(r.compTo))
	}
}

// fullEmails are the addresses a post variant gives the full body, by the SQL.
func fullEmails(t *testing.T, p postAccess) []string {
	t.Helper()
	var args []any
	expr, err := p.fullExpr(&args)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	if err := dbJSON(`SELECT coalesce(jsonb_agg(m.email ORDER BY m.email), '[]'::jsonb) FROM members m WHERE `+expr, &got, args...); err != nil {
		t.Fatal(err)
	}
	return got
}

// goFullEmails are the same addresses by the Go rule access.check uses.
func goFullEmails(p postAccess, grace int) []string {
	got := []string{}
	for _, r := range paidRows {
		paid, tiers := holdsPaid(r.plan(), clock0, grace)
		ok := p.Level == "paid" && paid
		for _, slug := range p.Tiers {
			ok = ok || p.Level == "tiers" && slices.Contains(tiers, slug)
		}
		if ok {
			got = append(got, r.email)
		}
	}
	slices.Sort(got)
	return got
}

// TestPaidAudienceMatchesAccessPG: for every plan state the paid and tier
// predicates give the full body to the members holdsPaid grants, with the
// default grace and with another one; the Paid and Free segments split the same.
func TestPaidAudienceMatchesAccessPG(t *testing.T) {
	e := openPG(t)
	useClock(t, clock0)
	seedPaidRows(t, e)
	for _, grace := range []int{7, 1, 0, 30} {
		e.settings = fmt.Sprintf(`{"past_due_grace_days": %d}`, grace)
		for _, p := range []postAccess{
			{Level: "paid"}, {Level: "tiers", Tiers: []string{"gold"}}, {Level: "tiers", Tiers: []string{"silver", "bronze"}},
			{Level: "tiers", Tiers: []string{"platinum"}}, {Level: "tiers"},
		} {
			if got, want := fullEmails(t, p), goFullEmails(p, grace); !slices.Equal(got, want) {
				t.Errorf("grace %d, %+v:\n sql %v\n go  %v", grace, p, got, want)
			}
		}
		paid := len(goFullEmails(postAccess{Level: "paid"}, grace))
		for _, tc := range []struct {
			a    audience
			want int
		}{{audience{"paid", ""}, paid}, {audience{"free", ""}, len(paidRows) - paid}, {audience{"everyone", ""}, len(paidRows)}} {
			if total, _, _, err := countAudience(tc.a, postAccess{Level: "members"}); err != nil || total != tc.want {
				t.Errorf("grace %d, %+v: %d %v, want %d", grace, tc.a, total, err, tc.want)
			}
		}
	}
	e.settings = ""
	// The numbers the default grace gives, written out so the table above cannot drift with the rule.
	want := map[string][]string{
		"paid": {"active@", "both@", "comp-dated@", "comp-tier-dated@", "comp-tier-open@", "cx-in@", "pd-in@", "trial@"},
		"gold": {"active@", "both@", "comp-tier-open@", "cx-in@"},
	}
	for name, p := range map[string]postAccess{"paid": {Level: "paid"}, "gold": {Level: "tiers", Tiers: []string{"gold"}}} {
		var got []string
		for _, a := range fullEmails(t, p) {
			got = append(got, strings.TrimSuffix(a, "example.com"))
		}
		if !slices.Equal(got, want[name]) {
			t.Errorf("%s: %v, want %v", name, got, want[name])
		}
	}
	total, full, teaser, err := countAudience(audience{"everyone", ""}, postAccess{Level: "paid"})
	if err != nil || total != len(paidRows) || full != 8 || teaser != len(paidRows)-8 {
		t.Errorf("paid post to everyone: %d/%d/%d %v", total, full, teaser, err)
	}
}

// TestFanoutPaidVariantPG: the fan-out writes the full variant for the members
// who hold the plan and the teaser for the rest, with no warning.
func TestFanoutPaidVariantPG(t *testing.T) {
	e := openPG(t)
	useClock(t, clock0)
	seedPaidRows(t, e)
	seed(t, e, `INSERT INTO issues (entity_id, subject, audience, mode, state, provider) VALUES ('e1', 's', '{"kind":"everyone"}', 'now', 'started', 'site')`)
	var id int64
	if err := dbJSON(`SELECT id FROM issues WHERE entity_id = 'e1'`, &id); err != nil {
		t.Fatal(err)
	}
	post := postAccess{Level: "tiers", Tiers: []string{"gold"}}
	done, err := fanoutPage(&issue{ID: id, Audience: audience{"everyone", ""}}, make([]byte, 32), post)
	if err != nil || !done {
		t.Fatalf("fanout: %v %v", done, err)
	}
	var full []string
	if err := dbJSON(`SELECT coalesce(jsonb_agg(m.email ORDER BY m.email), '[]'::jsonb) FROM sends s JOIN members m ON m.id = s.member_id WHERE s.variant = 'full'`, &full); err != nil {
		t.Fatal(err)
	}
	if want := goFullEmails(post, 7); !slices.Equal(full, want) {
		t.Errorf("full %v, want %v", full, want)
	}
	var teasers int
	if err := dbJSON(`SELECT count(*) FROM sends WHERE variant = 'teaser'`, &teasers); err != nil || teasers != len(paidRows)-len(full) {
		t.Errorf("teasers %d %v", teasers, err)
	}
}

// TestPruneKeepsLiveClaimsPG runs the member prunes on real rows: a member with
// a live claim or live paid state is kept (and so is its claim); one without
// either, or with an ended claim, goes.
func TestPruneKeepsLiveClaimsPG(t *testing.T) {
	e := openPG(t)
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, r := range []struct{ email, status, plan string }{
		{"lapsed-live@example.com", "lapsed", ""}, {"lapsed-ended@example.com", "lapsed", ""}, {"lapsed-none@example.com", "unsubscribed", ""},
		{"lapsed-paid@example.com", "lapsed", "active"}, {"pend-live@example.com", "pending", ""}, {"pend-none@example.com", "pending", ""},
		{"pend-paid@example.com", "pending", "trialing"}, {"pend-expired@example.com", "pending", ""},
	} {
		seed(t, e, `INSERT INTO members (email, status, source, added_by, plan_status, last_active_at, created_at) VALUES ($1, $2, '', 'form', nullif($3, ''), $4, $4)`,
			r.email, r.status, r.plan, old)
	}
	for email, status := range map[string]string{
		"lapsed-live@example.com": "active", "lapsed-ended@example.com": "canceled", "pend-live@example.com": "past_due", "pend-expired@example.com": "incomplete_expired",
	} {
		seed(t, e, `INSERT INTO pending_claims (session_hash, member_id, tier_slug, plan_status, created_at) `+
			`SELECT md5($1), id, 'gold', $2, $3 FROM members WHERE email = $1`, email, status, old)
	}
	cutoff := timeArg(time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC))
	for _, q := range []string{sqlPruneMembers, sqlPrunePending} {
		if err := dbExec(q, cutoff, 100, cutoff); err != nil {
			t.Fatal(err)
		}
	}
	var left []string
	if err := dbJSON(`SELECT coalesce(jsonb_agg(email ORDER BY email), '[]'::jsonb) FROM members`, &left); err != nil {
		t.Fatal(err)
	}
	if want := []string{"lapsed-live@example.com", "lapsed-paid@example.com", "pend-live@example.com", "pend-paid@example.com"}; !slices.Equal(left, want) {
		t.Errorf("members left %v, want %v", left, want)
	}
	var claims int
	if err := dbJSON(`SELECT count(*) FROM pending_claims WHERE plan_status IN ('active', 'past_due')`, &claims); err != nil || claims != 2 {
		t.Errorf("live claims left %d %v", claims, err)
	}
}

// TestPruneUnsubscribedAndEndedPG runs the widened member prune on real rows:
// an active member who unsubscribed by the link, or whose plan ended, and who is
// on no list goes; a reader on a list, a recent period end and a site without
// lists keep their rules.
func TestPruneUnsubscribedAndEndedPG(t *testing.T) {
	e := openPG(t)
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	recent := time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)
	cutoff := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, r := range []struct {
		email, plan string
		active      time.Time
		periodEnd   *time.Time
	}{
		{"unsub-gone@example.com", "", old, nil}, {"unsub-recent@example.com", "", recent, nil},
		{"unsub-listed@example.com", "", old, nil}, {"canceled-gone@example.com", "canceled", old, nil},
		{"canceled-listed@example.com", "canceled", old, nil}, {"canceled-period@example.com", "canceled", old, &recent},
		{"plain@example.com", "", old, nil},
	} {
		seed(t, e, `INSERT INTO members (email, status, source, added_by, plan_status, current_period_end, last_active_at, created_at) `+
			`VALUES ($1, 'active', '', 'form', nullif($2, ''), $3, $4, $4)`, r.email, r.plan, r.periodEnd, r.active)
	}
	for _, email := range []string{"unsub-gone", "unsub-recent", "unsub-listed"} {
		seed(t, e, `INSERT INTO events (member_id, kind, ref, created_at) SELECT id, 'prefs', 'unsubscribe', now() FROM members WHERE email = $1`, email+"@example.com")
	}
	seed(t, e, `INSERT INTO segments (kind, slug, name) VALUES ('list', 'weekly', 'Weekly')`)
	seed(t, e, `INSERT INTO member_segments (member_id, segment_id, created_at) SELECT m.id, g.id, now() FROM members m, segments g `+
		`WHERE g.slug = 'weekly' AND m.email IN ('unsub-listed@example.com', 'canceled-listed@example.com')`)
	if err := dbExec(sqlPruneMembers, timeArg(cutoff), 100, timeArg(cutoff)); err != nil {
		t.Fatal(err)
	}
	var left []string
	if err := dbJSON(`SELECT coalesce(jsonb_agg(email ORDER BY email), '[]'::jsonb) FROM members`, &left); err != nil {
		t.Fatal(err)
	}
	want := []string{"canceled-listed@example.com", "canceled-period@example.com", "plain@example.com", "unsub-listed@example.com", "unsub-recent@example.com"}
	if !slices.Equal(left, want) {
		t.Errorf("members left %v, want %v", left, want)
	}
	var notActive int
	if err := dbJSON(`SELECT count(*) FROM members WHERE status <> 'active'`, &notActive); err != nil || notActive != 0 {
		t.Errorf("%d members changed status, %v", notActive, err)
	}

	// Without lists, a canceled plan alone is not a reason: everyone active is in the audience.
	seed(t, e, `DELETE FROM member_segments`)
	seed(t, e, `DELETE FROM segments WHERE kind = 'list'`)
	if err := dbExec(sqlPruneMembers, timeArg(cutoff), 100, timeArg(cutoff)); err != nil {
		t.Fatal(err)
	}
	if err := dbJSON(`SELECT coalesce(jsonb_agg(email ORDER BY email), '[]'::jsonb) FROM members`, &left); err != nil {
		t.Fatal(err)
	}
	want = []string{"canceled-listed@example.com", "canceled-period@example.com", "plain@example.com", "unsub-recent@example.com"}
	if !slices.Equal(left, want) {
		t.Errorf("without lists: members left %v, want %v", left, want)
	}
}
