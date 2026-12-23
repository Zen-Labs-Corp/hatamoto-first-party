package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPGEraseLeavesNothing(t *testing.T) {
	e := openPG(t)
	base := time.Date(2027, 1, 14, 9, 30, 0, 0, time.UTC)
	fixedClock(t, base)
	resp1, person := seedSubmitted(t, e, "Ann Reader", nil)
	seed(t, e, `INSERT INTO pti_responses (person, form, form_version, kind, status, source, submitted_at, keep_until)
 SELECT person, form, form_version, 'full', 'done', 'sent', '2027-01-12T08:00:00Z', '2035-01-01T00:00:00Z' FROM pti_responses WHERE id = $1`, resp1)
	resp2 := count(t, e, `SELECT max(id) FROM pti_responses WHERE person = $1`, person)
	seed(t, e, `INSERT INTO pti_response_steps (response, step, sealed) VALUES ($1, 1, 'sealed')`, resp2)
	seed(t, e, `INSERT INTO pti_links (token_hash, response, kind, expires_at) VALUES ($1, $2, 'sent', now() + interval '1 day')`, tokenHash("second"), resp2)
	seed(t, e, `INSERT INTO pti_consents (response, person, text_key, version, typed_name, signer) VALUES ($1, $2, 'news', 1, 'Sam', 'self')`, resp2, person)
	seed(t, e, `INSERT INTO pti_mail_queue (kind, "to", subject, body) VALUES ('receipt', 'ann.reader@example.test', 'S', 'B'), ('staff_notice', 'ann.reader@example.test', 'S', 'B')`)
	seed(t, e, `INSERT INTO pti_access_log (user_id, response_id, action, at) VALUES ('u-owner', $1, 'open', '2027-01-13T00:00:00Z')`, resp1)
	otherResp, otherPerson := seedSubmitted(t, e, "Bo Other", nil)

	snapshot := func() string {
		return fmt.Sprint(count(t, e, `SELECT count(*) FROM pti_people`), count(t, e, `SELECT count(*) FROM pti_responses`), count(t, e, `SELECT count(*) FROM pti_response_steps`),
			count(t, e, `SELECT count(*) FROM pti_consents`), count(t, e, `SELECT count(*) FROM pti_links`), count(t, e, `SELECT count(*) FROM pti_mail_queue`),
			count(t, e, `SELECT count(*) FROM pti_access_log`))
	}
	before := snapshot()
	path := "/admin/people/{id}/erase"
	if code, _ := adminSend(t, http.MethodPost, path, fmt.Sprint(person), asOwner, `{}`); code != http.StatusBadRequest {
		t.Fatalf("erase without the tick = %d, want 400", code)
	}
	if snapshot() != before {
		t.Fatal("an erase without the tick deleted something")
	}

	code, body := adminSend(t, http.MethodPost, path, fmt.Sprint(person), asOwner, `{"duty_checked":true}`)
	if code != http.StatusOK || body["ok"] != true {
		t.Fatalf("erase = %d %v", code, body)
	}
	for _, q := range []string{
		`SELECT count(*) FROM pti_response_steps WHERE response IN ($1, $2)`,
		`SELECT count(*) FROM pti_responses WHERE person = $3`,
		`SELECT count(*) FROM pti_consents WHERE response IN ($1, $2) OR person = $3`,
		`SELECT count(*) FROM pti_links WHERE response IN ($1, $2)`,
		`SELECT count(*) FROM pti_people WHERE id = $3`,
		`SELECT count(*) FROM pti_mail_queue WHERE "to" = 'ann.reader@example.test' AND kind IN ('receipt', 'form_link')`,
	} {
		if n := countThree(t, e, q, resp1, resp2, person); n != 0 {
			t.Errorf("%d rows left for %q", n, q)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM pti_mail_queue WHERE kind = 'staff_notice'`); n != 1 {
		t.Error("a kind of mail that is not about the person's form was deleted")
	}
	if n := count(t, e, `SELECT count(*) FROM pti_access_log WHERE action = 'open' AND response_id = $1`, resp1); n != 1 {
		t.Error("the earlier open row was deleted")
	}
	if n := count(t, e, `SELECT count(*) FROM pti_access_log WHERE action = 'erase' AND person_id = $1 AND response_id IS NULL AND user_id = 'u-owner'`, person); n != 1 {
		t.Errorf("%d erase rows, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_responses WHERE id = $1`, otherResp) + count(t, e, `SELECT count(*) FROM pti_people WHERE id = $1`, otherPerson) +
		count(t, e, `SELECT count(*) FROM pti_response_steps WHERE response = $1`, otherResp); n != 4 {
		t.Error("the other person's rows changed")
	}
	logs := snapshot()
	if code, _ := adminSend(t, http.MethodPost, path, fmt.Sprint(person), asOwner, `{"duty_checked":true}`); code != http.StatusNotFound {
		t.Errorf("second erase = %d, want 404", code)
	}
	if snapshot() != logs {
		t.Error("the second erase changed rows (an extra log row?)")
	}
	for _, l := range e.logs {
		if strings.Contains(l, "Ann") || strings.Contains(l, "example.test") {
			t.Errorf("log line holds a name or email: %q", l)
		}
	}
}

// countThree runs a count with the three ids as $1, $2 and $3, for queries
// that use only some of them.
func countThree(t *testing.T, e *pgEnvT, q string, a, b, c int64) int64 {
	t.Helper()
	return count(t, e, strings.NewReplacer(`$1`, fmt.Sprint(a), `$2`, fmt.Sprint(b), `$3`, fmt.Sprint(c)).Replace(q))
}

// Queued mail is matched by address. Two people who share one (a guardian with
// two children) must not lose or leak each other's mail.
func TestPGSharedEmailMailIsNeitherErasedNorExported(t *testing.T) {
	e := openPG(t)
	fixedClock(t, time.Date(2027, 1, 14, 9, 30, 0, 0, time.UTC))
	_, ann := seedSubmitted(t, e, "Ann Reader", nil)
	_, bo := seedSubmitted(t, e, "Bo Other", nil)
	seed(t, e, `UPDATE pti_people SET email = 'family@example.test' WHERE id IN ($1, $2)`, ann, bo)
	seed(t, e, `INSERT INTO pti_mail_queue (kind, "to", subject, body) VALUES ('form_link', 'family@example.test', 'Bo form', 'https://x.test/?t=LIVE')`)

	code, body := adminSend(t, http.MethodGet, "/admin/people/{id}/export", fmt.Sprint(ann), asOwner, "")
	if code != http.StatusOK {
		t.Fatalf("export = %d", code)
	}
	if mail := body["export"].(map[string]any)["mail"].([]any); len(mail) != 0 {
		t.Errorf("export lists mail that may be another person's: %v", mail)
	}
	if code, _ := adminSend(t, http.MethodPost, "/admin/people/{id}/erase", fmt.Sprint(ann), asOwner, `{"duty_checked":true}`); code != http.StatusOK {
		t.Fatalf("erase = %d", code)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_mail_queue WHERE "to" = 'family@example.test'`); n != 1 {
		t.Errorf("%d mails left, want the shared-address one kept", n)
	}
}
