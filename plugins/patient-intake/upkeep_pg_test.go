package main

import (
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// seedDraft inserts a person, a response with one saved step and one link,
// and returns the response id.
func seedDraft(t *testing.T, e *pgEnvT, status, draftUntil string, token string) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO pti_people (name) VALUES ($1)`, "Person "+token)
	seed(t, e, `INSERT INTO pti_responses (person, form, form_version, kind, status, source, draft_until)
 SELECT p.id, f.id, 1, 'full', $2, 'site', $3::timestamptz FROM pti_people p, pti_forms f WHERE p.name = $1`, "Person "+token, status, draftUntil)
	id := count(t, e, `SELECT r.id FROM pti_responses r JOIN pti_people p ON p.id = r.person WHERE p.name = $1`, "Person "+token)
	seed(t, e, `INSERT INTO pti_response_steps (response, step, sealed) VALUES ($1, 1, 'sealed')`, id)
	seed(t, e, `INSERT INTO pti_links (token_hash, response, kind, expires_at) VALUES ($1, $2, 'site', now() + interval '1 day')`, tokenHash(token), id)
	return id
}

func TestPGUpkeepPurgesDraftsAndPeople(t *testing.T) {
	e := openPG(t)
	seedLiveForm(t, e, "new-visit", true)
	old := seedDraft(t, e, "started", "2000-01-01T00:00:00Z", "old")
	fresh := seedDraft(t, e, "started", "2999-01-01T00:00:00Z", "fresh")
	done := seedDraft(t, e, "done", "2000-01-01T00:00:00Z", "done")
	seed(t, e, `INSERT INTO pti_people (name) VALUES ('Orphan')`)

	runUpkeep()

	if n := count(t, e, `SELECT count(*) FROM pti_responses WHERE id = $1`, old); n != 0 {
		t.Error("the lapsed draft is still there")
	}
	for _, tbl := range []string{"pti_response_steps WHERE response", "pti_links WHERE response"} {
		if n := count(t, e, `SELECT count(*) FROM `+tbl+` = $1`, old); n != 0 {
			t.Errorf("%s of the lapsed draft left: %d", tbl, n)
		}
		for _, id := range []int64{fresh, done} {
			if n := count(t, e, `SELECT count(*) FROM `+tbl+` = $1`, id); n != 1 {
				t.Errorf("%s of response %d = %d, want 1", tbl, id, n)
			}
		}
	}
	if n := count(t, e, `SELECT count(*) FROM pti_responses WHERE id IN ($1, $2)`, fresh, done); n != 2 {
		t.Errorf("a fresh draft or a done response was deleted")
	}
	if n := count(t, e, `SELECT count(*) FROM pti_people WHERE name = 'Orphan' OR name = 'Person old'`); n != 0 {
		t.Error("a person without a response is still there")
	}
	if n := count(t, e, `SELECT count(*) FROM pti_people WHERE name IN ('Person fresh', 'Person done')`); n != 2 {
		t.Error("a person with a response was deleted")
	}
}

func TestPGUpkeepPurgesExpiredLinks(t *testing.T) {
	e := openPG(t)
	seedLiveForm(t, e, "new-visit", true)
	id := seedDraft(t, e, "done", "2000-01-01T00:00:00Z", "done")
	seed(t, e, `UPDATE pti_links SET expires_at = '2000-01-01T00:00:00Z'`)
	runUpkeep()
	if n := count(t, e, `SELECT count(*) FROM pti_links`); n != 0 {
		t.Error("an expired link is still there")
	}
	if n := count(t, e, `SELECT count(*) FROM pti_responses WHERE id = $1`, id); n != 1 {
		t.Error("the done response went with its link")
	}
}

func TestPGUpkeepSendsMailOnceAndPrivately(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO pti_mail_queue (kind, "to", subject, body) VALUES ('receipt', 'jane@example.com', 'Subject', 'Body')`)
	runUpkeep()
	runUpkeep()
	if len(e.mails) != 1 {
		t.Fatalf("%d mails sent, want 1", len(e.mails))
	}
	m := e.mails[0]
	if !m.Private || len(m.To) != 1 || m.To[0] != "jane@example.com" || m.Subject != "Subject" || m.Text != "Body" {
		t.Errorf("mail = %+v", m)
	}
	if n := count(t, e, `SELECT count(*) FROM pti_mail_queue`); n != 0 {
		t.Errorf("%d rows left after the send", n)
	}
}

func TestPGUpkeepKeepsAFailedMail(t *testing.T) {
	e := openPG(t)
	e.mailErr = &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "jane@example.com refused"}
	seed(t, e, `INSERT INTO pti_mail_queue (kind, "to", subject, body) VALUES ('receipt', 'jane@example.com', 'Subject', 'Body')`)
	runUpkeep()
	if n := count(t, e, `SELECT count(*) FROM pti_mail_queue WHERE attempts = 1 AND next_at > now()`); n != 1 {
		t.Error("the failed mail must stay with one attempt and a later due time")
	}
	runUpkeep() // not due yet: no second attempt
	if n := count(t, e, `SELECT count(*) FROM pti_mail_queue WHERE attempts = 1`); n != 1 {
		t.Error("a mail that is not due was tried again")
	}
	// Once due, a good send removes it.
	e.mailErr = nil
	seed(t, e, `UPDATE pti_mail_queue SET next_at = now() - interval '1 minute'`)
	runUpkeep()
	if n := count(t, e, `SELECT count(*) FROM pti_mail_queue`); n != 0 || len(e.mails) != 1 {
		t.Errorf("rows %d, mails %d after the retry", n, len(e.mails))
	}
}

func TestPGUpkeepDropsOldMail(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO pti_mail_queue (kind, "to", subject, body, created_at, next_at) VALUES ('receipt', 'a@example.com', 'S', 'B', $1::timestamptz, '2999-01-01')`,
		time.Now().Add(-4*24*time.Hour).Format(time.RFC3339))
	seed(t, e, `INSERT INTO pti_mail_queue (kind, "to", subject, body, next_at) VALUES ('receipt', 'b@example.com', 'S', 'B', '2999-01-01')`)
	runUpkeep()
	if n := count(t, e, `SELECT count(*) FROM pti_mail_queue WHERE "to" = 'b@example.com'`); n != 1 {
		t.Error("recent mail deleted")
	}
	if n := count(t, e, `SELECT count(*) FROM pti_mail_queue WHERE "to" = 'a@example.com'`); n != 0 {
		t.Error("mail over 3 days old kept")
	}
}

func TestPGUpkeepDropsOldPreviousKey(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO pti_meta (key, value, rotated_at) VALUES ('link-key', 'c', now() - interval '25 hours'), ('link-key-prev', 'p', now() - interval '25 hours')`)
	runUpkeep()
	if n := count(t, e, `SELECT count(*) FROM pti_meta WHERE key = 'link-key-prev'`); n != 0 {
		t.Error("the previous key older than 24 hours is still there")
	}
	if n := count(t, e, `SELECT count(*) FROM pti_meta WHERE key = 'link-key'`); n != 1 {
		t.Error("the current key was deleted")
	}
	seed(t, e, `INSERT INTO pti_meta (key, value, rotated_at) VALUES ('link-key-prev', 'p', now() - interval '1 hour')`)
	runUpkeep()
	if n := count(t, e, `SELECT count(*) FROM pti_meta WHERE key = 'link-key-prev'`); n != 1 {
		t.Error("a previous key from 1 hour ago was deleted")
	}
}
