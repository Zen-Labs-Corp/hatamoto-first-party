package main

import (
	"net/url"
	"strconv"
	"testing"
)

// ledgerOffer seeds an active plan that grants entry credits, which makes
// credits required for posting and renewing.
func ledgerOffer(t *testing.T, e *pgEnvT) {
	t.Helper()
	seed(t, e, `INSERT INTO lst_credit_plans (title, price_minor, currency, credits, days, featured_days, created_at, updated_at)
 VALUES ('Pack', 1000, 'GBP', 5, 45, 0, now(), now())`)
}

// ledgerGive grants cid one entry credit of a plan of the given days.
func ledgerGive(t *testing.T, e *pgEnvT, cid int64, days int, session string) {
	t.Helper()
	id := ledgerPurchase(t, e, cid, 1, session, 0)
	seed(t, e, "UPDATE lst_credits SET days = $2 WHERE id = $1", id, days)
	if got, err := ledgerGrant(id, session, "pi_1", 1000, now()); err != nil || got == nil {
		t.Fatalf("grant = %v, %v", got, err)
	}
}

func spendRows(t *testing.T, e *pgEnvT, where string) int64 {
	t.Helper()
	return count(t, e, "SELECT count(*) FROM lst_credits WHERE "+where)
}

func manageLive(t *testing.T, e *pgEnvT, cid int64) {
	t.Helper()
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug, status) VALUES ($1, 'listing', 'open')`, postEntity)
	seed(t, e, `INSERT INTO lst_claims (entity_id, contributor_id, method, status, slot) VALUES ($1, $2, 'submission', 'approved', 1)`, postEntity, cid)
	seed(t, e, `INSERT INTO lst_entry_expiry (entity_id, ends_at, pending_id, days, reopen) VALUES ($1, '2030-01-01', 1, 30, 'open')`, postEntity)
}

func TestPGLedgerSeamNoPlanKeepsOldBehaviour(t *testing.T) {
	p := newPostEnv(t, "none")
	a, sid := pgClaimer(t, p.e, "a@example.com")
	if _, v := p.create(t, sid, nil); v.M != "post_queued" {
		t.Errorf("post answered %q", v.M)
	}
	manageLive(t, p.e, a)
	n := entryEnv{e: p.e, key: p.key}
	if m := n.act(t, sid, postEntity, "renew"); m != "entry_renewing" {
		t.Errorf("renew answered %q", m)
	}
	if rows := spendRows(t, p.e, "true"); rows != 0 {
		t.Errorf("%d ledger rows without a credit plan", rows)
	}
}

func TestPGLedgerSeamPostSpendsOne(t *testing.T) {
	p := newPostEnv(t, "none")
	a, sid := pgClaimer(t, p.e, "a@example.com")
	ledgerOffer(t, p.e)
	ledgerGive(t, p.e, a, 45, "cs_post")
	id, v := p.create(t, sid, nil)
	if v.M != "post_queued" {
		t.Fatalf("post answered %q", v.M)
	}
	if rows := spendRows(t, p.e, "reason = 'entry' AND delta = -1 AND pending_id = "+strconv.FormatInt(id, 10)); rows != 1 {
		t.Errorf("entry spends for the post = %d, want 1", rows)
	}
	if days := count(t, p.e, "SELECT days FROM lst_pending WHERE id = $1", id); days != 45 {
		t.Errorf("sent post days = %d, want the plan's 45", days)
	}
	if _, v := p.create(t, sid, nil); v.M != "no_allowance" {
		t.Errorf("second post answered %q, want no_allowance", v.M)
	}
	if rows := spendRows(t, p.e, "reason = 'entry' AND delta < 0"); rows != 1 {
		t.Errorf("spends = %d after the refused post", rows)
	}
}

func TestPGLedgerSeamImageMarkupSpendsNothing(t *testing.T) {
	p := newPostEnv(t, "none")
	a, sid := pgClaimer(t, p.e, "a@example.com")
	ledgerOffer(t, p.e)
	ledgerGive(t, p.e, a, 30, "cs_image")
	id, v := p.create(t, sid, url.Values{"f_body": {"&lt;img src=x&gt;"}})
	if v.M != "image_markup" {
		t.Fatalf("post answered %q", v.M)
	}
	if rows := spendRows(t, p.e, "delta < 0"); rows != 0 {
		t.Errorf("spend rows = %d after an image refusal", rows)
	}
	if st, _, _ := p.state(t, id); st != "draft" {
		t.Errorf("state = %s, want draft", st)
	}
}

func TestPGLedgerSeamSecondSendNeverSpends(t *testing.T) {
	p := newPostEnv(t, "none")
	a, sid := pgClaimer(t, p.e, "a@example.com")
	ledgerOffer(t, p.e)
	ledgerGive(t, p.e, a, 30, "cs_twice")
	ledgerGive(t, p.e, a, 30, "cs_twice2")
	id, _ := p.create(t, sid, nil)
	if v := p.post(t, sid, "", url.Values{"a": {"send"}, "p": {strconv.FormatInt(id, 10)}}); v.M != "gone" {
		t.Errorf("second send answered %q", v.M)
	}
	if rows := spendRows(t, p.e, "reason = 'entry' AND delta < 0"); rows != 1 {
		t.Errorf("spends = %d, want 1", rows)
	}
}

func TestPGLedgerSeamEditIsFree(t *testing.T) {
	p := newPostEnv(t, "none")
	a, sid := pgClaimer(t, p.e, "a@example.com")
	ledgerOffer(t, p.e)
	manageLive(t, p.e, a)
	id, err := saveDraft(a, 0, "edit", postEntity, "listing", "Live entry", map[string]any{"valid_through": "2031-01-01", "summary": "Hello"}, 30)
	if err != nil {
		t.Fatal(err)
	}
	if v := p.post(t, sid, postEntity, url.Values{"a": {"send"}, "p": {strconv.FormatInt(id, 10)}}); v.M != "post_queued" {
		t.Errorf("edit answered %q with no credit", v.M)
	}
	if rows := spendRows(t, p.e, "true"); rows != 0 {
		t.Errorf("an edit wrote %d ledger rows", rows)
	}
}

func TestPGLedgerSeamRenewSpendsAndBusyGivesBack(t *testing.T) {
	n := newEntryEnv(t)
	a, sid := pgClaimer(t, n.e, "a@example.com")
	ledgerOffer(t, n.e)
	n.manage(t, a, "open", "2030-01-01")
	if m := n.act(t, sid, postEntity, "renew"); m != "no_allowance" {
		t.Fatalf("renew without a credit answered %q", m)
	}
	ledgerGive(t, n.e, a, 30, "cs_renew")
	if m := n.act(t, sid, postEntity, "renew"); m != "entry_renewing" {
		t.Fatalf("renew answered %q", m)
	}
	if rows := spendRows(t, n.e, "reason = 'renew' AND delta = -1 AND entity_id = '"+postEntity+"'"); rows != 1 {
		t.Errorf("renew spends = %d, want 1", rows)
	}
	// An update is open now: a second renew is busy and gets its credit back.
	ledgerGive(t, n.e, a, 30, "cs_renew2")
	if m := n.act(t, sid, postEntity, "renew"); m != "busy" {
		t.Fatalf("second renew answered %q, want busy", m)
	}
	if rows := spendRows(t, n.e, "reason = 'returned'"); rows != 1 {
		t.Errorf("returned rows = %d, want 1", rows)
	}
	bal, err := ledgerBalance(a, now())
	if err != nil || bal.Entry != 1 {
		t.Errorf("balance = %+v, %v; want the credit back", bal, err)
	}
}

func TestPGLedgerGiveBackOnce(t *testing.T) {
	e := openPG(t)
	cid := ledgerSeedContributor(t, e)
	ledgerOffer(t, e)
	ledgerGive(t, e, cid, 30, "cs_back")
	spend, ok := spendAllowance(cid, "post", "", 0)
	if !ok || spend == 0 {
		t.Fatalf("spend = %d, %v", spend, ok)
	}
	ledgerGiveBack(spend)
	ledgerGiveBack(spend)
	if rows := spendRows(t, e, "reason = 'returned'"); rows != 1 {
		t.Errorf("returned rows = %d, want 1", rows)
	}
	if bal, _ := ledgerBalance(cid, now()); bal.Entry != 1 {
		t.Errorf("balance = %d, want 1", bal.Entry)
	}
	ledgerGiveBack(0) // nothing was spent: nothing to return
}

func TestPGLedgerSeamRejectReturns(t *testing.T) {
	p := newPostEnv(t, "all")
	a, sid := pgClaimer(t, p.e, "a@example.com")
	ledgerOffer(t, p.e)
	ledgerGive(t, p.e, a, 30, "cs_reject")
	id, v := p.create(t, sid, nil)
	if v.M != "post_held" {
		t.Fatalf("post answered %q, want it held", v.M)
	}
	if bal, _ := ledgerBalance(a, now()); bal.Entry != 0 {
		t.Fatalf("balance after the post = %d", bal.Entry)
	}
	if res := postsAct(t, owner, id, "post_reject"); res.Status != 200 {
		t.Fatalf("reject = %d %s", res.Status, res.Body)
	}
	if rows := spendRows(t, p.e, "reason = 'returned'"); rows != 1 {
		t.Errorf("returned rows = %d, want 1", rows)
	}
	if bal, _ := ledgerBalance(a, now()); bal.Entry != 1 {
		t.Errorf("balance after the reject = %d, want 1", bal.Entry)
	}
	if res := postsAct(t, owner, id, "post_reject"); res.Status != 409 {
		t.Errorf("second reject = %d, want 409", res.Status)
	}
	if rows := spendRows(t, p.e, "reason = 'returned'"); rows != 1 {
		t.Errorf("returned rows = %d after the second reject", rows)
	}
}

func TestPGLedgerSeamRejectWithoutSpend(t *testing.T) {
	p := newPostEnv(t, "all")
	a, sid := pgClaimer(t, p.e, "a@example.com")
	id, v := p.create(t, sid, nil) // no credit plan: nothing is spent
	if v.M != "post_held" {
		t.Fatalf("post answered %q", v.M)
	}
	if res := postsAct(t, owner, id, "post_reject"); res.Status != 200 {
		t.Fatalf("reject = %d %s", res.Status, res.Body)
	}
	if rows := spendRows(t, p.e, "contributor_id = "+strconv.FormatInt(a, 10)); rows != 0 {
		t.Errorf("a reject without a spend wrote %d ledger rows", rows)
	}
}
