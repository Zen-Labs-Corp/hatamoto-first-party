package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// End-to-end checks of the form flow on a real database: the real handlers
// (serve, pageFilter, runUpkeep) run against the fake host of pghost_test.go.
// Every redirect is followed into pageFilter to see which section it shows.

// marker is the value a free-text answer carries, so a search finds it
// wherever it leaks to.
func marker(key string) string { return "MRK-" + key + "-7f3a" }

// logSink records the log lines of the plugin.
type logSink struct {
	mu    sync.Mutex
	lines []string
}

// captureLogs wraps the fake host so every log message is kept.
func captureLogs(e *pgEnvT) *logSink {
	s := &logSink{}
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnLog {
			if m, ok := args.(map[string]any); ok {
				s.mu.Lock()
				s.lines = append(s.lines, fmt.Sprint(m["message"]))
				s.mu.Unlock()
			}
			return nil
		}
		return inner(fn, args, out)
	}
	return s
}

// queryText runs a query that selects one text cell, in the test schema.
func queryText(t *testing.T, e *pgEnvT, sql string, args ...any) string {
	t.Helper()
	ctx := context.Background()
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SET LOCAL search_path = "+e.schema); err != nil {
		t.Fatal(err)
	}
	var s string
	if err := tx.QueryRow(ctx, sql, args...).Scan(&s); err != nil {
		t.Fatalf("queryText: %v: %.80q", err, sql)
	}
	return s
}

// dumpTables returns every row of every table of the schema as text, by table.
func dumpTables(t *testing.T, e *pgEnvT) map[string]string {
	t.Helper()
	names := queryText(t, e, `SELECT coalesce(string_agg(table_name, ',' ORDER BY table_name), '') FROM information_schema.tables WHERE table_schema = $1`, e.schema)
	out := map[string]string{}
	for _, name := range strings.Split(names, ",") {
		out[name] = queryText(t, e, `SELECT coalesce(string_agg(t::text, E'\n'), '') FROM `+name+` t`)
	}
	if len(out) < 10 {
		t.Fatalf("%d tables dumped", len(out))
	}
	return out
}

// noMarkers fails once for each place a marker was found; it names the place
// and never prints the text.
func noMarkers(t *testing.T, where, text string) {
	t.Helper()
	if strings.Contains(text, "MRK-") {
		t.Errorf("an answer marker is in %s", where)
	}
}

// sameDump fails when any table differs from before.
func sameDump(t *testing.T, e *pgEnvT, before map[string]string, what string) {
	t.Helper()
	for name, rows := range dumpTables(t, e) {
		if rows != before[name] {
			t.Errorf("%s changed table %s", what, name)
		}
	}
}

// publishCopy copies a starter, sets a retention period, publishes it and turns
// site start on. It returns the slug of the copy.
func publishCopy(t *testing.T, e *pgEnvT, starter string) string {
	t.Helper()
	if err := ensureStarters(); err != nil {
		t.Fatal(err)
	}
	id := strconv.FormatInt(count(t, e, `SELECT id FROM pti_forms WHERE starter AND slug = $1`, starter), 10)
	copyID := cloneForm(t, id)
	setRetention(t, copyID, "12")
	fillBlanks(t, e)
	if code, body := publish(t, copyID); code != http.StatusOK {
		t.Fatalf("publish = %d %v", code, body)
	}
	seed(t, e, `UPDATE pti_forms SET site_start = true WHERE id = $1::bigint`, copyID)
	return copySlug(starter, 1)
}

// starterWithKey is the slug of the starter form that has a field with key.
func starterWithKey(t *testing.T, key string) string {
	t.Helper()
	forms, _, err := loadStarters()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range forms {
		for _, st := range f.Definition.Steps {
			for _, fd := range st.Fields {
				if fd.Key == key {
					return f.Slug
				}
			}
		}
	}
	t.Fatalf("no starter has a %s field", key)
	return ""
}

// seedBigForm adds a live site-start form of three steps; the second holds
// enough long text fields to be over the sealing cap.
func seedBigForm(t *testing.T, e *pgEnvT) {
	t.Helper()
	var big []string
	for i := 1; i <= 20; i++ {
		big = append(big, fmt.Sprintf(`{"type":"textarea","key":"q%d","label":"Question %d"}`, i, i))
	}
	def := `{"version":1,"steps":[{"title":"One","fields":[{"type":"text","key":"city","label":"City"}]},` +
		`{"title":"Two","fields":[` + strings.Join(big, ",") + `]},` +
		`{"title":"Three","fields":[{"type":"text","key":"note","label":"Note"}]}]}`
	seed(t, e, `INSERT INTO pti_forms (slug, title, status, site_start, retention_months, current_version) VALUES ('big-form', 'Big form', 'live', true, 12, 1)`)
	seed(t, e, `INSERT INTO pti_form_versions (form, version, definition, published_at) SELECT id, 1, $1::jsonb, now() FROM pti_forms WHERE slug = 'big-form'`, def)
}

// show runs the page filter on a Location and returns the one block it fills.
func show(t *testing.T, loc *url.URL) sdk.Block {
	t.Helper()
	q := map[string]string{}
	for k, v := range loc.Query() {
		q[k] = v[0]
	}
	out, err := pageFilter(sdk.PageContext{Path: loc.Path, Query: q})
	if err != nil || len(out.Blocks) != 1 {
		t.Fatalf("page %s: %d blocks, %v", loc.Path, len(out.Blocks), err)
	}
	return out.Blocks[0]
}

// redirect parses the Location of a no-store 303.
func redirect(t *testing.T, res sdk.HTTPResponse) *url.URL {
	t.Helper()
	u, err := url.Parse(location(t, res))
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// fillStep is one posted step: its number and its answers.
type fillStep struct {
	no int
	v  url.Values
}

// filled is what fill saw.
type filled struct {
	tok   string
	shown map[string]sdk.Block // the block shown for each step query value
}

// fill opens the form by its site start and posts the steps in order. Every
// redirect is followed into the page filter and must show the next step; with
// sign, the last step goes to /sign and the redirect must show the done page.
func fill(t *testing.T, slug string, steps []fillStep, sign bool) filled {
	t.Helper()
	got := filled{shown: map[string]sdk.Block{}}
	res, err := serve(sdk.HTTPRequest{Method: "GET", Path: routeStart, Pattern: routeStart, Query: url.Values{qForm: {slug}}})
	if err != nil {
		t.Fatal(err)
	}
	u := redirect(t, res)
	if b := show(t, u); u.Path != pathIntake || b.Type != secStep || b.Content["step"] != "1" || b.Content["ask_name"] != true {
		t.Fatalf("start shows %s %v", b.Type, b.Content["step"])
	}
	for i, s := range steps {
		v := url.Values{}
		for k, vals := range s.v {
			v[k] = vals
		}
		v[qStep], v[pGo] = []string{strconv.Itoa(s.no)}, []string{goNext}
		if got.tok == "" {
			v[qForm], v[pName] = []string{slug}, []string{"Jane Smith"}
		} else {
			v[qToken] = []string{got.tok}
		}
		last := sign && i == len(steps)-1
		route, want := routeStep, s.no+1
		if i+1 < len(steps) {
			want = steps[i+1].no
		}
		if last {
			route = routeSign
		}
		res, err := serve(post(route, v))
		if err != nil {
			t.Fatal(err)
		}
		u := redirect(t, res)
		got.tok = u.Query().Get(qToken)
		b := show(t, u)
		if last {
			if u.Path != pathDone || b.Type != secDone || got.tok == "" {
				t.Fatalf("sign shows %s at %s", b.Type, u.Path)
			}
			continue
		}
		if u.Path != pathIntake || b.Type != secStep || b.Content["step"] != strconv.Itoa(want) {
			t.Fatalf("step %d shows %s %v at %s, want step %d", s.no, b.Type, b.Content["step"], u.Path, want)
		}
		got.shown[strconv.Itoa(want)] = b
	}
	return got
}

// adultSteps are the answers of the three steps of the starter with an
// under_care field. Free
// text carries a marker; the email, a date, a number and the typed name are
// ordinary values.
func adultSteps() []fillStep {
	return []fillStep{
		{1, url.Values{"a.birth_date": {"1990-05-17"}, "a.phone": {marker("phone")}, "a.email": {"jane@example.com"}, "a.address": {marker("address")}}},
		{2, url.Values{"a.under_care": {"yes"}, "m.under_care": {marker("under_care_more")}, "a.medicines": {"no"},
			"a.allergies": {"yes"}, "m.allergies": {marker("allergies_more")}, "a.sleep_hours": {"7"}, "a.other": {marker("other")}}},
		{3, url.Values{"a.consent_privacy": {"yes"}, "a.consent_agreement": {"yes"}, "a.consent_news": {"yes"}, "a.signature": {"Jane Smith"}}},
	}
}

func TestPGFlowNothingReadableLeaks(t *testing.T) {
	e := openPG(t)
	e.settings = `{"notify_email":"desk@example.com"}`
	logs := captureLogs(e)
	slug := publishCopy(t, e, starterWithKey(t, "under_care"))

	got := fill(t, slug, adultSteps(), true)
	if n := count(t, e, `SELECT count(*) FROM pti_response_steps`); n != 3 {
		t.Errorf("%d step rows, want 3 (one per visible step)", n)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_consents WHERE version = 1 AND typed_name = 'Jane Smith' AND signer = 'self'`); n != 3 {
		t.Errorf("%d consent rows at the pinned version, want 3", n)
	}
	if got.tok == "" || count(t, e, `SELECT count(*) FROM pti_responses WHERE status = 'done'`) != 1 {
		t.Fatal("the response is not done")
	}
	for name, rows := range dumpTables(t, e) {
		noMarkers(t, "table "+name+" after submit", rows)
	}

	runUpkeep()
	e.mu.Lock()
	mails := append([]sdk.MailSendArgs(nil), e.mails...)
	e.mu.Unlock()
	if len(mails) != 2 {
		t.Fatalf("%d mails sent, want a receipt and a staff notice", len(mails))
	}
	for i, m := range mails {
		noMarkers(t, fmt.Sprintf("mail %d", i+1), m.Subject+"\n"+m.Text+"\n"+m.HTML)
	}
	for name, rows := range dumpTables(t, e) {
		noMarkers(t, "table "+name, rows)
	}
	logs.mu.Lock()
	noMarkers(t, "a log line", strings.Join(logs.lines, "\n"))
	logs.mu.Unlock()
}

func TestPGFlowResumeAndExpire(t *testing.T) {
	e := openPG(t)
	slug := publishCopy(t, e, starterWithKey(t, "under_care"))

	got := fill(t, slug, adultSteps()[:2], false)
	tok := got.tok
	at := func(path string, q url.Values) *url.URL {
		return &url.URL{Path: path, RawQuery: q.Encode()}
	}
	if b := show(t, at(pathIntake, url.Values{qToken: {tok}})); b.Type != secStep || b.Content["step"] != "3" {
		t.Errorf("a re-opened link shows %s %v, want step 3", b.Type, b.Content["step"])
	}
	b := show(t, at(pathIntake, url.Values{qToken: {tok}, qStep: {"2"}}))
	raw, _ := json.Marshal(b.Content)
	if b.Content["step"] != "2" || !strings.Contains(string(raw), marker("other")) || !strings.Contains(string(raw), marker("allergies_more")) {
		t.Error("step 2 does not show the saved answers")
	}

	base := time.Now()
	orig := now
	now = func() time.Time { return base.Add(7*24*time.Hour + time.Minute) }
	t.Cleanup(func() { now = orig })
	if b := show(t, at(pathIntake, url.Values{qToken: {tok}})); b.Type != secNotice || b.Content["title"] != "This form has expired" {
		t.Errorf("an old draft shows %s %v", b.Type, b.Content["title"])
	}
	res, err := serve(post(routeStep, url.Values{qToken: {tok}, qStep: {"3"}, pGo: {goNext}}))
	if err != nil {
		t.Fatal(err)
	}
	if u := redirect(t, res); u.Path != pathIntake || u.Query().Get(qStep) != "" {
		t.Errorf("a post after expiry goes to %s?%s", u.Path, u.RawQuery)
	}
	if count(t, e, `SELECT count(*) FROM pti_response_steps`) != 2 {
		t.Error("a step was saved after the draft expired")
	}

	runUpkeep()
	for _, tbl := range []string{"pti_responses", "pti_response_steps", "pti_links", "pti_people"} {
		if n := count(t, e, `SELECT count(*) FROM `+tbl); n != 0 {
			t.Errorf("%d rows left in %s after the clean-up", n, tbl)
		}
	}
}

// childSteps are the answers of the four steps of the child starter; the
// guardian step is step 3.
func childSteps(birth string, guardian bool) []fillStep {
	steps := []fillStep{
		{1, url.Values{"a.birth_date": {birth}, "a.phone": {marker("phone")}, "a.address": {marker("address")}}},
		{2, url.Values{"a.child_school": {marker("school")}, "a.allergies": {"no"}, "a.medicines": {"no"}, "a.concerns": {marker("concerns")}}},
	}
	if guardian {
		steps = append(steps, fillStep{3, url.Values{"a.guardian_name": {"Alex Smith"}, "a.relationship": {"Mother"}, "a.consent_guardian": {"yes"}}})
	}
	return append(steps, fillStep{4, url.Values{"a.consent_privacy": {"yes"}, "a.consent_agreement": {"yes"}, "a.consent_news": {"yes"}, "a.signature": {"Alex Smith"}}})
}

func TestPGFlowGuardian(t *testing.T) {
	today := time.Now().UTC()
	age := 16
	for _, c := range []struct {
		name     string
		birth    time.Time
		guardian bool
		consents int64
	}{
		{"under the guardian age", today.AddDate(-(age - 1), 0, 0), true, 4},
		{"at the guardian age", today.AddDate(-age, 0, 0), false, 3},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := openPG(t)
			e.settings = `{"guardian_age":16}`
			slug := publishCopy(t, e, "child-and-guardian")
			got := fill(t, slug, childSteps(c.birth.Format("2006-01-02"), c.guardian), true)

			last, _ := json.Marshal(got.shown["4"].Content)
			if has := strings.Contains(string(last), "parent or guardian"); has != c.guardian {
				t.Errorf("the sign label names a guardian = %v, want %v", has, c.guardian)
			}
			signer, other := "self", "guardian"
			if c.guardian {
				signer, other = other, signer
				if g := got.shown["3"].Content["guardian"]; g != true {
					t.Errorf("step 3 guardian flag = %v", g)
				}
			}
			if n := count(t, e, `SELECT count(*) FROM pti_consents WHERE signer = $1`, signer); n != c.consents {
				t.Errorf("%d consent rows for signer %s, want %d", n, signer, c.consents)
			}
			if n := count(t, e, `SELECT count(*) FROM pti_consents WHERE signer = $1`, other); n != 0 {
				t.Errorf("%d consent rows for signer %s, want none", n, other)
			}
			want := int64(3)
			if c.guardian {
				want = 4
			}
			if n := count(t, e, `SELECT count(*) FROM pti_response_steps`); n != want {
				t.Errorf("%d step rows, want %d", n, want)
			}
		})
	}
}

func TestPGFlowRefusals(t *testing.T) {
	e := openPG(t)
	slug := publishCopy(t, e, starterWithKey(t, "under_care"))
	seedBigForm(t, e)
	form := url.Values{qStep: {"1"}, pGo: {goNext}, "a.phone": {marker("again")}}

	// A token that is not any draft's: the one friendly page, nothing written.
	before := dumpTables(t, e)
	tok, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	v := url.Values{qToken: {tok}}
	for k, vals := range form {
		v[k] = vals
	}
	res, err := serve(post(routeStep, v))
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != http.StatusNotFound || res.Body != friendlyPage(http.StatusNotFound, loadSettings()).Body {
		t.Errorf("an unknown token answered %d", res.Status)
	}
	sameDump(t, e, before, "a post with an unknown token")

	// A sent form: back to the done page, nothing written.
	done := fill(t, slug, adultSteps(), true).tok
	before = dumpTables(t, e)
	v = url.Values{qToken: {done}}
	for k, vals := range form {
		v[k] = vals
	}
	res, err = serve(post(routeStep, v))
	if err != nil {
		t.Fatal(err)
	}
	if got := location(t, res); got != pathDone+"?t="+done {
		t.Errorf("a post after the form was sent goes to %s", strings.Split(got, "?")[0])
	}
	sameDump(t, e, before, "a post after the form was sent")

	// A step over the sealing cap: the step is shown again as too long and the
	// saved draft stays as it was.
	saved := fill(t, "big-form", []fillStep{
		{1, url.Values{"a.city": {"Springfield"}}},
		{2, url.Values{"a.q1": {"short"}}},
	}, false)
	before = dumpTables(t, e)
	v = url.Values{qToken: {saved.tok}, qStep: {"2"}, pGo: {goNext}}
	for i := 1; i <= 20; i++ {
		v["a.q"+strconv.Itoa(i)] = []string{strings.Repeat("x", capLong)}
	}
	res, err = serve(post(routeStep, v))
	if err != nil {
		t.Fatal(err)
	}
	u := redirect(t, res)
	if u.Path != pathIntake || u.Query().Get(qStep) != "2big" {
		t.Errorf("a too long step goes to %s?%s", u.Path, u.RawQuery)
	}
	if b := show(t, u); b.Type != secStep || b.Content["notice"] != textTooLong {
		t.Errorf("the too long step shows %s %v", b.Type, b.Content["notice"])
	}
	sameDump(t, e, before, "a step over the sealing cap")
}
