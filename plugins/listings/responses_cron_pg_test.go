package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// cronEnv is a fake host with one entry, one submitter holding its claim, a
// forms.submissions list and a counting forms.file_link.
type cronEnv struct {
	*pgEnvT
	mail   *alertMail
	poster int64
	zone   string
	mints  int
	logs   []string
}

func newCronEnv(t *testing.T) *cronEnv {
	e := openPG(t)
	e.settings = `{"owner_email":"owner@example.com"}`
	e.entities = func(fn string, args map[string]any) (any, error) {
		return map[string]any{"id": "e1", "schema_slug": "listing", "name": "4 Orchard Row", "status": "published", "url": "https://site.example/entries/orchard-row", "attributes": map[string]any{}}, nil
	}
	c := &cronEnv{pgEnvT: e, zone: "UTC"}
	c.mail = recordMail(t)
	inner := callHost
	t.Cleanup(func() { callHost = inner })
	callHost = func(fn string, args, out any) error {
		switch fn {
		case sdk.FnFormsFileLink:
			c.mints++
			*(out.(*sdk.FormsFileLink)) = sdk.FormsFileLink{URL: "/-/ff/tok" + strconv.Itoa(c.mints), ExpiresAt: "2027-01-08T12:00:00Z"}
			return nil
		case sdk.FnSiteInfo:
			*(out.(*sdk.SiteInfo)) = sdk.SiteInfo{TimeZone: c.zone}
			return nil
		case sdk.FnFormsSubmissions:
			a := args.(map[string]any)
			items := []map[string]any{}
			ids := []string{}
			for i := 1; i <= 30; i++ {
				ids = append(ids, "s"+strconv.Itoa(i))
				for _, m := range []string{"m0-", "m1-", "m2-"} {
					ids = append(ids, m+"s"+strconv.Itoa(i))
				}
			}
			for _, id := range ids {
				items = append(items, map[string]any{"id": id, "status": "new", "created_at": "2027-01-01T11:00:00Z", "data": map[string]any{
					"name": "Pat Applicant", "email": "pat@example.org", "message": "SECRET-TEXT",
					"cv": map[string]any{"id": "f" + id, "name": "SECRET-NAME.pdf", "size": 1000.0, "type": "application/pdf"},
				}})
			}
			if a["offset"].(int) > 0 {
				items = nil
			}
			b, _ := json.Marshal(map[string]any{"items": items, "total": len(ids)})
			return json.Unmarshal(b, out)
		case sdk.FnLog:
			if a, ok := args.(map[string]any); ok {
				c.logs = append(c.logs, a["message"].(string))
			}
		}
		return inner(fn, args, out)
	}
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug) VALUES ('e1', 'listing')`)
	c.poster = pgContributor(t, e, "poster@example.com")
	seed(t, e, `INSERT INTO lst_claims (entity_id, contributor_id, method, status, slot) VALUES ('e1', $1, 'submission', 'approved', 1)`, c.poster)
	return c
}

// response adds a pending response received the given interval before the
// fixed clock (the database clock is the real one, so received_at is explicit).
func (c *cronEnv) response(t *testing.T, id, ago string) {
	t.Helper()
	seed(t, c.pgEnvT, `INSERT INTO lst_enquiries (submission_id, form_slug, entity_id, kind, routed) VALUES ($1, 'apply', 'e1', '', 'submitter')`, id)
	seed(t, c.pgEnvT, `INSERT INTO lst_responses (enquiry_id, entity_id, contributor_id, file_field, received_at)
SELECT id, 'e1', $1, 'cv', $2::timestamptz - $3::interval FROM lst_enquiries WHERE submission_id = $4`, c.poster, stamp(now()), ago, id)
}

func (c *cronEnv) pending(t *testing.T) int64 {
	return count(t, c.pgEnvT, `SELECT count(*) FROM lst_responses WHERE notified_at IS NULL`)
}

func TestPGResponsesCronDailyDigestOncePerDay(t *testing.T) {
	c := newCronEnv(t)
	seed(t, c.pgEnvT, `INSERT INTO lst_digest_prefs (contributor_id, mode, hour) VALUES ($1, 'daily', 8)`, c.poster)
	c.response(t, "s1", "2 hours")
	c.response(t, "s2", "1 hour")
	for run := 0; run < 2; run++ {
		if err := onResponsesCron(sdk.CronEvent{}); err != nil {
			t.Fatal(err)
		}
		if len(c.mail.sent) != 1 {
			t.Fatalf("run %d: mails = %d, want 1", run, len(c.mail.sent))
		}
	}
	m := c.mail.sent[0]
	if m.To != "poster@example.com" || m.Subject != "2 new responses" || strings.Count(m.Text, "/-/ff/tok") != 2 {
		t.Errorf("digest = to %q subject %q text %q", m.To, m.Subject, m.Text)
	}
	if c.pending(t) != 0 || c.mints != 2 {
		t.Errorf("pending = %d, mints = %d", c.pending(t), c.mints)
	}
	if n := count(t, c.pgEnvT, `SELECT count(*) FROM lst_digest_prefs WHERE last_sent_at IS NOT NULL`); n != 1 {
		t.Errorf("last_sent_at rows = %d", n)
	}
	// a new response the same day waits for tomorrow
	c.response(t, "s3", "5 minutes")
	if err := onResponsesCron(sdk.CronEvent{}); err != nil || len(c.mail.sent) != 1 {
		t.Errorf("second digest the same day: mails = %d, err %v", len(c.mail.sent), err)
	}
}

func TestPGResponsesCronBeforeTheHour(t *testing.T) {
	c := newCronEnv(t)
	seed(t, c.pgEnvT, `INSERT INTO lst_digest_prefs (contributor_id, mode, hour) VALUES ($1, 'daily', 14)`, c.poster)
	c.response(t, "s1", "2 hours")
	if err := onResponsesCron(sdk.CronEvent{}); err != nil || len(c.mail.sent) != 0 {
		t.Errorf("before the hour: mails = %d, err %v", len(c.mail.sent), err)
	}
	// 12:00 UTC is 07:00 in New York: before the default hour of 08:00
	c.zone = "America/New_York"
	seed(t, c.pgEnvT, `UPDATE lst_digest_prefs SET hour = 8`)
	if err := onResponsesCron(sdk.CronEvent{}); err != nil || len(c.mail.sent) != 0 {
		t.Errorf("before the hour in site time: mails = %d, err %v", len(c.mail.sent), err)
	}
	c.zone = "UTC"
	if err := onResponsesCron(sdk.CronEvent{}); err != nil || len(c.mail.sent) != 1 {
		t.Errorf("from the hour: mails = %d, err %v", len(c.mail.sent), err)
	}
}

func TestPGResponsesCronInstantFlushesOnlyOldRows(t *testing.T) {
	c := newCronEnv(t)
	c.response(t, "s1", "20 minutes")
	c.response(t, "s2", "5 minutes")
	if err := onResponsesCron(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	// the oldest is over 15 minutes: the digest takes every pending row up to the cap
	if len(c.mail.sent) != 1 || c.pending(t) != 0 {
		t.Errorf("mails = %d, pending = %d", len(c.mail.sent), c.pending(t))
	}
	c.response(t, "s3", "5 minutes")
	if err := onResponsesCron(sdk.CronEvent{}); err != nil || len(c.mail.sent) != 1 || c.pending(t) != 1 {
		t.Errorf("young row: mails = %d, pending = %d, err %v", len(c.mail.sent), c.pending(t), err)
	}
}

func TestPGResponsesCronRateLimitedStaysPending(t *testing.T) {
	c := newCronEnv(t)
	c.response(t, "s1", "1 hour")
	c.mail.sendErr = func(int) error { return &sdk.HostError{Code: sdk.ErrRateLimited} }
	if err := onResponsesCron(sdk.CronEvent{}); err != nil || c.pending(t) != 1 {
		t.Fatalf("pending = %d, err %v", c.pending(t), err)
	}
	if n := count(t, c.pgEnvT, `SELECT count(*) FROM lst_responses WHERE notify_mail = 'rate_limited'`); n != 1 {
		t.Errorf("rate_limited rows = %d", n)
	}
	c.mail.sendErr = nil
	if err := onResponsesCron(sdk.CronEvent{}); err != nil || c.pending(t) != 0 || len(c.mail.sent) != 2 {
		t.Errorf("retry: pending = %d, mails = %d, err %v", c.pending(t), len(c.mail.sent), err)
	}
}

func TestPGResponsesCronMintBudgetFallsBackToDashboardLine(t *testing.T) {
	c := newCronEnv(t)
	// three submitters with 20 responses each need 60 links: the run mints 50
	for n, email := range []string{"a@example.com", "b@example.com", "c@example.com"} {
		id := pgContributor(t, c.pgEnvT, email)
		entity := "m" + strconv.Itoa(n)
		seed(t, c.pgEnvT, `INSERT INTO lst_entries (entity_id, schema_slug) VALUES ($1, 'listing')`, entity)
		seed(t, c.pgEnvT, `INSERT INTO lst_claims (entity_id, contributor_id, method, status, slot) VALUES ($1, $2, 'submission', 'approved', 1)`, entity, id)
		for i := 1; i <= 20; i++ {
			name := "s" + strconv.Itoa(i)
			sub := entity + "-" + name
			seed(t, c.pgEnvT, `INSERT INTO lst_enquiries (submission_id, form_slug, entity_id, kind, routed) VALUES ($1, 'apply', $2, '', 'submitter')`, sub, entity)
			seed(t, c.pgEnvT, `INSERT INTO lst_responses (enquiry_id, entity_id, contributor_id, file_field, received_at)
SELECT id, $1, $2, 'cv', $3::timestamptz - interval '1 hour' FROM lst_enquiries WHERE submission_id = $4`, entity, id, stamp(now()), sub)
		}
	}
	if err := onResponsesCron(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if c.mints != digestMintsPerRun || len(c.mail.sent) != 3 {
		t.Fatalf("mints = %d, mails = %d, want %d and 3", c.mints, len(c.mail.sent), digestMintsPerRun)
	}
	if !strings.Contains(c.mail.sent[2].Text, dashboardLine) || strings.Contains(c.mail.sent[0].Text, dashboardLine) {
		t.Error("only the mail cut by the budget carries the dashboard line")
	}
}

func TestPGResponsesCronRevokedClaimIsNotMailed(t *testing.T) {
	c := newCronEnv(t)
	c.response(t, "s1", "1 hour")
	seed(t, c.pgEnvT, `UPDATE lst_claims SET status = 'revoked', slot = NULL`)
	if err := onResponsesCron(sdk.CronEvent{}); err != nil || len(c.mail.sent) != 0 || c.pending(t) != 1 {
		t.Errorf("mails = %d, pending = %d, err %v", len(c.mail.sent), c.pending(t), err)
	}
}

func TestPGResponsesCronLogsCarryNoApplicantText(t *testing.T) {
	c := newCronEnv(t)
	c.response(t, "s1", "1 hour")
	c.mail.sendErr = func(int) error {
		return &sdk.HostError{Code: sdk.ErrInternal, Message: "Pat Applicant pat@example.org"}
	}
	if err := onResponsesCron(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if len(c.logs) == 0 {
		t.Fatal("no log line")
	}
	for _, l := range c.logs {
		for _, bad := range []string{"Pat", "pat@", "SECRET", "poster@", "cv"} {
			if strings.Contains(l, bad) {
				t.Errorf("log %q contains %q", l, bad)
			}
		}
	}
	for _, tbl := range []string{"lst_responses", "lst_enquiries"} {
		if n := count(t, c.pgEnvT, `SELECT count(*) FROM `+tbl+` x WHERE x::text LIKE '%SECRET%' OR x::text LIKE '%pat@%'`); n != 0 {
			t.Errorf("%s holds applicant text", tbl)
		}
	}
}
