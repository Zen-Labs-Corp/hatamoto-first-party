package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// mailFake is a fake host for the mail cron. It answers the claim with rows,
// records every queue statement and mail, and can fail the send.
type mailFake struct {
	t        *testing.T
	rows     string // JSON array answered to the claim
	cands    string // JSON array answered to the candidates query
	settings string
	sendErr  func(n int) error // n counts sends from 1
	pageOK   bool              // the site has a /results page
	pageAsks int               // path lookups
	originOK bool
	sends    []map[string]any
	steps    []string // "sent:7", "skip:7", "free:7", "fail:7"
	enqueued []string
	logs     []string
	dbErr    error
}

func newMailFake(t *testing.T, rows string) *mailFake {
	t.Helper()
	f := &mailFake{t: t, rows: rows, cands: "[]", originOK: true,
		settings: `{"timezone":"UTC","default_duration_minutes":105,"mail_from_name":"Home FC office","office_email":"office@club.example"}`}
	cachedKey = []byte("0123456789abcdef0123456789abcdef")
	old := callHost
	t.Cleanup(func() { callHost = old; cachedKey = nil })
	callHost = f.call
	return f
}

func (f *mailFake) call(fn string, args, out any) error {
	raw, _ := json.Marshal(args)
	m := map[string]any{}
	_ = json.Unmarshal(raw, &m)
	sql, _ := m["sql"].(string)
	a, _ := m["args"].([]any)
	id := func() string {
		if len(a) > 0 {
			return strings.TrimSuffix(string(mustJSON(a[0])), ".0")
		}
		return ""
	}
	cell := func(v string) error {
		b, _ := json.Marshal(map[string]any{"rows": [][]json.RawMessage{{json.RawMessage(v)}}})
		return json.Unmarshal(b, out)
	}
	switch fn {
	case sdk.FnLog:
		f.logs = append(f.logs, m["message"].(string))
		return nil
	case sdk.FnSettingsGet:
		return json.Unmarshal([]byte(f.settings), out)
	case sdk.FnEntitiesGet:
		if m["path"] != nil {
			f.pageAsks++
		}
		if m["path"] != nil && !f.pageOK {
			return &sdk.HostError{Code: sdk.ErrNotFound}
		}
		if !f.originOK {
			return &sdk.HostError{Code: sdk.ErrNotFound}
		}
		return json.Unmarshal([]byte(`{"url":"https://club.example/matches/x"}`), out)
	case sdk.FnMailSend:
		f.sends = append(f.sends, m)
		if f.sendErr != nil {
			return f.sendErr(len(f.sends))
		}
		return nil
	case sdk.FnDBQuery:
		assertGuard(f.t, sql)
		switch sql {
		case sqlMailClaim:
			return cell(f.rows)
		case sqlMailCandidates:
			return cell(f.cands)
		}
	case sdk.FnDBExec:
		assertGuard(f.t, sql)
		if f.dbErr != nil {
			f.steps = append(f.steps, "err:"+sql[:20])
			return f.dbErr
		}
		switch sql {
		case sqlMailSent:
			f.steps = append(f.steps, "sent:"+id())
		case sqlMailSkip:
			f.steps = append(f.steps, "skip:"+id())
		case sqlMailFree:
			f.steps = append(f.steps, "free:"+id())
		case sqlMailFail:
			f.steps = append(f.steps, "fail:"+id())
		case sqlMailEnqueue:
			f.enqueued = append(f.enqueued, a[0].(string))
		case sqlPruneTokens, sqlPruneMail:
			f.steps = append(f.steps, "prune")
		}
	}
	return nil
}

func mustJSON(v any) []byte { b, _ := json.Marshal(v); return b }

func (f *mailFake) has(step string) bool {
	for _, s := range f.steps {
		if s == step {
			return true
		}
	}
	return false
}

func mailRows(rows ...string) string { return "[" + strings.Join(rows, ",") + "]" }

func mailRowJSON(id int, kind, extra string) string {
	return `{"id":` + itoa(id) + `,"match_id":5,"side_id":10,"kind":"` + kind + `","kickoff":"` + time.Now().Add(-time.Hour).UTC().Format(time.RFC3339) + `",` +
		`"entity_id":"e1","state":"scheduled","open":true,"side":"Home FC","manager":"Sam","email":"sam@club.example",` +
		`"opponent":"Away Town","home":"Home FC","away":"Away Town","home_score":null,"away_score":null,"score_text":null,"report_line":null` + extra + `}`
}

func itoa(n int) string { return string(mustJSON(n)) }

func TestMailSendMarksSentOnlyOnSuccess(t *testing.T) {
	f := newMailFake(t, mailRows(mailRowJSON(1, "morning", ""), mailRowJSON(2, "after", "")))
	f.sendErr = func(n int) error {
		if n == 2 {
			return &sdk.HostError{Code: sdk.ErrUnavailable}
		}
		return nil
	}
	sendDue(10, time.Minute)
	if !f.has("sent:1") || f.has("sent:2") || !f.has("fail:2") {
		t.Fatalf("steps %v", f.steps)
	}
	if len(f.sends) != 2 {
		t.Fatalf("%d mails", len(f.sends))
	}
	body := f.sends[0]["text"].(string)
	if !strings.Contains(body, "https://club.example/p/fixtures/r/5.10.") || !strings.Contains(body, "Hi Sam,") ||
		!strings.Contains(body, "expires on") || f.sends[0]["subject"] != "Result link: Home FC v Away Town" {
		t.Fatalf("morning mail: %v", f.sends[0])
	}
	if f.sends[1]["subject"] != "How did Home FC get on?" {
		t.Fatalf("after mail subject %v", f.sends[1]["subject"])
	}
}

func TestMailRateLimitedStopsAndReleases(t *testing.T) {
	f := newMailFake(t, mailRows(mailRowJSON(1, "morning", ""), mailRowJSON(2, "morning", ""), mailRowJSON(3, "after", "")))
	f.sendErr = func(int) error { return &sdk.HostError{Code: sdk.ErrRateLimited} }
	sendDue(10, time.Minute)
	if len(f.sends) != 1 {
		t.Fatalf("%d sends after a rate limit, want 1", len(f.sends))
	}
	for _, id := range []string{"1", "2", "3"} {
		if !f.has("free:" + id) {
			t.Errorf("row %s not released: %v", id, f.steps)
		}
	}
	for _, s := range f.steps {
		if strings.HasPrefix(s, "sent:") || strings.HasPrefix(s, "fail:") {
			t.Errorf("unexpected step %s", s)
		}
	}
}

func TestMailErrorCountsAttemptNeverSent(t *testing.T) {
	f := newMailFake(t, mailRows(mailRowJSON(1, "after", "")))
	f.sendErr = func(int) error { return errors.New("boom") }
	sendDue(10, time.Minute)
	if f.has("sent:1") || !f.has("fail:1") {
		t.Fatalf("steps %v", f.steps)
	}
	if !strings.Contains(sqlMailFail, "attempts + 1 >= 5") || !strings.Contains(sqlMailFail, "'failed'") {
		t.Fatal("failure statement must count attempts and give up after 5")
	}
}

func TestMailSkipsPlayedAndNoOffice(t *testing.T) {
	played := strings.Replace(mailRowJSON(1, "morning", ""), `"open":true`, `"open":false`, 1)
	postponed := strings.Replace(mailRowJSON(2, "after", ""), `"state":"scheduled"`, `"state":"postponed"`, 1)
	noMail := strings.Replace(mailRowJSON(3, "after", ""), `"email":"sam@club.example"`, `"email":null`, 1)
	f := newMailFake(t, mailRows(played, postponed, noMail, mailRowJSON(4, "received", "")))
	f.settings = `{"timezone":"UTC"}` // no office address
	sendDue(10, time.Minute)
	if len(f.sends) != 0 {
		t.Fatalf("%d mails sent", len(f.sends))
	}
	for _, id := range []string{"1", "2", "3", "4"} {
		if !f.has("skip:" + id) {
			t.Errorf("row %s not skipped: %v", id, f.steps)
		}
	}
}

func TestMailNoOriginReleases(t *testing.T) {
	noEntity := strings.Replace(mailRowJSON(2, "morning", ""), `"entity_id":"e1"`, `"entity_id":null`, 1)
	f := newMailFake(t, mailRows(mailRowJSON(1, "morning", ""), noEntity))
	f.originOK = false
	sendDue(10, time.Minute)
	if len(f.sends) != 0 || !f.has("free:1") || !f.has("free:2") {
		t.Fatalf("sends %d steps %v", len(f.sends), f.steps)
	}
}

func TestMailReceivedGoesToOfficeWithoutLink(t *testing.T) {
	row := mailRowJSON(1, "received", "")
	row = strings.Replace(row, `"home_score":null,"away_score":null`, `"home_score":3,"away_score":1`, 1)
	row = strings.Replace(row, `"report_line":null`, `"report_line":"Late winner"`, 1)
	f := newMailFake(t, mailRows(row))
	sendDue(10, time.Minute)
	if len(f.sends) != 1 || !f.has("sent:1") {
		t.Fatalf("sends %d steps %v", len(f.sends), f.steps)
	}
	m := f.sends[0]
	if to := m["to"].([]any); len(to) != 1 || to[0] != "office@club.example" {
		t.Fatalf("to %v", m["to"])
	}
	if m["subject"] != "Result in: Home FC 3-1 Away Town" || strings.Contains(m["text"].(string), "/r/") || !strings.Contains(m["text"].(string), "Late winner") {
		t.Fatalf("mail %v", m)
	}
}

func TestMailBodiesEscapeAndNeverLog(t *testing.T) {
	row := strings.Replace(mailRowJSON(1, "morning", ""), `"manager":"Sam"`, `"manager":"<b>Sam</b> & \"co\""`, 1)
	row2 := mailRowJSON(2, "after", "")
	f := newMailFake(t, mailRows(row, row2))
	f.sendErr = func(n int) error {
		if n == 2 {
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "refused sam@club.example /r/5.10"}
		}
		return nil
	}
	sendDue(10, time.Minute)
	if len(f.sends) != 2 {
		t.Fatalf("%d sends", len(f.sends))
	}
	htmlBody := f.sends[0]["html"].(string)
	if strings.Contains(htmlBody, "<b>") || !strings.Contains(htmlBody, "&lt;b&gt;Sam&lt;/b&gt; &amp; &#34;co&#34;") {
		t.Fatalf("html not escaped: %s", htmlBody)
	}
	if len(f.logs) == 0 {
		t.Fatal("the failed send should log a warning")
	}
	for _, l := range f.logs {
		for _, bad := range []string{"@", "/r/", "5.10", "sam", "token"} {
			if strings.Contains(strings.ToLower(l), bad) {
				t.Errorf("log %q contains %q", l, bad)
			}
		}
	}
}

func TestMailEnqueueOnlyDue(t *testing.T) {
	now := time.Now().UTC()
	cand := func(id int, kickoff time.Time, home, away bool) string {
		return `{"match_id":` + itoa(id) + `,"kickoff":"` + kickoff.Format(time.RFC3339) + `","home_side_id":` + itoa(id*10) +
			`,"away_side_id":` + itoa(id*10+1) + `,"home_mail":` + map[bool]string{true: "true", false: "false"}[home] +
			`,"away_mail":` + map[bool]string{true: "true", false: "false"}[away] + `}`
	}
	f := newMailFake(t, "[]")
	f.cands = mailRows(
		cand(1, now.Add(-5*time.Hour), true, true),    // after is due: both sides
		cand(2, now.Add(-5*time.Hour), false, true),   // only the away side has an address
		cand(3, now.Add(30*24*time.Hour), true, true), // nothing due yet
	)
	enqueueDue()
	if len(f.enqueued) != 1 {
		t.Fatalf("%d enqueue calls", len(f.enqueued))
	}
	var got []queueEntry
	if err := json.Unmarshal([]byte(f.enqueued[0]), &got); err != nil {
		t.Fatal(err)
	}
	want := map[[2]int64]bool{{1, 10}: true, {1, 11}: true, {2, 21}: true}
	if len(got) != len(want) {
		t.Fatalf("entries %+v", got)
	}
	for _, e := range got {
		if e.Kind != "after" || !want[[2]int64{e.MatchID, e.SideID}] {
			t.Fatalf("unexpected entry %+v", e)
		}
	}
	if strings.Contains(f.enqueued[0], "@") {
		t.Fatal("the queue holds no address")
	}
}

func TestPruneResultsFailsOpen(t *testing.T) {
	f := newMailFake(t, "[]")
	f.dbErr = &sdk.HostError{Code: sdk.ErrUnavailable, Message: "secret detail"}
	pruneResults()
	if len(f.steps) != 2 || len(f.logs) != 2 {
		t.Fatalf("steps %v logs %v", f.steps, f.logs)
	}
	for _, l := range f.logs {
		if strings.Contains(l, "secret") {
			t.Fatalf("log carries the host message: %q", l)
		}
	}
	f.dbErr, f.steps = nil, nil
	pruneResults()
	if len(f.steps) != 2 {
		t.Fatalf("steps %v", f.steps)
	}
}

func TestMailCronNeverFails(t *testing.T) {
	f := newMailFake(t, "[]")
	f.dbErr = &sdk.HostError{Code: sdk.ErrUnavailable}
	if err := mailCron(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
}

// kickedOff sets the kick-off of a queue row JSON, ago before now.
func kickedOff(row string, ago time.Duration) string {
	i := strings.Index(row, `"kickoff":"`) + len(`"kickoff":"`)
	j := i + strings.Index(row[i:], `"`)
	return row[:i] + time.Now().Add(-ago).UTC().Format(time.RFC3339) + row[j:]
}

func TestMailResendSignsFreshLinkAndSkipsExpiredScheduled(t *testing.T) {
	old := 5 * 24 * time.Hour // well past the default 2 day link
	f := newMailFake(t, mailRows(
		kickedOff(mailRowJSON(1, "resend", ""), old),
		kickedOff(mailRowJSON(2, "morning", ""), old),
		kickedOff(mailRowJSON(3, "after", ""), old)))
	sendDue(10, time.Minute)
	if len(f.sends) != 1 || !f.has("sent:1") || !f.has("skip:2") || !f.has("skip:3") {
		t.Fatalf("sends %d steps %v", len(f.sends), f.steps)
	}
	text := f.sends[0]["text"].(string)
	i := strings.Index(text, "/p/fixtures/r/")
	if i < 0 {
		t.Fatalf("no link in %q", text)
	}
	tok := strings.Fields(text[i+len("/p/fixtures/r/"):])[0]
	if _, ok := parseResultToken(cachedKey, tok, time.Now()); !ok {
		t.Fatalf("resend token %q is already dead", tok)
	}
}

func TestMailBudgetIsShort(t *testing.T) {
	if mailBudget > 4*time.Second {
		t.Fatalf("mailBudget %v leaves too little of the cron run for the host", mailBudget)
	}
}

func TestMailLinkUsesThePageOnlyWhenItExists(t *testing.T) {
	for _, pageOK := range []bool{false, true} {
		f := newMailFake(t, mailRows(kickedOff(mailRowJSON(1, "resend", ""), time.Hour), kickedOff(mailRowJSON(2, "resend", ""), time.Hour)))
		f.pageOK = pageOK
		sendDue(10, time.Minute)
		if len(f.sends) != 2 {
			t.Fatalf("pageOK=%v: %d mails", pageOK, len(f.sends))
		}
		if f.pageAsks != 1 {
			t.Errorf("pageOK=%v: %d page lookups, want 1", pageOK, f.pageAsks)
		}
		for _, s := range f.sends {
			text := s["text"].(string)
			if got := strings.Contains(text, "https://club.example/results?t="); got != pageOK {
				t.Errorf("pageOK=%v: link in %q", pageOK, text)
			}
			if got := strings.Contains(text, "/p/fixtures/r/"); got == pageOK {
				t.Errorf("pageOK=%v: link in %q", pageOK, text)
			}
		}
	}
}

func TestCronSyncLeft(t *testing.T) {
	for _, tc := range []struct{ elapsed, want time.Duration }{
		{0, cronSyncBudget},
		{4 * time.Second, cronSyncBudget},
		{7 * time.Second, cronTotalBudget - 7*time.Second},
		{cronTotalBudget, 0},
		{9 * time.Second, -500 * time.Millisecond},
	} {
		if got := cronSyncLeft(tc.elapsed); got != tc.want {
			t.Errorf("elapsed %v: %v, want %v", tc.elapsed, got, tc.want)
		}
	}
	if cronTotalBudget >= 10*time.Second {
		t.Fatal("cron budget must stay under the 10 s hook timeout")
	}
}

func TestMailCronSkipsSyncWhenBudgetIsSpent(t *testing.T) {
	for _, tc := range []struct {
		ago    time.Duration
		claims int
	}{{0, 1}, {9 * time.Second, 0}} {
		newMailFake(t, "[]")
		claims := 0
		inner := callHost
		callHost = func(fn string, args, out any) error {
			if m, ok := args.(map[string]any); ok && fn == sdk.FnDBQuery && m["sql"] == sqlClaim {
				claims++
			}
			return inner(fn, args, out)
		}
		if err := mailCronFrom(time.Now().Add(-tc.ago)); err != nil {
			t.Fatal(err)
		}
		if claims != tc.claims {
			t.Fatalf("started %v ago: %d claims, want %d", tc.ago, claims, tc.claims)
		}
	}
}

func TestMailCronClaimsSyncRowsOnce(t *testing.T) {
	f := newMailFake(t, "[]")
	claims := 0
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if m, ok := args.(map[string]any); ok && fn == sdk.FnDBQuery && m["sql"] == sqlClaim {
			claims++
		}
		return inner(fn, args, out)
	}
	if err := mailCron(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if claims != 1 || len(f.sends) != 0 {
		t.Fatalf("claims %d sends %d", claims, len(f.sends))
	}
}
