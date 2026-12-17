package main

import (
	"errors"
	"sync"
	"testing"
)

// ledgerPurchase inserts an open purchase of n credits and returns its id.
// addon is the add-on plan id, 0 for none.
func ledgerPurchase(t *testing.T, e *pgEnvT, cid int64, n int, session string, addon int64) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO lst_credit_plans (title, price_minor, currency, credits, days, featured_days, created_at, updated_at)
 VALUES ('Plan', 1000, 'GBP', $1, 30, 0, now(), now()), ('Boost', 500, 'GBP', 0, 30, 7, now(), now())`, n)
	plan := count(t, e, "SELECT min(id) FROM lst_credit_plans WHERE title = 'Plan'")
	var add any
	if addon != 0 {
		add = count(t, e, "SELECT min(id) FROM lst_credit_plans WHERE title = 'Boost'")
	}
	seed(t, e, `INSERT INTO lst_credits (contributor_id, delta, reason, kind, plan_id, addon_plan_id, days, status, session_id, amount_minor, currency, created_at, updated_at)
 VALUES ($1, $2, 'purchase', 'entry', $3, $4, 30, 'open', $5, 1000, 'GBP', now(), now())`, cid, n, plan, add, session)
	return count(t, e, "SELECT id FROM lst_credits WHERE session_id = $1", session)
}

// ledgerGrantPaid grants n credits to cid through the real grant statement.
func ledgerGrantPaid(t *testing.T, e *pgEnvT, cid int64, n int, session string) int64 {
	t.Helper()
	id := ledgerPurchase(t, e, cid, n, session, 0)
	if got, err := ledgerGrant(id, session, "pi_1", 1000, now()); err != nil || got == nil {
		t.Fatalf("grant = %v, %v", got, err)
	}
	return id
}

func TestPGLedgerSpendRace(t *testing.T) {
	e := openPG(t)
	cid := ledgerSeedContributor(t, e)
	ledgerGrantPaid(t, e, cid, 1, "cs_race")

	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, errs[i] = ledgerSpend(cid, "entry", "", nil, now())
		}()
	}
	close(start)
	wg.Wait()

	won, lost := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			won++
		case errors.Is(err, errNoLedgerCredit):
			lost++
		default:
			t.Errorf("unexpected error: %v", err)
		}
	}
	if won != 1 || lost != 1 {
		t.Fatalf("won %d lost %d, want exactly one of each", won, lost)
	}
	if n := count(t, e, "SELECT coalesce(sum(remaining), 0) FROM lst_credits WHERE contributor_id = $1", cid); n != 0 {
		t.Errorf("remaining = %d, want 0", n)
	}
	if n := count(t, e, "SELECT count(*) FROM lst_credits WHERE reason = 'entry' AND delta = -1"); n != 1 {
		t.Errorf("spend rows = %d, want 1", n)
	}
}

func TestPGLedgerGrantOnce(t *testing.T) {
	e := openPG(t)
	cid := ledgerSeedContributor(t, e)
	id := ledgerPurchase(t, e, cid, 3, "cs_once", 1)
	got, err := ledgerGrant(id, "cs_once", "pi_1", 1500, now())
	if err != nil || got == nil || got.N != 4 {
		t.Fatalf("first grant = %+v, %v; want 4 credits (3 + the add-on)", got, err)
	}
	for _, s := range []string{"cs_once", "cs_other"} {
		if again, err := ledgerGrant(id, s, "pi_2", 1500, now()); err != nil || again != nil {
			t.Errorf("repeat grant (%s) = %+v, %v; want nil", s, again, err)
		}
	}
	if n := count(t, e, "SELECT remaining FROM lst_credits WHERE id = $1", id); n != 3 {
		t.Errorf("remaining = %d, want 3", n)
	}
	if n := count(t, e, "SELECT count(*) FROM lst_credits WHERE reason = 'addon' AND grant_id = $1 AND kind = 'feature' AND featured_days = 7", id); n != 1 {
		t.Errorf("addon rows = %d, want 1", n)
	}
	bal, err := ledgerBalance(cid, now())
	if err != nil || bal.Entry != 3 || bal.Feature != 1 || bal.Until == nil {
		t.Errorf("balance = %+v, %v", bal, err)
	}
	// A purchase that expired unpaid still grants once when the payment lands.
	late := ledgerPurchase(t, e, cid, 2, "cs_late", 0)
	seed(t, e, "UPDATE lst_credits SET status = 'expired' WHERE id = $1", late)
	if got, err := ledgerGrant(late, "cs_late", "pi_3", 1000, now()); err != nil || got == nil || got.N != 2 {
		t.Errorf("late grant = %+v, %v", got, err)
	}
}

func TestPGLedgerRemoveKeepsSpent(t *testing.T) {
	e := openPG(t)
	cid := ledgerSeedContributor(t, e)
	ledgerGrantPaid(t, e, cid, 3, "cs_rm")
	if _, err := ledgerSpend(cid, "entry", "", nil, now()); err != nil {
		t.Fatal(err)
	}
	n, err := ledgerRemove(cid, now())
	if err != nil || n != 2 {
		t.Fatalf("removed = %d, %v; want 2", n, err)
	}
	if got := count(t, e, "SELECT delta FROM lst_credits WHERE reason = 'removed'"); got != -2 {
		t.Errorf("removed row delta = %d, want -2", got)
	}
	if got := count(t, e, "SELECT count(*) FROM lst_credits WHERE reason = 'entry' AND delta = -1"); got != 1 {
		t.Errorf("spend rows = %d, want the spend to stay", got)
	}
	if _, err := ledgerSpend(cid, "entry", "", nil, now()); !errors.Is(err, errNoLedgerCredit) {
		t.Errorf("spend after removal = %v, want errNoLedgerCredit", err)
	}
	if n, err := ledgerRemove(cid, now()); err != nil || n != 0 {
		t.Errorf("second removal = %d, %v; want 0", n, err)
	}
}

func TestPGLedgerReturnOnce(t *testing.T) {
	e := openPG(t)
	cid := ledgerSeedContributor(t, e)
	ledgerGrantPaid(t, e, cid, 1, "cs_ret")
	sp, err := ledgerSpend(cid, "entry", "", nil, now())
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := ledgerReturn(sp.ID, now()); err != nil || !ok {
		t.Fatalf("return = %v, %v", ok, err)
	}
	if ok, err := ledgerReturn(sp.ID, now()); err != nil || ok {
		t.Errorf("second return = %v, %v; want false", ok, err)
	}
	if n := count(t, e, "SELECT count(*) FROM lst_credits WHERE reason = 'returned'"); n != 1 {
		t.Errorf("returned rows = %d, want 1", n)
	}
	if bal, err := ledgerBalance(cid, now()); err != nil || bal.Entry != 1 {
		t.Errorf("balance = %+v, %v; want 1", bal, err)
	}
	if _, err := ledgerSpend(cid, "renew", "e1", nil, now()); err != nil {
		t.Errorf("spend of the returned credit: %v", err)
	}
}

func TestPGLedgerFreeOnce(t *testing.T) {
	e := openPG(t)
	cid := ledgerSeedContributor(t, e)
	if ok, err := ledgerGrantFree(cid, now()); err != nil || !ok {
		t.Fatalf("free = %v, %v", ok, err)
	}
	if ok, err := ledgerGrantFree(cid, now()); err != nil || ok {
		t.Errorf("second free = %v, %v; want false", ok, err)
	}
	if n := count(t, e, "SELECT count(*) FROM lst_credits WHERE reason = 'free'"); n != 1 {
		t.Errorf("free rows = %d, want 1", n)
	}
	if _, err := ledgerSpend(cid, "entry", "", nil, now()); err != nil {
		t.Fatal(err)
	}
	if ok, _ := ledgerGrantFree(cid, now()); ok {
		t.Error("a spent free credit was granted again")
	}
}

func TestPGLedgerExpiry(t *testing.T) {
	e := openPG(t)
	cid := ledgerSeedContributor(t, e)
	ledgerGrantPaid(t, e, cid, 1, "cs_exp")
	later := now().AddDate(0, ledgerMonths, 1)
	if _, err := ledgerSpend(cid, "entry", "", nil, later); !errors.Is(err, errNoLedgerCredit) {
		t.Errorf("spend after expiry = %v, want errNoLedgerCredit", err)
	}
	if bal, err := ledgerBalance(cid, later); err != nil || bal.Entry != 0 || bal.Until != nil {
		t.Errorf("balance after expiry = %+v, %v", bal, err)
	}
}

func TestPGLedgerBooks(t *testing.T) {
	e := openPG(t)
	cid := ledgerSeedContributor(t, e)
	ledgerGrantPaid(t, e, cid, 5, "cs_books")
	if _, err := ledgerGrantFree(cid, now()); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := ledgerSpend(cid, "entry", "", nil, now()); err != nil {
			t.Fatal(err)
		}
	}
	sp, _ := ledgerSpend(cid, "renew", "e1", nil, now())
	if _, err := ledgerReturn(sp.ID, now()); err != nil {
		t.Fatal(err)
	}
	books := func(label string) {
		t.Helper()
		bal, err := ledgerBalance(cid, now())
		if err != nil {
			t.Fatal(err)
		}
		sum := count(t, e, "SELECT coalesce(sum(delta), 0) FROM lst_credits WHERE contributor_id = $1 AND status IN ('paid', 'done')", cid)
		if int(sum) != bal.Entry+bal.Feature {
			t.Errorf("%s: books %d, balance %d", label, sum, bal.Entry+bal.Feature)
		}
	}
	books("after spends")
	if _, err := ledgerRemove(cid, now()); err != nil {
		t.Fatal(err)
	}
	books("after removal")
}
