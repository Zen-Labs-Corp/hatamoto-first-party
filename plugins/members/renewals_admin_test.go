package main

import (
	"encoding/csv"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func renewalsReq(path, pattern string, user *sdk.HTTPUser, view string) sdk.HTTPResponse {
	q := map[string][]string{}
	if view != "" {
		q["view"] = []string{view}
	}
	return do(sdk.HTTPRequest{Method: "GET", Path: path, Pattern: pattern, User: user, Query: q})
}

func useRenewalsHost(h *fakeHost, rows []renewalRow) {
	h.db[sqlRenewalCounts] = func([]any) (string, int64, error) {
		return `{"due_30":1,"due_60":2,"due_90":3,"grace":4,"lapsed_year":5}`, 0, nil
	}
	h.db[sqlRenewalRows] = func([]any) (string, int64, error) { return mustJSON(rows), 0, nil }
	h.db[sqlRenewalDues] = func([]any) (string, int64, error) {
		return `[{"tier":"Full","currency":"GBP","amount":96000}]`, 0, nil
	}
}

func TestRenewalsViewOwnerAndEditor(t *testing.T) {
	h, _ := site(t)
	end := t0.AddDate(0, 0, 20)
	useRenewalsHost(h, []renewalRow{{ID: 1, Email: "ada@example.com", Company: "Acme Ltd", TierName: "Full", PeriodEnd: &end, Status: "active", Collection: "invoice", Reminded: true}})
	// Another handler must not run for the view.
	h.db[sqlAdminMembers] = func([]any) (string, int64, error) { t.Error("members list ran for view=renewals"); return "[]", 0, nil }

	res := renewalsReq("/admin/members", "/admin/members", asOwner, "renewals")
	if res.Status != 200 {
		t.Fatalf("owner: %d %s", res.Status, res.Body)
	}
	var body struct {
		Counts renewalCounts `json:"counts"`
		Rows   []renewalOut  `json:"rows"`
		Dues   []renewalDues `json:"dues"`
		Total  int           `json:"total"`
	}
	if err := json.Unmarshal([]byte(res.Body), &body); err != nil {
		t.Fatal(err)
	}
	if body.Counts != (renewalCounts{1, 2, 3, 4, 5}) || body.Total != 1 || len(body.Dues) != 1 || body.Dues[0].Amount != 96000 {
		t.Errorf("body %+v", body)
	}
	if r := body.Rows[0]; r.Label != "Acme Ltd" || r.Tier != "Full" || r.Ends != end.Format("2006-01-02") || r.PaysBy != "invoice" || r.State != "reminder sent" {
		t.Errorf("row %+v", r)
	}
	if strings.Contains(res.Body, "ada@example.com") {
		t.Error("the JSON view must not carry the member address when a company label exists")
	}

	for _, u := range []*sdk.HTTPUser{asEditor, asViewer, nil} {
		if res := renewalsReq("/admin/members", "/admin/members", u, "renewals"); res.Status != http.StatusForbidden {
			t.Errorf("view for %+v: %d", u, res.Status)
		}
		if res := renewalsReq("/admin/members.csv", "/admin/members.csv", u, "renewals"); res.Status != http.StatusForbidden {
			t.Errorf("csv for %+v: %d", u, res.Status)
		}
	}
}

func TestRenewalsTabOwnerOnly(t *testing.T) {
	site(t)
	_, owner := adminGet(t, "/admin/me", asOwner, nil)
	_, editor := adminGet(t, "/admin/me", asEditor, nil)
	tabs := toStrings(owner["tabs"])
	if i := slices.Index(tabs, "renewals"); i < 0 || tabs[i-1] != "tiers" {
		t.Errorf("owner tabs %v", tabs)
	}
	if slices.Contains(toStrings(editor["tabs"]), "renewals") {
		t.Errorf("editor tabs %v", editor["tabs"])
	}
}

func TestRenewalsUnknownViewIsTheMembersList(t *testing.T) {
	h, _ := site(t)
	called := false
	h.db[sqlAdminMembers] = func([]any) (string, int64, error) { called = true; return "[]", 0, nil }
	if res := renewalsReq("/admin/members", "/admin/members", asEditor, "bogus"); res.Status != 200 || !called {
		t.Errorf("status %d, members list called %v", res.Status, called)
	}
}

func TestRenewalsCSV(t *testing.T) {
	h, _ := site(t)
	end := t0.AddDate(0, 0, 20)
	useRenewalsHost(h, []renewalRow{
		{ID: 1, Email: "ada@example.com", Company: "=HYPERLINK(1)", TierName: "+Full", PeriodEnd: &end, Status: "active"},
		{ID: 2, Email: "@bob@example.com", TierName: "Full", PeriodEnd: &end, Status: "canceled", Lapsed: true},
	})
	res := renewalsReq("/admin/members.csv", "/admin/members.csv", asOwner, "renewals")
	if res.Status != 200 || res.Headers["Content-Disposition"] != `attachment; filename="renewals.csv"` || res.Headers["Content-Type"] != "text/csv; charset=utf-8" {
		t.Fatalf("%d %v", res.Status, res.Headers)
	}
	recs, err := csv.NewReader(strings.NewReader(res.Body)).ReadAll()
	if err != nil || len(recs) != 3 {
		t.Fatalf("%v %v", err, recs)
	}
	if !slices.Equal(recs[1], []string{"'=HYPERLINK(1)", "ada@example.com", "'+Full", end.Format("2006-01-02"), "card", "auto-renews"}) {
		t.Errorf("row 1 %q", recs[1])
	}
	if recs[2][0] != "'@bob@example.com" || recs[2][5] != "lapsed" {
		t.Errorf("row 2 %q", recs[2])
	}
}

func TestRenewalRowStates(t *testing.T) {
	at := time.Date(2027, 6, 15, 12, 0, 0, 0, time.UTC)
	day := func(n int) *time.Time { d := at.AddDate(0, 0, n); return &d }
	for _, c := range []struct {
		name  string
		row   renewalRow
		state string
		left  int
	}{
		{"card", renewalRow{Status: "active", Collection: "card"}, "auto-renews", 0},
		{"legacy plan, no collection", renewalRow{Status: "active"}, "auto-renews", 0},
		{"invoice not yet sent", renewalRow{Status: "active", Collection: "invoice"}, "invoice to come", 0},
		{"reminded", renewalRow{Status: "active", Collection: "invoice", Reminded: true}, "reminder sent", 0},
		{"invoice open", renewalRow{Status: "active", Collection: "invoice", InvoiceDue: day(10)}, "invoice open", 0},
		{"invoice past due", renewalRow{Status: "active", Collection: "invoice", InvoiceDue: day(-5)}, "grace", 2},
		{"past due card", renewalRow{Status: "past_due", PastDueFrom: day(-1)}, "grace", 6},
		{"ends", renewalRow{Status: "active", CancelAtEnd: true}, "ends", 0},
		{"lapsed", renewalRow{Status: "canceled", Lapsed: true}, "lapsed", 0},
	} {
		got := c.row.out(at, 7)
		if got.State != c.state || got.GraceDaysLeft != c.left {
			t.Errorf("%s: state %q left %d, want %q %d", c.name, got.State, got.GraceDaysLeft, c.state, c.left)
		}
	}
}

// TestRenewalsViewPG runs the three queries on real Postgres.
func TestRenewalsViewPG(t *testing.T) {
	e := openPG(t)
	useClock(t, time.Date(2027, 6, 15, 12, 0, 0, 0, time.UTC))
	seed(t, e, `INSERT INTO tiers (slug, name, annual_amount) VALUES ('full', 'Full', 48000), ('team', 'Team', 90000)`)
	type m struct {
		email, tier, status, interval, collection string
		end                                       string
		cancel                                    bool
		pastDue, invoiceDue                       string
		company                                   string
	}
	for _, r := range []m{
		{email: "m1@example.com", tier: "full", status: "active", interval: "year", collection: "card", end: "2027-07-10"},
		{email: "m2@example.com", tier: "full", status: "active", interval: "year", collection: "invoice", end: "2027-08-10", company: "Acme Ltd"},
		{email: "m3@example.com", tier: "team", status: "active", interval: "year", collection: "card", end: "2027-09-01"},
		{email: "m4@example.com", tier: "full", status: "active", interval: "year", collection: "card", end: "2027-12-01"},
		{email: "m5@example.com", tier: "full", status: "past_due", interval: "year", collection: "card", end: "2027-06-12", pastDue: "2027-06-12"},
		{email: "m6@example.com", tier: "full", status: "active", interval: "year", collection: "invoice", end: "2028-05-01", invoiceDue: "2027-06-10"},
		{email: "m7@example.com", tier: "full", status: "active", interval: "year", collection: "invoice", end: "2028-05-01", invoiceDue: "2027-05-01"},
		{email: "m8@example.com", tier: "full", status: "canceled", interval: "year", collection: "card", end: "2027-03-01"},
		{email: "m9@example.com", tier: "full", status: "canceled", interval: "year", collection: "card", end: "2026-03-01"},
		{email: "m10@example.com", tier: "full", status: "active", interval: "month", collection: "card", end: "2027-06-20"},
		{email: "m11@example.com", tier: "full", status: "active", interval: "year", collection: "card", end: "2027-07-01", cancel: true},
	} {
		seed(t, e, `INSERT INTO members (email, status, source, added_by, tier_slug, plan_status, plan_interval, collection, current_period_end, cancel_at_period_end, past_due_since, invoice_due_at, billing_company)
			VALUES ($1, 'active', '', 'admin', $2, $3, $4, $5, $6::timestamptz, $7, nullif($8, '')::timestamptz, nullif($9, '')::timestamptz, nullif($10, ''))`,
			r.email, r.tier, r.status, r.interval, r.collection, r.end, r.cancel, r.pastDue, r.invoiceDue, r.company)
	}
	seed(t, e, `INSERT INTO renewal_reminders (member_id, period_end, sent_at) SELECT id, current_period_end, now() FROM members WHERE email = 'm2@example.com'`)
	seed(t, e, `INSERT INTO invoices (stripe_invoice_id, member_id, subscription_id, status, amount, currency, paid_at, created_at, updated_at)
		SELECT 'in_p' || id, id, 'sub_' || id, 'paid', 48000, 'gbp', '2027-02-01T00:00:00Z', now(), now() FROM members WHERE email IN ('m1@example.com', 'm4@example.com')`)
	seed(t, e, `INSERT INTO invoices (stripe_invoice_id, member_id, subscription_id, status, amount, currency, paid_at, created_at, updated_at)
		SELECT 'in_q' || id, id, 'sub_' || id, 'paid', 90000, 'gbp', '2027-04-01T00:00:00Z', now(), now() FROM members WHERE email = 'm3@example.com'`)
	seed(t, e, `INSERT INTO invoices (stripe_invoice_id, member_id, subscription_id, status, amount, currency, paid_at, created_at, updated_at)
		SELECT 'in_old' || id, id, 'sub_' || id, 'paid', 48000, 'gbp', '2026-12-31T00:00:00Z', now(), now() FROM members WHERE email = 'm1@example.com'`)

	counts, rows, dues, err := renewalsView(now(), true)
	if err != nil {
		t.Fatal(err)
	}
	if counts != (renewalCounts{Due30: 1, Due60: 2, Due90: 3, Grace: 2, LapsedYear: 2}) {
		t.Errorf("counts %+v", counts)
	}
	var got []string
	for _, r := range rows {
		got = append(got, r.email+" "+r.State)
	}
	want := []string{
		"m5@example.com grace", "m11@example.com ends", "m1@example.com auto-renews", "m2@example.com reminder sent",
		"m3@example.com auto-renews", "m6@example.com grace", "m8@example.com lapsed", "m7@example.com lapsed",
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("rows\n got %q\nwant %q", got, want)
	}
	if rows[0].email != "m5@example.com" || rows[len(rows)-1].State != "lapsed" || rows[len(rows)-2].State != "lapsed" {
		t.Errorf("order: first %s, last two %q %q", rows[0].email, rows[len(rows)-2].State, rows[len(rows)-1].State)
	}
	if !slices.Equal(dues, []renewalDues{{"Full", "GBP", 96000}, {"Team", "GBP", 90000}}) {
		t.Errorf("dues %+v", dues)
	}
}
