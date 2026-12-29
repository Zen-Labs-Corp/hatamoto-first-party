package main

import (
	"bytes"
	"encoding/json"
	"html/template"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// accountSetup is a signed-in member with two lists, a label, two saved posts
// (one of which the host no longer has) and a second member with rows of its own.
func accountSetup(t *testing.T) (*fakeHost, *model, map[string]string) {
	t.Helper()
	h, m := site(t)
	m.members = append(m.members,
		&memberRow{ID: 1, Email: "ada@example.com", Status: "active", Created: t0, LastActive: t0},
		&memberRow{ID: 2, Email: "bob@example.com", Status: "active", Created: t0, LastActive: t0})
	m.segments = []*segmentRow{{ID: 1, Kind: "list", Slug: "weekly", Name: "Weekly digest"}, {ID: 2, Kind: "list", Slug: "news", Name: "News"}, {ID: 3, Kind: "label", Slug: "vip", Name: "VIP"}}
	m.memberSegs[[2]int64{1, 1}] = true
	m.memberSegs[[2]int64{1, 3}] = true
	m.memberSegs[[2]int64{2, 2}] = true
	m.saved = []*savedRow{{1, "p1", t0}, {1, "gone", t0.Add(time.Minute)}, {1, "p2", t0.Add(2 * time.Minute)}, {2, "p1", t0}}
	h.entities = append(h.entities,
		map[string]any{"id": "p1", "path": "/posts/one", "name": "Post one"},
		map[string]any{"id": "p2", "path": "/posts/two", "name": "Post two"})
	h.db[sqlPodcastInUse] = func([]any) (string, int64, error) { return "false", 0, nil }
	raw, _, err := createSession(1)
	if err != nil {
		t.Fatal(err)
	}
	return h, m, map[string]string{"s": raw}
}

func renderTemplate(t *testing.T, file, name string, data any) string {
	t.Helper()
	tpl, err := template.ParseFiles(append([]string{file}, partialFiles(t)...)...)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := tpl.ExecuteTemplate(&b, name, data); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestAccountPage(t *testing.T) {
	_, m, cookies := accountSetup(t)
	out, _ := pageFilter(pageAt("/account", nil, cookies))
	b := blockOf(t, out, "members_account")
	if b.Content["state"] != "member" || b.Content["plan"] != "Free member" || b.Content["saved_count"] != 2 {
		t.Fatalf("content %v", b.Content)
	}
	html := renderSection(t, "members_account", b.Content)
	for _, want := range []string{
		`<form method="post" action="/p/members/prefs">`, `<form method="post" action="/p/members/unsave">`, `<form method="post" action="/p/members/signout">`,
		`name="csrf" value="` + m.sessions[0].CSRF + `"`, `<input type="checkbox" name="list" value="weekly" aria-labelledby="hm-ln-weekly" aria-describedby="hm-ld-weekly" checked>`, `<input type="checkbox" name="list" value="news" aria-labelledby="hm-ln-news" aria-describedby="hm-ld-news">`,
		"Free member", "Saved (2)", `<a href="/posts/two">Post two</a>`, `<a href="/posts/one">Post one</a>`, `<a href="/p/members/export/me">Download my data</a>`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("rendered section lacks %q:\n%s", want, html)
		}
	}
	if i, j := strings.Index(html, "<p>ada@example.com</p>"), strings.Index(html, "<h2>Your plan</h2>"); i < 0 || j < 0 || i > j {
		t.Error("the email is not a plain paragraph before the plan heading")
	}
	if !regexp.MustCompile(`<h2>Your plan</h2>\s*<p><strong>[^<]*</strong></p>`).MatchString(html) {
		t.Error("the plan paragraph does not follow the heading with only a strong child")
	}
	if strings.Index(html, "Post two") > strings.Index(html, "Post one") {
		t.Error("saved posts are not newest first")
	}
	if strings.Contains(strings.ToLower(html), "<script") {
		t.Error("account section holds a script")
	}
	// Signed out: a link to sign in, no forms.
	out, _ = pageFilter(pageAt("/account", nil, nil))
	b = blockOf(t, out, "members_account")
	html = renderSection(t, "members_account", b.Content)
	if b.Content["state"] != "signed_out" || !strings.Contains(html, `href="/signin?from=/account"`) || strings.Contains(html, "<form") || strings.Contains(html, "<h2") {
		t.Fatalf("signed out: %v\n%s", b.Content, html)
	}
}

func TestAccountListDescription(t *testing.T) {
	_, m, cookies := accountSetup(t)
	m.segments[0].Description = "One note <b>a</b> week"
	out, _ := pageFilter(pageAt("/account", nil, cookies))
	html := renderSection(t, "members_account", blockOf(t, out, "members_account").Content)
	if !strings.Contains(html, `<span><span id="hm-ln-weekly">Weekly digest</span> <small id="hm-ld-weekly">One note &lt;b&gt;a&lt;/b&gt; week</small></span>`) || !strings.Contains(html, `<span><span id="hm-ln-news">News</span></span>`) ||
		!strings.Contains(html, `<label><input type="checkbox" name="list" value="weekly" aria-labelledby="hm-ln-weekly" aria-describedby="hm-ld-weekly"`) || !strings.Contains(html, `value="news" aria-labelledby="hm-ln-news" aria-describedby="hm-ld-news"`) {
		t.Errorf("descriptions:\n%s", html)
	}
}

func TestAccountSavedDekExcerptOnly(t *testing.T) {
	h, _, cookies := accountSetup(t)
	h.entities = []map[string]any{
		{"id": "p1", "path": "/posts/one", "name": "Post one", "attributes": map[string]any{"excerpt": "A short <b>dek</b>.", "content": "<p>SENTINELBODY secret words</p>"}},
		{"id": "p2", "path": "/posts/two", "name": "Post two", "attributes": map[string]any{"content": "<p>SENTINELBODY secret words</p>"}},
	}
	out, _ := pageFilter(pageAt("/account", nil, cookies))
	html := renderSection(t, "members_account", blockOf(t, out, "members_account").Content)
	if !strings.Contains(html, `<a href="/posts/one">Post one</a><small>A short &lt;b&gt;dek&lt;/b&gt;.</small>`) {
		t.Errorf("no dek:\n%s", html)
	}
	if strings.Contains(html, "SENTINELBODY") || strings.Contains(html, "secret words") {
		t.Errorf("body words reached the page:\n%s", html)
	}
	if li := html[strings.Index(html, `<a href="/posts/two">`):]; strings.Contains(li[:strings.Index(li, "</li>")], "<small>") {
		t.Errorf("a post without an excerpt has a dek:\n%s", html)
	}
	// A long excerpt is cut.
	h.entities[0]["attributes"] = map[string]any{"excerpt": strings.Repeat("é", 300)}
	out, _ = pageFilter(pageAt("/account", nil, cookies))
	html = renderSection(t, "members_account", blockOf(t, out, "members_account").Content)
	if !strings.Contains(html, "<small>"+strings.Repeat("é", 200)+"…</small>") {
		t.Errorf("long dek not cut to 200 runes:\n%s", html)
	}
}

func TestSavePartial(t *testing.T) {
	html := renderTemplate(t, "partials/save.html", "plugin/members/save", map[string]any{"id": "p1", "path": "/posts/one"})
	for _, want := range []string{`<form method="post" action="/p/members/save">`, `name="entity_id" value="p1"`, `name="return_to" value="/posts/one"`} {
		if !strings.Contains(html, want) {
			t.Errorf("partial lacks %q: %s", want, html)
		}
	}
}

func TestSaveUnsaveForm(t *testing.T) {
	h, m, cookies := accountSetup(t)
	res := post("/save", url.Values{"entity_id": {"p9"}, "return_to": {"/posts/nine"}}, cookies)
	if res.Status != 303 || loc(res) != "/posts/nine" {
		t.Fatalf("save: %d %q", res.Status, loc(res))
	}
	if len(m.saved) != 5 {
		t.Fatalf("saved %d", len(m.saved))
	}
	post("/save", url.Values{"entity_id": {"p9"}, "return_to": {"/posts/nine"}}, cookies)
	if len(m.saved) != 5 {
		t.Fatalf("duplicate save added a row: %d", len(m.saved))
	}
	if res := post("/save", url.Values{"entity_id": {"x/../y"}, "return_to": {"/"}}, cookies); res.Status != 400 {
		t.Fatalf("bad id: %d", res.Status)
	}
	if res := post("/save", url.Values{"entity_id": {strings.Repeat("a", 65)}}, cookies); res.Status != 400 {
		t.Fatalf("long id: %d", res.Status)
	}
	if res := post("/save", url.Values{"entity_id": {"p8"}, "return_to": {"https://evil.example.com/"}}, cookies); loc(res) != "/" {
		t.Fatalf("offsite return_to: %q", loc(res))
	}
	// No session: sign in first.
	res = post("/save", url.Values{"entity_id": {"p7"}, "return_to": {"/posts/seven"}}, nil)
	if res.Status != 303 || loc(res) != "/signin?from=%2Fposts%2Fseven" {
		t.Fatalf("no session: %d %q", res.Status, loc(res))
	}
	// Unsave needs the CSRF token.
	n := len(m.saved)
	res = post("/unsave", url.Values{"entity_id": {"p9"}, "csrf": {"wrong"}}, cookies)
	if res.Status != 403 || len(m.saved) != n {
		t.Fatalf("wrong csrf: %d, %d rows", res.Status, len(m.saved))
	}
	res = post("/unsave", url.Values{"entity_id": {"p9"}, "csrf": {m.sessions[0].CSRF}, "return_to": {"/x"}}, cookies)
	if res.Status != 303 || loc(res) != "/account" || len(m.saved) != n-1 {
		t.Fatalf("unsave: %d %q, %d rows", res.Status, loc(res), len(m.saved))
	}
	for _, s := range m.saved {
		if s.MemberID == 1 && s.EntityID == "p9" {
			t.Fatal("row kept")
		}
	}
	assertNoSecrets(t, h.logs, cookies["s"])
}

func TestPrefsRoundTrip(t *testing.T) {
	_, m, cookies := accountSetup(t)
	csrf := m.sessions[0].CSRF
	if res := post("/prefs", url.Values{"list": {"news"}, "return_to": {"/account"}}, cookies); res.Status != 403 {
		t.Fatalf("no csrf: %d", res.Status)
	}
	res := post("/prefs", url.Values{"csrf": {csrf}, "list": {"news", "nope"}, "return_to": {"/welcome"}}, cookies)
	if res.Status != 303 || loc(res) != "/welcome" {
		t.Fatalf("prefs: %d %q", res.Status, loc(res))
	}
	if m.memberSegs[[2]int64{1, 1}] || !m.memberSegs[[2]int64{1, 2}] {
		t.Fatalf("lists not replaced: %v", m.memberSegs)
	}
	if !m.memberSegs[[2]int64{1, 3}] || !m.memberSegs[[2]int64{2, 2}] {
		t.Fatalf("label or other member touched: %v", m.memberSegs)
	}
	last := m.consents[len(m.consents)-1]
	if last.Kind != "prefs" || !last.Confirmed || last.How != "form" || last.MemberID != 1 || last.TextVersion != prefsTextVersion {
		t.Fatalf("consent %+v", last)
	}
	// The welcome form returns to the page the reader came from, when that is a clean path.
	res = post("/prefs", url.Values{"csrf": {csrf}, "return_to": {"/welcome"}, "from": {"/posts/x"}}, cookies)
	if res.Status != 303 || loc(res) != "/posts/x" {
		t.Fatalf("from: %d %q", res.Status, loc(res))
	}
	for _, from := range []string{"//evil.example", "https://evil.example", ""} {
		if res = post("/prefs", url.Values{"csrf": {csrf}, "return_to": {"/welcome"}, "from": {from}}, cookies); loc(res) != "/welcome" {
			t.Fatalf("from %q: %q", from, loc(res))
		}
	}
	if res = post("/prefs", url.Values{"csrf": {csrf}, "return_to": {"/account"}, "from": {"/posts/x"}}, cookies); loc(res) != "/account" {
		t.Fatalf("from ignored off the welcome page: %q", loc(res))
	}
	// All boxes off, and a return_to that is not a known page.
	res = post("/prefs", url.Values{"csrf": {csrf}, "return_to": {"/elsewhere"}}, cookies)
	if loc(res) != "/account" || m.memberSegs[[2]int64{1, 2}] {
		t.Fatalf("clear: %q %v", loc(res), m.memberSegs)
	}
}

func TestExportMe(t *testing.T) {
	_, m, cookies := accountSetup(t)
	m.consents = append(m.consents, &consentRow{MemberID: 1, Kind: "signup", TextVersion: "signup-v1", How: "form", Confirmed: true, Created: t0},
		&consentRow{MemberID: 2, Kind: "signup", TextVersion: "signup-v1", How: "form", Created: t0})
	m.tokens = append(m.tokens, &tokenRecord{Hash: strings.Repeat("a", 64), MemberID: 1, Purpose: "signin", Created: t0})
	res := do(sdkGet("/export/me", cookies))
	if res.Status != 200 || res.Headers["Content-Disposition"] != `attachment; filename="my-data.json"` ||
		res.Headers["Cache-Control"] != "no-store" || !strings.HasPrefix(res.Headers["Content-Type"], "application/json") {
		t.Fatalf("%d %v", res.Status, res.Headers)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(res.Body), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["member"].(map[string]any)["email"] != "ada@example.com" || len(doc["saved"].([]any)) != 3 || len(doc["consents"].([]any)) != 1 {
		t.Fatalf("doc %s", res.Body)
	}
	for _, key := range []string{"member", "consents", "lists", "labels", "saved", "events", "enrolments", "progress", "orders", "certificates"} {
		if _, ok := doc[key]; !ok {
			t.Errorf("no %q in the export", key)
		}
	}
	for _, key := range []string{"enrolments", "progress", "orders", "certificates"} {
		if rows, ok := doc[key].([]any); !ok || len(rows) != 0 {
			t.Errorf("%q = %v, want an empty array", key, doc[key])
		}
	}
	for _, bad := range []string{"bob@example.com", m.sessions[0].Hash, m.sessions[0].CSRF, m.tokens[0].Hash, "token_hash", "id_hash", "csrf"} {
		if strings.Contains(res.Body, bad) {
			t.Errorf("export holds %q", bad)
		}
	}
	if res := do(sdkGet("/export/me", nil)); res.Status != 303 || loc(res) != "/signin?from=%2Faccount" {
		t.Fatalf("no session: %d %q", res.Status, loc(res))
	}
}

// The course rows of the export carry the member's certificate code but no
// Stripe id and no order address.
func TestExportMeCourseSQL(t *testing.T) {
	for _, key := range []string{"'enrolments'", "'progress'", "'orders'", "'certificates'", "'code', x.code"} {
		if !strings.Contains(sqlExportMe, key) {
			t.Errorf("sqlExportMe lacks %s", key)
		}
	}
	for _, bad := range []string{"stripe_", "payment_intent", "o.email", "o.name"} {
		if strings.Contains(sqlExportMe, bad) {
			t.Errorf("sqlExportMe reads %s", bad)
		}
	}
}

func TestAccountNameSetsNameAndFillsEmptyCertificates(t *testing.T) {
	h, m, cookies := accountSetup(t)
	var sets, fills [][]any
	h.db[sqlSetName] = func(a []any) (string, int64, error) { sets = append(sets, a); return "", 1, nil }
	h.db[sqlCertFillName] = func(a []any) (string, int64, error) { fills = append(fills, a); return "", 1, nil }
	csrf := m.sessions[0].CSRF

	res := post("/prefs", url.Values{"csrf": {csrf}, "name": {"  Ada\nLovelace  "}}, cookies)
	if res.Status != 303 || loc(res) != "/account" {
		t.Fatalf("%d %q", res.Status, loc(res))
	}
	if len(sets) != 1 || sets[0][0] != float64(1) || sets[0][1] != "Ada Lovelace" || len(fills) != 1 || fills[0][1] != "Ada Lovelace" {
		t.Fatalf("sets %v fills %v", sets, fills)
	}
	// Long names are cut to 120 runes.
	post("/prefs", url.Values{"csrf": {csrf}, "name": {strings.Repeat("é", 300)}}, cookies)
	if got := sets[1][1].(string); len([]rune(got)) != 120 {
		t.Fatalf("name has %d runes", len([]rune(got)))
	}
	assertNoSecrets(t, h.logs, cookies["s"], csrf)
}

func TestAccountNameRefusals(t *testing.T) {
	h, m, cookies := accountSetup(t)
	h.db[sqlSetName] = func([]any) (string, int64, error) { t.Error("name written"); return "", 0, nil }
	h.db[sqlCertFillName] = func([]any) (string, int64, error) { t.Error("certificates written"); return "", 0, nil }
	if res := post("/prefs", url.Values{"name": {"Ada"}}, cookies); res.Status != 403 {
		t.Errorf("no csrf: %d", res.Status)
	}
	if res := post("/prefs", url.Values{"csrf": {"nope"}, "name": {"Ada"}}, cookies); res.Status != 403 {
		t.Errorf("wrong csrf: %d", res.Status)
	}
	if res := post("/prefs", url.Values{"csrf": {m.sessions[0].CSRF}, "name": {"Ada"}}, nil); res.Status != 403 {
		t.Errorf("signed out: %d", res.Status)
	}
}

func TestAccountNameDoesNotTouchIssuedNames(t *testing.T) {
	// The fill statement only reaches certificates whose name is empty.
	for _, want := range []string{"name = ''", "$2::text <> ''", "member_id = $1::bigint"} {
		if !strings.Contains(sqlCertFillName, want) {
			t.Errorf("missing %q", want)
		}
	}
	assertGuardWords(t, sqlSetName)
	assertGuardWords(t, sqlCertFillName)
}

func TestPrefsWithNameLeavesListsAlone(t *testing.T) {
	h, m, cookies := accountSetup(t)
	h.db[sqlSetName] = func([]any) (string, int64, error) { return "", 1, nil }
	h.db[sqlCertFillName] = func([]any) (string, int64, error) { return "", 1, nil }
	h.db[sqlPrefsRemove] = func([]any) (string, int64, error) { t.Error("lists changed by a name form"); return "", 0, nil }
	h.db[sqlPrefsAdd] = func([]any) (string, int64, error) { t.Error("lists changed by a name form"); return "", 0, nil }
	res := post("/prefs", url.Values{"csrf": {m.sessions[0].CSRF}, "name": {"Ada"}, "return_to": {"/account"}}, cookies)
	if res.Status != 303 || loc(res) != "/account" {
		t.Fatalf("%d %q", res.Status, loc(res))
	}
}

func accountContentOf(t *testing.T, cookies map[string]string) map[string]any {
	t.Helper()
	out, _ := pageFilter(pageAt("/account", nil, cookies))
	return blockOf(t, out, "members_account").Content
}

func TestAccountPlanKeptWithoutPlansWhenCoursesOff(t *testing.T) {
	h, _, cookies := accountSetup(t)
	h.db[sqlListTiers] = func([]any) (string, int64, error) { return "[]", 0, nil }
	c := accountContentOf(t, cookies)
	if c["no_plan"] != nil || c["plans_href"] != "/subscribe" || c["plan"] != "Free member" {
		t.Fatalf("content %v", c)
	}
}

func TestAccountPlanHiddenWithoutPlans(t *testing.T) {
	h, _, cookies := accountSetup(t)
	h.settings = `{"courses_enabled":"on"}`
	empty := func([]any) (string, int64, error) { return "[]", 0, nil }
	h.db[sqlMyCourses], h.db[sqlWithdrawable] = empty, empty
	h.db[sqlListTiers] = func([]any) (string, int64, error) { return "[]", 0, nil }
	c := accountContentOf(t, cookies)
	if c["no_plan"] != true || c["plans_href"] != nil {
		t.Fatalf("content %v", c)
	}
	html := renderSection(t, "members_account", c)
	for _, gone := range []string{"Your plan", "Free member", "See plans"} {
		if strings.Contains(html, gone) {
			t.Errorf("page still has %q", gone)
		}
	}
}

func TestAccountPlanKeptWhenTiersUnreadable(t *testing.T) {
	h, _, cookies := accountSetup(t)
	h.db[sqlListTiers] = func([]any) (string, int64, error) { return "", 0, &sdk.HostError{Code: sdk.ErrUnavailable} }
	c := accountContentOf(t, cookies)
	if c["no_plan"] != nil || c["plans_href"] != "/subscribe" || c["plan"] != "Free member" {
		t.Fatalf("content %v", c)
	}
}

func TestAccountPlanKeptWithAnOfferedTier(t *testing.T) {
	_, _, cookies := accountSetup(t)
	c := accountContentOf(t, cookies)
	if c["no_plan"] != nil || c["plans_href"] != "/subscribe" {
		t.Fatalf("content %v", c)
	}
	html := renderSection(t, "members_account", c)
	for _, want := range []string{"Your plan", "Free member", "See plans"} {
		if !strings.Contains(html, want) {
			t.Errorf("page lacks %q", want)
		}
	}
}

func TestAccountPlanKeptForPaidAndCompOnNoPlanSite(t *testing.T) {
	for name, ps := range map[string]planState{
		"paid": {Tier: "pro", Status: "active", Interval: "month", CustomerID: "cus_1"},
		"comp": {CompTier: "pro"},
	} {
		h, m, cookies := accountSetup(t)
		h.db[sqlListTiers] = func([]any) (string, int64, error) { return "[]", 0, nil }
		h.db[sqlTierBySlug] = func([]any) (string, int64, error) {
			return mustJSON([]tier{{Slug: "pro", Name: "Pro", Currency: "EUR", Monthly: i64(500)}}), 0, nil
		}
		m.plans[m.sessions[0].MemberID] = ps
		c := accountContentOf(t, cookies)
		if c["no_plan"] != nil || c["plan"] == "Free member" {
			t.Errorf("%s: content %v", name, c)
		}
	}
}

// The dues rows of the export carry states, amounts and dates, never a Stripe id.
// The billing company is the member's own entry and is exported.
func TestExportMeDuesSQL(t *testing.T) {
	for _, want := range []string{"'invoices'", "'renewal_reminders'", "FROM invoices i WHERE i.member_id = $1::bigint", "FROM renewal_reminders r WHERE r.member_id = $1::bigint", "'amount', x.amount", "'sent_at', x.sent_at"} {
		if !strings.Contains(sqlExportMe, want) {
			t.Errorf("sqlExportMe lacks %s", want)
		}
	}
	for _, bad := range []string{"subscription_id", "invoice_due_at"} {
		if strings.Contains(sqlExportMe, bad) {
			t.Errorf("sqlExportMe exports %s", bad)
		}
	}
}

// Orders never linked to the member are exported only for an address that has
// been proven by a sign-in (no pending checkout_ref).
func TestExportMeOrdersByVerifiedAddress(t *testing.T) {
	for _, want := range []string{"lower(u.email) = lower(m.email)", "m.checkout_ref IS NULL", "u.member_id IS NULL"} {
		if !strings.Contains(sqlExportMe, want) {
			t.Errorf("sqlExportMe lacks %s", want)
		}
	}
}

func TestAccountRenewsAndLapsed(t *testing.T) {
	end := t0.AddDate(0, 6, 0)
	past := t0.AddDate(0, 0, -40)
	due := t0.AddDate(0, 0, -3)
	epoch := time.Unix(0, 0)
	for _, c := range []struct {
		name       string
		plan       planState
		line       string
		renews     map[string]any
		lapsedLine string
		ended      string
	}{
		{"card renews", planState{Tier: "pro", Status: "active", Interval: "year", PeriodEnd: &end, Collection: "card"}, "Renews 1 Jul 2027", map[string]any{"date": "1 Jul 2027", "by": "by card"}, "", ""},
		{"no collection recorded is card", planState{Tier: "pro", Status: "active", Interval: "year", PeriodEnd: &end}, "Renews 1 Jul 2027", map[string]any{"date": "1 Jul 2027", "by": "by card"}, "", ""},
		{"invoice renews", planState{Tier: "pro", Status: "active", Interval: "year", PeriodEnd: &end, Collection: "invoice"}, "Renews 1 Jul 2027, by invoice", map[string]any{"date": "1 Jul 2027", "by": "by invoice"}, "", ""},
		{"invoice overdue inside the grace", planState{Tier: "pro", Status: "active", Interval: "year", PeriodEnd: &end, Collection: "invoice", InvoiceDueAt: &due}, "Invoice overdue", nil, "", ""},
		{"invoice past due status", planState{Tier: "pro", Status: "past_due", Interval: "year", PeriodEnd: &end, Collection: "invoice", PastDueSince: &due}, "Invoice overdue", nil, "", ""},
		{"card past due keeps its line", planState{Tier: "pro", Status: "past_due", Interval: "year", PeriodEnd: &end, Collection: "card", PastDueSince: &due}, "Payment failed: update your card", nil, "", ""},
		{"canceled and ended", planState{Tier: "pro", Status: "canceled", Interval: "year", PeriodEnd: &past}, "", nil, "Your membership ended on 22 Nov 2026. Renew to get your member access back.", "22 Nov 2026"},
		{"invoice lapsed after the grace", planState{Tier: "pro", Status: "active", Interval: "year", PeriodEnd: &end, Collection: "invoice", InvoiceDueAt: &past}, "", nil, "Your membership ended on 29 Nov 2026. Renew to get your member access back.", "29 Nov 2026"},
		{"first invoice never paid", planState{Tier: "pro", Status: "active", Interval: "year", PeriodEnd: &end, Collection: "invoice", InvoiceDueAt: &epoch}, "", nil, "Your membership has ended. Renew to get your member access back.", ""},
		{"never had a plan", planState{}, "", nil, "", ""},
		{"abandoned checkout", planState{Tier: "pro", Status: "incomplete_expired"}, "", nil, "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, m, cookies := accountSetup(t)
			h.db[sqlTierBySlug] = func([]any) (string, int64, error) {
				return mustJSON([]tier{{Slug: "pro", Name: "Pro", Currency: "EUR", Annual: i64(9000)}}), 0, nil
			}
			m.plans[1] = c.plan
			got := accountContentOf(t, cookies)
			if c.line != "" && !strings.HasSuffix(got["plan_meta"].(string), c.line) {
				t.Errorf("plan_meta %v, want it to end with %q", got["plan_meta"], c.line)
			}
			if r, _ := got["renews"].(map[string]any); !reflect.DeepEqual(r, c.renews) {
				t.Errorf("renews %v, want %v", got["renews"], c.renews)
			}
			l, _ := got["lapsed"].(map[string]any)
			if c.lapsedLine == "" {
				if l != nil {
					t.Errorf("lapsed %v", l)
				}
				return
			}
			if l["line"] != c.lapsedLine || l["ended"] != c.ended || l["renew_href"] != "/subscribe" {
				t.Errorf("lapsed %v", l)
			}
			html := renderSection(t, "members_account", got)
			if !strings.Contains(html, c.lapsedLine) || !strings.Contains(html, `<a href="/subscribe">Renew now</a>`) {
				t.Errorf("page lacks the lapsed block:\n%s", html)
			}
		})
	}
}

// The export carries the member's directory listing, its values and consents.
func TestExportMeListing(t *testing.T) {
	for _, key := range []string{"'listing'", "'listing_values'", "'listing_consents'", "FROM listings WHERE member_id = $1::bigint"} {
		if !strings.Contains(sqlExportMe, key) {
			t.Errorf("sqlExportMe lacks %s", key)
		}
	}
}

func TestAccountCardQuarter(t *testing.T) {
	end := t0.AddDate(0, 2, 0)
	tr := &tier{Slug: "box", Name: "Box", Currency: "EUR", Monthly: i64(1000), Quarterly: i64(2700), Annual: i64(9000)}
	for interval, want := range map[string]struct{ title, price string }{
		"quarter": {"Box, every 3 months", shortAmount(2700, "EUR")},
		"month":   {"Box, monthly", shortAmount(1000, "EUR")},
		"year":    {"Box, yearly", shortAmount(9000, "EUR")},
	} {
		c := planCardFor(planState{Tier: "box", Status: "active", Interval: interval, PeriodEnd: &end}, tr, t0, 0)
		if c.Title != want.title || c.Price != want.price {
			t.Errorf("%s: %q %q, want %q %q", interval, c.Title, c.Price, want.title, want.price)
		}
	}
}

// The export carries the private feed's dates and fetch days, never the
// token, its nonce or its hash.
func TestExportMePodcastFeedSQL(t *testing.T) {
	for _, want := range []string{"'podcast_feed'", "FROM podcast_tokens t WHERE t.member_id = $1::bigint", "'fetch_days'", "'last_fetch_at', t.last_fetch_at"} {
		if !strings.Contains(sqlExportMe, want) {
			t.Errorf("sqlExportMe lacks %s", want)
		}
	}
	for _, bad := range []string{"token_hash", "nonce"} {
		if strings.Contains(sqlExportMe, bad) {
			t.Errorf("sqlExportMe reads %s", bad)
		}
	}
}
