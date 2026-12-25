package main

import (
	"strings"
	"testing"
)

func TestInvoiceRankSQL(t *testing.T) {
	got := invoiceRankSQL("s")
	if got != "(CASE s WHEN 'draft' THEN 0 WHEN 'open' THEN 1 WHEN 'uncollectible' THEN 2 WHEN 'paid' THEN 3 WHEN 'void' THEN 3 END)" {
		t.Errorf("rank SQL %q", got)
	}
	for name, q := range map[string]string{"upsert": sqlUpsertInvoice, "recompute": sqlRecomputeInvoiceDue} {
		assertGuardWords(t, q)
		if !strings.Contains(q, "$") {
			t.Errorf("%s has no arguments", name)
		}
	}
	// a final row is never rewritten
	if !strings.Contains(sqlUpsertInvoice, "(CASE invoices.status WHEN 'draft' THEN 0 WHEN 'open' THEN 1 WHEN 'uncollectible' THEN 2 WHEN 'paid' THEN 3 WHEN 'void' THEN 3 END) < 3") {
		t.Error("upsert does not freeze paid and void rows")
	}
}

func TestApplyInvoiceEvents(t *testing.T) {
	type call struct {
		sql  string
		args []any
	}
	setup := func(t *testing.T, settings string) (*planRig, *[]call) {
		r := newPlanRig(t)
		r.heldSub, r.heldStatus = "sub_dues1", "active"
		r.h.settings = settings
		var calls []call
		r.h.db[sqlUpsertInvoice] = func(a []any) (string, int64, error) {
			calls = append(calls, call{"upsert", a})
			return "", 1, nil
		}
		r.h.db[sqlRecomputeInvoiceDue] = func(a []any) (string, int64, error) {
			calls = append(calls, call{"recompute", a})
			return "", 1, nil
		}
		return r, &calls
	}

	t.Run("each invoice type keeps the row and recomputes the gate", func(t *testing.T) {
		for _, c := range []struct {
			typ, status, extra string
			memberSQL          bool
		}{
			{"invoice.finalized", "open", "", false},
			{"invoice.voided", "void", "", false},
			{"invoice.marked_uncollectible", "uncollectible", "", false},
			{"invoice.overdue", "open", "", true},
			{"invoice.payment_failed", "open", "", true},
			{"invoice.paid", "paid", `,"amount_paid":48000`, true},
		} {
			t.Run(c.typ, func(t *testing.T) {
				r, calls := setup(t, `{"invoice_first_access":"none"}`)
				ev := invoiceEvent(c.typ, c.status, c.extra)
				p, handled, err := mapEvent(ev)
				if err != nil || !handled {
					t.Fatalf("handled %v err %v", handled, err)
				}
				if err := applyStripeEvent(ev, p); err != nil {
					t.Fatal(err)
				}
				if (len(r.invs) == 1) != c.memberSQL {
					t.Errorf("member statement ran %d times", len(r.invs))
				}
				if len(*calls) != 2 || (*calls)[0].sql != "upsert" || (*calls)[1].sql != "recompute" {
					t.Fatalf("calls %v", *calls)
				}
				up := (*calls)[0].args
				if argStr(up, 0) != "in_dues1" || argStr(up, 1) != "sub_dues1" || argStr(up, 2) != c.status || up[3] != true {
					t.Errorf("upsert args %v", up)
				}
				if re := (*calls)[1].args; argStr(re, 0) != "sub_dues1" || argStr(re, 1) != "none" {
					t.Errorf("recompute args %v", re)
				}
			})
		}
	})

	t.Run("a replayed event repeats the same writes", func(t *testing.T) {
		_, calls := setup(t, `{}`)
		ev := invoiceEvent("invoice.finalized", "open", "")
		p, _, _ := mapEvent(ev)
		for range 2 {
			if err := applyStripeEvent(ev, p); err != nil {
				t.Fatal(err)
			}
		}
		if len(*calls) != 4 || argStr((*calls)[1].args, 1) != "until_due" {
			t.Errorf("calls %v", *calls)
		}
	})

	t.Run("a card invoice is recorded and does not touch the gate", func(t *testing.T) {
		_, calls := setup(t, `{}`)
		ev := invoiceEvent("invoice.paid", "paid", `,"amount_paid":900`)
		ev.Data.Object = []byte(strings.Replace(string(ev.Data.Object), "send_invoice", "charge_automatically", 1))
		p, _, _ := mapEvent(ev)
		if err := applyStripeEvent(ev, p); err != nil {
			t.Fatal(err)
		}
		if len(*calls) != 1 || (*calls)[0].sql != "upsert" {
			t.Errorf("calls %v", *calls)
		}
	})

	t.Run("an invoice the table refuses is not recorded", func(t *testing.T) {
		_, calls := setup(t, `{}`)
		ev := invoiceEvent("invoice.finalized", "weird", "")
		p, _, _ := mapEvent(ev)
		if err := applyStripeEvent(ev, p); err != nil || len(*calls) != 0 {
			t.Errorf("err %v calls %v", err, *calls)
		}
	})

	t.Run("the subscription statement carries the collection method", func(t *testing.T) {
		r := newPlanRig(t)
		r.heldSub = "sub_test1"
		ev := fixtureEvent(t, "subscription_created")
		ev.Data.Object = []byte(strings.Replace(string(ev.Data.Object), `"metadata"`, `"collection_method":"send_invoice","metadata"`, 1))
		p, _, _ := mapEvent(ev)
		if err := applySubscription(p); err != nil || len(r.subs) != 1 || len(r.subs[0]) != 10 || argStr(r.subs[0], 9) != "invoice" {
			t.Fatalf("err %v args %v", err, r.subs)
		}
	})
}
