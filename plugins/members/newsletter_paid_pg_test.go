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
