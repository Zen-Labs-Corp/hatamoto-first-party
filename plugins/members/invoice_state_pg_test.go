package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"
)

// invoiceDay0 is the first day of every sequence; steps count days from it.
var invoiceDay0 = time.Date(2027, 3, 1, 9, 0, 0, 0, time.UTC)

func dayAt(d float64) time.Time { return invoiceDay0.Add(time.Duration(d * 24 * float64(time.Hour))) }

// dueInvoice is a send_invoice invoice event of the member's subscription.
// due and created are days from day 0.
func dueInvoice(typ, status, id string, first bool, due, created float64) stripeEvent {
	reason := "subscription_cycle"
	if first {
		reason = "subscription_create"
	}
	paid := ""
	if status == "paid" {
		paid = fmt.Sprintf(`,"amount_paid":48000,"status_transitions":{"paid_at":%d}`, dayAt(created).Unix())
	}
	obj := fmt.Sprintf(`{"id":%q,"status":%q,"currency":"eur","amount_due":48000,"collection_method":"send_invoice",`+
		`"billing_reason":%q,"due_date":%d,"subscription":"sub_dues1"%s}`, id, status, reason, dayAt(due).Unix(), paid)
	return stripeEvent{ID: "evt_" + typ + id, Type: typ, Created: dayAt(created).Unix(), Data: struct {
		Object json.RawMessage `json:"object"`
	}{json.RawMessage(obj)}}
}

// dueSubscription is a customer.subscription.updated event for the same subscription.
func dueSubscription(status string, created float64) stripeEvent {
	obj := fmt.Sprintf(`{"id":"sub_dues1","customer":"cus_dues1","status":%q,"collection_method":"send_invoice",`+
		`"metadata":{"hm_tier":"pro"},"items":{"data":[{"current_period_end":%d,"price":{"id":"price_dues","recurring":{"interval":"year"}}}]}}`,
		status, dayAt(365).Unix())
	return stripeEvent{ID: "evt_sub" + status, Type: "customer.subscription.updated", Created: dayAt(created).Unix(), Data: struct {
		Object json.RawMessage `json:"object"`
	}{json.RawMessage(obj)}}
}

type dueStep struct {
	name string
	ev   *stripeEvent // nil: only check
	at   float64      // day the event is applied and access is checked
	want bool
}

// TestInvoiceStateTable drives invoice and subscription events through the
// production statements and checks, after every step, that holdsPaid and the
// newsletter paid-audience SQL (subLiveSQL) both give the expected access.
func TestInvoiceStateTable(t *testing.T) {
	ev := func(e stripeEvent) *stripeEvent { return &e }
	fin := func(id string, first bool, due, at float64) *stripeEvent {
		return ev(dueInvoice("invoice.finalized", "open", id, first, due, at))
	}
	over := func(id string, first bool, due, at float64) *stripeEvent {
		return ev(dueInvoice("invoice.overdue", "open", id, first, due, at))
	}
	paid := func(id string, first bool, due, at float64) *stripeEvent {
		return ev(dueInvoice("invoice.paid", "paid", id, first, due, at))
	}

	cases := []struct {
		name      string
		policy    string // invoice_first_access
		provision string // members.invoice_due_at before the first event: "" none, "epoch", "30d"
		steps     []dueStep
	}{
		{name: "open then paid", steps: []dueStep{
			{"first invoice open", fin("in_a1", true, 30, 0), 0, true},
			{"day before due", nil, 29, true},
			{"paid", paid("in_a1", true, 30, 10), 10, true},
			{"long after the old due date", nil, 100, true},
		}},
		{name: "open, past due, paid in grace", steps: []dueStep{
			{"first invoice open", fin("in_b1", true, 30, 0), 0, true},
			{"overdue", over("in_b1", true, 30, 31), 33, true},
			{"paid in grace", paid("in_b1", true, 30, 34), 34, true},
			{"later", nil, 100, true},
		}},
		{name: "open, past due, grace over", steps: []dueStep{
			{"first invoice open", fin("in_c1", true, 30, 0), 0, true},
			{"overdue", over("in_c1", true, 30, 31), 36, true},
			{"grace ends", nil, 38, false},
		}},
		{name: "first invoice uncollectible", steps: []dueStep{
			{"first invoice open", fin("in_d1", true, 30, 0), 1, true},
			{"uncollectible", ev(dueInvoice("invoice.marked_uncollectible", "uncollectible", "in_d1", true, 30, 5)), 5, false},
			{"subscription still active", ev(dueSubscription("active", 6)), 6, false},
		}},
		{name: "first invoice void, subscription stays active", steps: []dueStep{
			{"first invoice open", fin("in_e1", true, 30, 0), 1, true},
			{"voided", ev(dueInvoice("invoice.voided", "void", "in_e1", true, 30, 5)), 5, false},
			{"subscription still active", ev(dueSubscription("active", 6)), 60, false},
		}},
		{name: "renewal open while current, then overdue", steps: []dueStep{
			{"first invoice paid", paid("in_f1", true, 30, 1), 1, true},
			{"renewal open", fin("in_f2", false, 395, 365), 365, true},
			{"after its due date, inside grace", nil, 400, true},
			{"grace over", nil, 403, false},
			{"paid at last", paid("in_f2", false, 395, 404), 404, true},
		}},
		{name: "renewal voided is forgiven", steps: []dueStep{
			{"first invoice paid", paid("in_g1", true, 30, 1), 1, true},
			{"renewal open", fin("in_g2", false, 395, 365), 400, true},
			{"voided", ev(dueInvoice("invoice.voided", "void", "in_g2", false, 395, 401)), 500, true},
		}},
		{name: "renewal uncollectible lapses after due and grace", steps: []dueStep{
			{"first invoice paid", paid("in_h1", true, 30, 1), 1, true},
			{"renewal open", fin("in_h2", false, 395, 365), 365, true},
			{"uncollectible", ev(dueInvoice("invoice.marked_uncollectible", "uncollectible", "in_h2", false, 395, 396)), 396, true},
			{"grace over", nil, 403, false},
		}},
		{name: "card declined on the hosted page before the due date", steps: []dueStep{
			{"first invoice paid", paid("in_l1", true, 30, 1), 1, true},
			{"renewal open", fin("in_l2", false, 395, 365), 365, true},
			{"card declined", ev(dueInvoice("invoice.payment_failed", "open", "in_l2", false, 395, 366)), 380, true},
			{"past the grace after the decline, before due", nil, 390, true},
			{"due plus grace", nil, 403, false},
		}},
		{name: "paid replayed, then an older finalized event", steps: []dueStep{
			{"first invoice paid", paid("in_i1", true, 30, 10), 10, true},
			{"paid replayed", paid("in_i1", true, 30, 10), 10, true},
			{"finalized arrives late", fin("in_i1", true, 30, 0), 11, true},
			{"overdue arrives late", over("in_i1", true, 30, 8), 100, true},
			{"voided arrives late", ev(dueInvoice("invoice.voided", "void", "in_i1", true, 30, 9)), 100, true},
		}},
		{name: "until_due: first invoice open grants", policy: "until_due", provision: "30d", steps: []dueStep{
			{"subscription active before the invoice event", ev(dueSubscription("active", 0)), 0, true},
			{"finalized", fin("in_j1", true, 30, 0), 20, true},
			{"due plus grace", nil, 37, false},
		}},
		{name: "none: first invoice grants nothing until paid", policy: "none", provision: "epoch", steps: []dueStep{
			{"subscription active before the invoice event", ev(dueSubscription("active", 0)), 0, false},
			{"finalized", fin("in_k1", true, 30, 0), 1, false},
			{"still open", nil, 20, false},
			{"paid", paid("in_k1", true, 30, 21), 21, true},
		}},
	}

	e := openPG(t)
	clock := useClock(t, dayAt(0))
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e.settings = `{"invoice_first_access":"until_due"}`
			if c.policy != "" {
				e.settings = fmt.Sprintf(`{"invoice_first_access":%q}`, c.policy)
			}
			email := fmt.Sprintf("dues%d@example.com", i)
			// The join stores the plan before it calls Stripe; a provisional due date closes the webhook race.
			var due any
			switch c.provision {
			case "epoch":
				due = time.Unix(0, 0).UTC()
			case "30d":
				due = dayAt(30)
			}
			seed(t, e, `INSERT INTO members (email, status, source, added_by, plan_status, tier_slug, plan_interval, current_period_end, `+
				`stripe_customer_id, stripe_subscription_id, collection, invoice_due_at) `+
				`VALUES ($1, 'active', '', 'form', 'active', 'pro', 'year', $2, 'cus_dues1', 'sub_dues1', 'invoice', $3)`, email, dayAt(365), due)
			t.Cleanup(func() {
				seed(t, e, `DELETE FROM members WHERE email = $1`, email)
			})
			var id int64
			if err := dbJSON(`SELECT id FROM members WHERE email = $1`, &id, email); err != nil {
				t.Fatal(err)
			}
			for _, s := range c.steps {
				*clock = dayAt(s.at)
				if s.ev != nil {
					p, handled, err := mapEvent(*s.ev)
					if err != nil || !handled {
						t.Fatalf("%s: handled %v err %v", s.name, handled, err)
					}
					if err := applyStripeEvent(*s.ev, p); err != nil {
						t.Fatalf("%s: %v", s.name, err)
					}
				}
				plan, err := planOf(id)
				if err != nil {
					t.Fatal(err)
				}
				if got, _ := holdsPaid(plan, *clock, 7); got != s.want {
					t.Errorf("%s: holdsPaid %v, want %v (plan %s %v)", s.name, got, s.want, plan.Status, plan.InvoiceDueAt)
				}
				if got := slices.Contains(fullEmails(t, postAccess{Level: "paid"}), email); got != s.want {
					t.Errorf("%s: newsletter SQL %v, want %v", s.name, got, s.want)
				}
				if plan.Status == "active" && !liveSubscription(plan, *clock, 7) {
					t.Errorf("%s: an active plan with an owed invoice must still count as live", s.name)
				}
			}
		})
	}
}
