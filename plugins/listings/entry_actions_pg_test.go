package main

import (
	"net/url"
	"testing"
	"time"
)

// entryEnv seeds one managed entry of contributor a and returns the signed form pieces.
type entryEnv struct {
	e   *pgEnvT
	key []byte
}

func newEntryEnv(t *testing.T) entryEnv {
	e, _, _, key := pgSigninHost(t)
	return entryEnv{e: e, key: key}
}

func (n entryEnv) manage(t *testing.T, cid int64, status, endsAt string) {
	t.Helper()
	seed(t, n.e, `INSERT INTO lst_entries (entity_id, schema_slug, status) VALUES ($1, 'listing', $2)`, postEntity, status)
	seed(t, n.e, `INSERT INTO lst_claims (entity_id, contributor_id, method, status, slot) VALUES ($1, $2, 'submission', 'approved', 1)`, postEntity, cid)
	seed(t, n.e, `INSERT INTO lst_entry_expiry (entity_id, ends_at, pending_id, days, reopen) VALUES ($1, $2::date, 1, 30, 'open')`, postEntity, endsAt)
}

func (n entryEnv) act(t *testing.T, sid, id, action string) string {
	t.Helper()
	v := url.Values{"b": {signBack(n.key, back{P: "/employers"})}, "c": {csrfFor(n.key, tokenHash(sid))}}
	r := serveSessionPost(contributorFormReq("/c/entry/"+id+"/"+action, v, map[string]string{"sid": sid}), entryAction(id, action))
	_, view := viewOf(t, n.key, location(t, r))
	return view.M
}

func (n entryEnv) queued(t *testing.T) (action, status, through string, rows int64) {
	t.Helper()
	rows = count(t, n.e, `SELECT count(*) FROM lst_pending WHERE entity_id = $1`, postEntity)
	if rows == 0 {
		return
	}
	var r struct{ Action, Status, Through string }
	if err := dbJSON(`SELECT jsonb_build_object('action', action, 'status', attrs->>'status', 'through', coalesce(attrs->>'valid_through', ''))
FROM lst_pending WHERE entity_id = $1 AND state = 'queued'`, &r, postEntity); err != nil {
		t.Fatal(err)
	}
	return r.Action, r.Status, r.Through, rows
}

func TestPGEntryClose(t *testing.T) {
	n := newEntryEnv(t)
	a, sid := pgClaimer(t, n.e, "a@example.com")
	n.manage(t, a, "open", "2030-01-01")
	if m := n.act(t, sid, postEntity, "close"); m != "entry_closing" {
		t.Fatalf("close answered %q", m)
	}
	if act, st, through, rows := n.queued(t); act != "close" || st != "closed" || through != "" || rows != 1 {
		t.Errorf("queued = %s/%s/%s rows %d", act, st, through, rows)
	}
	if m := n.act(t, sid, postEntity, "close"); m != "busy" {
		t.Errorf("second close answered %q", m)
	}
}

func TestPGEntryCloseNoChange(t *testing.T) {
	for _, st := range []string{"filled", "closed"} {
		n := newEntryEnv(t)
		a, sid := pgClaimer(t, n.e, "a@example.com")
		n.manage(t, a, st, "2030-01-01")
		if m := n.act(t, sid, postEntity, "close"); m != "no_change" {
			t.Errorf("close of %s answered %q", st, m)
		}
		if _, _, _, rows := n.queued(t); rows != 0 {
			t.Errorf("close of %s queued a row", st)
		}
	}
}

func TestPGEntryRenew(t *testing.T) {
	today := time.Now().UTC()
	for _, c := range []struct {
		name, status, ends, want string
	}{
		{"live extends from the end date", "open", "2999-01-01", "2999-01-31"},
		{"closed and past restarts today", "closed", "2020-01-01", today.AddDate(0, 0, 30).Format("2006-01-02")},
	} {
		t.Run(c.name, func(t *testing.T) {
			n := newEntryEnv(t)
			a, sid := pgClaimer(t, n.e, "a@example.com")
			n.manage(t, a, c.status, c.ends)
			if m := n.act(t, sid, postEntity, "renew"); m != "entry_renewing" {
				t.Fatalf("renew answered %q", m)
			}
			if act, st, through, _ := n.queued(t); act != "renew" || st != "open" || through != c.want {
				t.Errorf("queued = %s/%s/%s, want renew/open/%s", act, st, through, c.want)
			}
		})
	}
}

func TestPGEntryNotYours(t *testing.T) {
	n := newEntryEnv(t)
	a, _ := pgClaimer(t, n.e, "a@example.com")
	_, sidB := pgClaimer(t, n.e, "b@example.com")
	n.manage(t, a, "open", "2030-01-01")
	for _, action := range []string{"close", "renew", "other"} {
		if m := n.act(t, sidB, postEntity, action); m != "gone" {
			t.Errorf("%s by another contributor answered %q", action, m)
		}
	}
	if m := n.act(t, sidB, "not-an-id", "close"); m != "gone" {
		t.Errorf("bad id answered %q", m)
	}
	if _, _, _, rows := n.queued(t); rows != 0 {
		t.Errorf("rows = %d, want 0", rows)
	}
}

func TestPGEntryRevokedClaim(t *testing.T) {
	n := newEntryEnv(t)
	a, sid := pgClaimer(t, n.e, "a@example.com")
	n.manage(t, a, "open", "2030-01-01")
	seed(t, n.e, `UPDATE lst_claims SET status = 'revoked', slot = NULL WHERE entity_id = $1`, postEntity)
	if m := n.act(t, sid, postEntity, "close"); m != "gone" {
		t.Errorf("revoked claim answered %q", m)
	}
	if _, _, _, rows := n.queued(t); rows != 0 {
		t.Errorf("rows = %d, want 0", rows)
	}
}

func TestPGEntryFeature(t *testing.T) {
	n := newEntryEnv(t)
	a, sid := pgClaimer(t, n.e, "a@example.com")
	n.manage(t, a, "open", "2030-01-01")
	if m := n.act(t, sid, postEntity, "feature"); m != "no_feature_credit" {
		t.Fatalf("feature without a credit answered %q", m)
	}
	if rows := count(t, n.e, "SELECT count(*) FROM lst_credits"); rows != 0 {
		t.Fatalf("%d ledger rows without a credit", rows)
	}
	seed(t, n.e, `INSERT INTO lst_credit_plans (title, price_minor, currency, credits, days, featured_days, created_at, updated_at) VALUES ('Boost', 500, 'GBP', 0, 30, 7, now(), now())`)
	id := ledgerPurchase(t, n.e, a, 1, "cs_feat", 0)
	seed(t, n.e, "UPDATE lst_credits SET kind = 'feature', featured_days = 7 WHERE id = $1", id)
	if got, err := ledgerGrant(id, "cs_feat", "pi_1", 500, now()); err != nil || got == nil {
		t.Fatalf("grant = %v, %v", got, err)
	}
	if m := n.act(t, sid, postEntity, "feature"); m != "entry_featuring" {
		t.Fatalf("feature answered %q", m)
	}
	if rows := count(t, n.e, "SELECT count(*) FROM lst_credits WHERE reason = 'feature' AND delta = -1 AND kind = 'feature' AND featured_days = 7 AND entity_id = $1", postEntity); rows != 1 {
		t.Errorf("feature spends = %d, want 1", rows)
	}
	if _, _, _, rows := n.queued(t); rows != 0 {
		t.Error("the action queued an update itself")
	}
	if m := n.act(t, sid, postEntity, "feature"); m != "no_feature_credit" {
		t.Errorf("second feature answered %q", m)
	}
}

func TestPGEntryFeatureNotYoursOrNotLive(t *testing.T) {
	n := newEntryEnv(t)
	a, sidA := pgClaimer(t, n.e, "a@example.com")
	_, sidB := pgClaimer(t, n.e, "b@example.com")
	n.manage(t, a, "closed", "2030-01-01")
	for name, sid := range map[string]string{"closed entry": sidA, "another contributor": sidB} {
		if m := n.act(t, sid, postEntity, "feature"); m != "gone" {
			t.Errorf("%s answered %q", name, m)
		}
	}
	if rows := count(t, n.e, "SELECT count(*) FROM lst_credits"); rows != 0 {
		t.Errorf("%d ledger rows after a refused feature", rows)
	}
}
