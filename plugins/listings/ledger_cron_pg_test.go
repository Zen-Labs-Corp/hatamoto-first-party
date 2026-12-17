package main

import "testing"

func TestPGLedgerMaintain(t *testing.T) {
	e := openPG(t)
	cid := ledgerSeedContributor(t, e)
	old := ledgerPurchase(t, e, cid, 2, "cs_old", 0)
	fresh := ledgerPurchase(t, e, cid, 2, "cs_fresh", 0)
	ancient := ledgerGrantPaid(t, e, cid, 1, "cs_ancient")
	at := now() // the test clock, which the statements bind
	seed(t, e, "UPDATE lst_credits SET created_at = $2::timestamptz - interval '3 hours' WHERE id = $1", old, stamp(at))
	seed(t, e, "UPDATE lst_credits SET created_at = $2::timestamptz WHERE id = $1", fresh, stamp(at))
	seed(t, e, "UPDATE lst_credits SET created_at = $2::timestamptz - interval '9 years', paid_at = $2::timestamptz - interval '9 years', expires_at = $2::timestamptz - interval '8 years' WHERE id = $1", ancient, stamp(at))
	ledgerMaintain(stamp(at), func() bool { return false }, func(n int) { t.Errorf("step %d failed", n) })
	if got := count(t, e, "SELECT count(*) FROM lst_credits WHERE id = $1 AND status = 'expired'", old); got != 1 {
		t.Error("the old open purchase did not expire")
	}
	if got := count(t, e, "SELECT count(*) FROM lst_credits WHERE id = $1 AND status = 'open'", fresh); got != 1 {
		t.Error("a fresh purchase was touched")
	}
	if got := count(t, e, "SELECT count(*) FROM lst_credits WHERE id = $1", ancient); got != 0 {
		t.Error("a row past the retention was kept")
	}
}
