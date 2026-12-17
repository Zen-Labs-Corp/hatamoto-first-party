package main

import (
	"strings"
	"testing"
)

func TestPGLedgerSales(t *testing.T) {
	e := openPG(t)
	cid := ledgerSeedContributor(t, e)
	ledgerGrantPaid(t, e, cid, 5, "cs_sale")
	for i := 0; i < 2; i++ {
		if _, err := ledgerSpend(cid, "entry", "", nil, now()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ledgerRemove(cid, now()); err != nil {
		t.Fatal(err)
	}
	ledgerPurchase(t, e, cid, 2, "cs_open", 0)

	res, _ := serve(ledgerAdminReq("/admin/placements", owner))
	if res.Status != 200 || !strings.Contains(res.Body, `"total":2`) || !strings.Contains(res.Body, `"used":2`) || !strings.Contains(res.Body, `"removed":3`) {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	if strings.Contains(res.Body, "pi_1") || strings.Contains(res.Body, "contributor") {
		t.Errorf("the list leaks: %s", res.Body)
	}
	csv, _ := serve(ledgerAdminReq("/admin/placements.csv", owner))
	if csv.Status != 200 || !strings.Contains(csv.Body, ",paid,10,10,GBP,5,2,pi_1") {
		t.Errorf("%d %q", csv.Status, csv.Body)
	}
}
