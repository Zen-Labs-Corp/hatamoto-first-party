package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func fixtureEvent(t *testing.T, name string) stripeEvent {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "events", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var ev stripeEvent
	if err := json.Unmarshal(raw, &ev); err != nil {
		t.Fatal(err)
	}
	return ev
}

// sameJSON compares two JSON documents by value.
func sameJSON(t *testing.T, got, want []byte) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(want, &w); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

// planRig fakes the plan statements over the member store model. It keeps one
// subscription row so the matching and ordering rules are exercised with the
// arguments the code sends.
type planRig struct {
	h      *fakeHost
	m      *model
	checks [][]any // sqlSetCheckoutPlan arguments
	subs   [][]any // sqlApplySubscription arguments
	invs   [][]any // sqlApplyInvoice arguments

	// the subscription row sqlApplySubscription sees
	heldSub, heldCustomer string
	heldEventAt           int64
	heldTier              string
	heldStatus            string // the status invoices act on
	heldInvoiceAt         int64  // invoice_event_at
	updated               int    // rows the last subscription statement changed
}

func newPlanRig(t *testing.T) *planRig {
	t.Helper()
	r := &planRig{h: newFakeHost(t)}
	r.m = r.h.useModel()
	useClock(t, t0)
	r.h.db[sqlSetCheckoutPlan] = func(a []any) (string, int64, error) {
		r.checks = append(r.checks, a)
		return "", 1, nil
	}
	r.h.db[sqlApplySubscription] = func(a []any) (string, int64, error) {
		r.subs = append(r.subs, a)
		matched := 0
		ended := r.heldStatus == "canceled" || r.heldStatus == "incomplete_expired"
		if r.heldSub != "" && r.heldSub == argStr(a, 0) || argStr(a, 2) != "" && (r.heldSub == "" || ended) && r.heldCustomer != "" && r.heldCustomer == argStr(a, 1) {
			matched = 1
		}
		r.updated = 0
		if matched == 1 && argInt(a, 7) >= r.heldEventAt {
			r.updated = 1
			if ended {
				r.heldSub = argStr(a, 0)
			}
			r.heldStatus = argStr(a, 3)
			r.heldEventAt = argInt(a, 7)
			r.heldTier = tierOf(r.m.prices, r.heldTier, a)
		}
		known := r.heldCustomer != "" && r.heldCustomer == argStr(a, 1)
		return mustJSON(map[string]any{"matched": matched, "updated": r.updated, "known": known}), 0, nil
	}
	r.h.db[sqlApplyInvoice] = func(a []any) (string, int64, error) {
		r.invs = append(r.invs, a)
		at := argInt(a, 3)
		if argStr(a, 0) != r.heldSub || r.heldSub == "" || at < r.heldEventAt || at < r.heldInvoiceAt {
			return "", 0, nil
		}
		r.heldInvoiceAt = at
		if argBool(a, 2) && (r.heldStatus == "active" || r.heldStatus == "trialing") {
			r.heldStatus = "past_due"
		} else if !argBool(a, 2) && r.heldStatus == "past_due" {
			r.heldStatus = "active"
		}
		return "", 1, nil
	}
	return r
}

// tierOf is the tier a subscription statement writes: the tier whose price is
// the event's price, else the tier already stored, else the metadata tier.
func tierOf(prices map[string]string, stored string, a []any) string {
	if slug := prices[argStr(a, 8)]; slug != "" {
		return slug
	}
	if stored != "" {
		return stored
	}
	return argStr(a, 2)
}

func TestImportedSubscription(t *testing.T) {
	rig := func(t *testing.T) *planRig {
		r := newPlanRig(t)
		r.heldSub, r.heldCustomer, r.heldTier, r.heldStatus = "sub_imp1", "cus_imp1", "pro", "active"
		return r
	}
	foreign := func(t *testing.T, id, typ string) planPatch {
		ev := fixtureEvent(t, "subscription_created")
		obj := strings.NewReplacer(`"hm_tier":"pro"`, `"other":"x"`, "sub_test1", id, "cus_test1", "cus_imp1").Replace(string(ev.Data.Object))
		ev.Type, ev.Data.Object = typ, json.RawMessage(obj)
		p, handled, err := mapEvent(ev)
		if !handled || err != nil || p.Ours {
			t.Fatalf("handled %v err %v ours %v", handled, err, p.Ours)
		}
		return p
	}

	t.Run("deleting an imported subscription ends the plan and keeps the tier", func(t *testing.T) {
		r := rig(t)
		p := foreign(t, "sub_imp1", "customer.subscription.deleted")
		if err := applySubscription(p); err != nil || r.updated != 1 || r.heldStatus != "canceled" || r.heldTier != "pro" {
			t.Fatalf("err %v updated %d status %q tier %q", err, r.updated, r.heldStatus, r.heldTier)
		}
	})

	t.Run("another product's subscription on the same customer is ignored", func(t *testing.T) {
		r := rig(t)
		p := foreign(t, "sub_other", "customer.subscription.created")
		if err := applySubscription(p); !errors.Is(err, errNotOurs) {
			t.Fatalf("err %v", err)
		}
		if r.updated != 0 || r.heldSub != "sub_imp1" || r.heldStatus != "active" || r.heldTier != "pro" {
			t.Fatalf("changed: updated %d sub %q status %q tier %q", r.updated, r.heldSub, r.heldStatus, r.heldTier)
		}
		// not even once the imported plan has ended
		r.heldStatus = "canceled"
		if err := applySubscription(p); !errors.Is(err, errNotOurs) || r.heldSub != "sub_imp1" {
			t.Fatalf("err %v sub %q", err, r.heldSub)
		}
	})

	t.Run("a subscription of ours before its member is still retried", func(t *testing.T) {
		newPlanRig(t)
		p, _, _ := mapEvent(fixtureEvent(t, "subscription_created"))
		if err := applySubscription(p); !errors.Is(err, errRetry) {
			t.Fatalf("err %v", err)
		}
	})
}

func TestPlanInterval(t *testing.T) {
	for _, c := range []struct {
		interval string
		count    int
		want     string
	}{
		{"month", 1, "month"}, {"month", 0, "month"}, {"month", 3, intervalQuarter}, {"year", 1, "year"},
		{"year", 0, "year"}, {"week", 1, ""}, {"month", 6, ""}, {"year", 2, ""}, {"", 0, ""},
	} {
		if got := planInterval(c.interval, c.count); got != c.want {
			t.Errorf("%s/%d: %q, want %q", c.interval, c.count, got, c.want)
		}
	}
}

func TestStripeEvents(t *testing.T) {
	t.Run("fixtures map to the plan patch", func(t *testing.T) {
		names := []string{"checkout_completed", "subscription_created", "subscription_updated_items_period",
			"subscription_updated_quarter", "checkout_ship", "checkout_ship_collected", "subscription_deleted", "invoice_paid", "invoice_paid_parent", "invoice_payment_failed"}
		for _, name := range names {
			t.Run(name, func(t *testing.T) {
				p, handled, err := mapEvent(fixtureEvent(t, name))
				if err != nil || !handled {
					t.Fatalf("handled %v, err %v", handled, err)
				}
				got, _ := json.Marshal(p)
				want, err := os.ReadFile(filepath.Join("testdata", "events", name+".want.json"))
				if err != nil {
					t.Fatal(err)
				}
				sameJSON(t, got, want)
			})
		}
	})

	t.Run("events that are not about a plan of ours are not handled", func(t *testing.T) {
		cases := map[string]func(ev *stripeEvent){
			"no tier metadata (another product)": func(ev *stripeEvent) {
				ev.Data.Object = json.RawMessage(strings.Replace(string(ev.Data.Object), `"hm_tier":"pro"`, `"other":"x"`, 1))
			},
			"bad tier slug": func(ev *stripeEvent) {
				ev.Data.Object = json.RawMessage(strings.Replace(string(ev.Data.Object), `"hm_tier":"pro"`, `"hm_tier":"Pro-"`, 1))
			},
			"unknown type": func(ev *stripeEvent) { ev.Type = "charge.refunded" },
		}
		for name, edit := range cases {
			for _, fx := range []string{"checkout_completed", "subscription_created"} {
				ev := fixtureEvent(t, fx)
				edit(&ev)
				_, handled, err := mapEvent(ev)
				// a subscription without our tier is a plan event for a held subscription only
				wantHandled := fx == "subscription_created" && name != "unknown type"
				if handled != wantHandled || err != nil {
					t.Errorf("%s / %s: handled %v err %v", name, fx, handled, err)
				}
				if p, _, _ := mapEvent(ev); wantHandled && (p.Ours || p.Tier != "") {
					t.Errorf("%s / %s: ours %v tier %q", name, fx, p.Ours, p.Tier)
				}
			}
		}
		ev := fixtureEvent(t, "checkout_completed")
		ev.Data.Object = json.RawMessage(strings.Replace(string(ev.Data.Object), `"mode":"subscription"`, `"mode":"payment"`, 1))
		if _, handled, _ := mapEvent(ev); handled {
			t.Error("a one-time payment session was handled")
		}
		ev = fixtureEvent(t, "subscription_created")
		ev.Data.Object = json.RawMessage(strings.Replace(string(ev.Data.Object), `"trialing"`, `"mystery"`, 1))
		if _, handled, _ := mapEvent(ev); handled {
			t.Error("an unknown status was handled")
		}
	})

	t.Run("a trial checkout is trialing", func(t *testing.T) {
		ev := fixtureEvent(t, "checkout_completed")
		ev.Data.Object = json.RawMessage(strings.Replace(string(ev.Data.Object), `"payment_status":"paid"`, `"payment_status":"no_payment_required"`, 1))
		if p, _, _ := mapEvent(ev); p.Status != "trialing" {
			t.Fatalf("status %q", p.Status)
		}
	})

	t.Run("an immediate cancel ends access at once", func(t *testing.T) {
		p, _, _ := mapEvent(fixtureEvent(t, "subscription_deleted"))
		if p.PeriodEnd == nil || *p.PeriodEnd != 1800200000 {
			t.Fatalf("period end %v, want ended_at", p.PeriodEnd)
		}
	})

	t.Run("checkout creates a confirmed member with the checkout consent", func(t *testing.T) {
		r := newPlanRig(t)
		p, _, _ := mapEvent(fixtureEvent(t, "checkout_completed"))
		p.MemberRef = "" // a visitor who was not signed in
		id, signIn, err := applyCheckoutCompleted(p)
		if err != nil || id == 0 || !signIn {
			t.Fatalf("id %d err %v", id, err)
		}
		mem := r.m.byEmail("ada@example.com")
		if mem == nil || mem.Status != "active" || mem.Source != "checkout" || mem.AddedBy != "form" {
			t.Fatalf("member %+v", mem)
		}
		if len(r.m.consents) != 1 || r.m.consents[0].How != "checkout" || !r.m.consents[0].Confirmed {
			t.Fatalf("consents %+v", r.m.consents)
		}
		want := []any{float64(id), "cus_test1", "sub_test1", "pro", "month", "active"}
		if len(r.checks) != 1 || !reflect.DeepEqual(r.checks[0], want) {
			t.Fatalf("plan write %v, want %v", r.checks, want)
		}
	})

	t.Run("an anonymous checkout leaves a pending member pending", func(t *testing.T) {
		r := newPlanRig(t)
		r.m.members = append(r.m.members, &memberRow{ID: 7, Email: "ada@example.com", Status: "pending", Source: "form", AddedBy: "form"})
		r.m.nextID = 7
		p, _, _ := mapEvent(fixtureEvent(t, "checkout_completed"))
		p.MemberRef = ""
		for range 2 {
			if id, signIn, err := applyCheckoutCompleted(p); err != nil || id != 7 || signIn {
				t.Fatalf("id %d signIn %v err %v", id, signIn, err)
			}
		}
		if len(r.m.members) != 1 || r.m.members[0].Status != "pending" || len(r.checks) != 0 {
			t.Fatalf("members %+v plan writes %v", r.m.members, r.checks)
		}
	})

	t.Run("checkout finds the signed-in member by reference", func(t *testing.T) {
		r := newPlanRig(t)
		r.m.members = append(r.m.members, &memberRow{ID: 42, Email: "other@example.com", Status: "active"})
		p, _, _ := mapEvent(fixtureEvent(t, "checkout_completed"))
		id, signIn, err := applyCheckoutCompleted(p)
		if err != nil || !signIn || id != 42 || len(r.m.members) != 1 {
			t.Fatalf("id %d err %v members %d", id, err, len(r.m.members))
		}
	})

	t.Run("checkout without a usable address is not retried", func(t *testing.T) {
		newPlanRig(t)
		p, _, _ := mapEvent(fixtureEvent(t, "checkout_completed"))
		p.MemberRef, p.Email = "", "not-an-address"
		if _, _, err := applyCheckoutCompleted(p); !errors.Is(err, errNoEmail) {
			t.Fatalf("err %v", err)
		}
	})

	t.Run("a subscription event updates the member it matches", func(t *testing.T) {
		r := newPlanRig(t)
		r.heldSub, r.heldCustomer = "sub_test1", "cus_test1"
		p, _, _ := mapEvent(fixtureEvent(t, "subscription_updated_items_period"))
		if err := applySubscription(p); err != nil || r.updated != 1 {
			t.Fatalf("err %v updated %d", err, r.updated)
		}
		a := r.subs[0]
		if argStr(a, 0) != "sub_test1" || argStr(a, 3) != "active" || argStr(a, 4) != "year" || argInt(a, 5) != 1803800000 || a[6] != true {
			t.Fatalf("args %v", a)
		}
	})

	t.Run("a plan change in the portal switches the tier by price", func(t *testing.T) {
		r := newPlanRig(t)
		r.heldSub, r.heldCustomer = "sub_test1", "cus_test1"
		r.m.prices = map[string]string{"price_pro_year": "pro", "price_founding_year": "founding"}
		ev := fixtureEvent(t, "subscription_updated_items_period") // metadata still says pro
		ev.Data.Object = json.RawMessage(strings.Replace(string(ev.Data.Object), "price_test1", "price_founding_year", 1))
		p, _, _ := mapEvent(ev)
		if p.PriceID != "price_founding_year" {
			t.Fatalf("price %q", p.PriceID)
		}
		if err := applySubscription(p); err != nil || r.heldTier != "founding" {
			t.Fatalf("err %v tier %q", err, r.heldTier)
		}
		// a price on no tier keeps the stored tier, not the metadata
		p.PriceID = "price_unknown"
		r.heldEventAt = 0
		if err := applySubscription(p); err != nil || r.heldTier != "founding" {
			t.Fatalf("err %v tier %q", err, r.heldTier)
		}
		// the metadata is only for a row with no tier yet
		r.heldTier, r.heldEventAt = "", 0
		if err := applySubscription(p); err != nil || r.heldTier != "pro" {
			t.Fatalf("err %v tier %q", err, r.heldTier)
		}
	})

	t.Run("repricing a tier does not undo a portal plan change", func(t *testing.T) {
		r := newPlanRig(t)
		r.heldSub, r.heldCustomer, r.heldTier = "sub_test1", "cus_test1", "founding" // moved to Founding in the portal
		r.m.prices = map[string]string{"price_founding_new": "founding", "price_pro_year": "pro"}
		ev := fixtureEvent(t, "subscription_updated_items_period") // metadata says pro, the price is the superseded one
		ev.Data.Object = json.RawMessage(strings.Replace(string(ev.Data.Object), "price_test1", "price_founding_old", 1))
		p, _, _ := mapEvent(ev)
		if err := applySubscription(p); err != nil || r.heldTier != "founding" {
			t.Fatalf("err %v tier %q", err, r.heldTier)
		}
	})

	t.Run("the statements order the tier price, stored, metadata", func(t *testing.T) {
		for name, q := range map[string]string{"member": sqlApplySubscription, "claim": sqlApplyClaimSubscription} {
			if !strings.Contains(q, "$9::text, '') IN (monthly_price_id, quarterly_price_id, annual_price_id)), tier_slug, nullif($3::text, '')), ") {
				t.Errorf("%s statement does not order price, stored tier, metadata", name)
			}
		}
	})

	t.Run("an older event writes nothing", func(t *testing.T) {
		r := newPlanRig(t)
		r.heldSub, r.heldCustomer, r.heldEventAt = "sub_test1", "cus_test1", 1800500000
		p, _, _ := mapEvent(fixtureEvent(t, "subscription_updated_items_period"))
		if err := applySubscription(p); err != nil || r.updated != 0 || r.heldEventAt != 1800500000 {
			t.Fatalf("err %v updated %d at %d", err, r.updated, r.heldEventAt)
		}
	})

	t.Run("a subscription of ours before its member is retried", func(t *testing.T) {
		r := newPlanRig(t)
		p, _, _ := mapEvent(fixtureEvent(t, "subscription_created"))
		if err := applySubscription(p); !errors.Is(err, errRetry) {
			t.Fatalf("err %v", err)
		}
		if len(r.subs) != 1 {
			t.Fatalf("statements %d", len(r.subs))
		}
	})

	t.Run("an old subscription of a customer who moved on is not retried", func(t *testing.T) {
		r := newPlanRig(t)
		r.heldSub, r.heldCustomer = "sub_new", "cus_test1"
		p, _, _ := mapEvent(fixtureEvent(t, "subscription_deleted"))
		if err := applySubscription(p); err != nil || r.updated != 0 {
			t.Fatalf("err %v updated %d", err, r.updated)
		}
	})

	t.Run("a subscription event waits for the checkout when the customer is new", func(t *testing.T) {
		r := newPlanRig(t)
		r.heldCustomer = "cus_test1" // checkout stored the customer, not the subscription
		p, _, _ := mapEvent(fixtureEvent(t, "subscription_created"))
		if err := applySubscription(p); err != nil || r.updated != 1 {
			t.Fatalf("err %v updated %d", err, r.updated)
		}
	})

	t.Run("a returning customer's new subscription replaces the ended one", func(t *testing.T) {
		r := newPlanRig(t)
		r.heldSub, r.heldCustomer, r.heldStatus, r.heldEventAt = "sub_old", "cus_test1", "canceled", 1700000000
		p, _, _ := mapEvent(fixtureEvent(t, "subscription_created"))
		if err := applySubscription(p); err != nil || r.updated != 1 || r.heldSub != p.SubscriptionID || r.heldStatus != p.Status {
			t.Fatalf("err %v updated %d sub %q status %q", err, r.updated, r.heldSub, r.heldStatus)
		}
		// a live subscription is not replaced by another one of the customer
		r.heldSub, r.heldStatus = "sub_live", "active"
		if err := applySubscription(p); err != nil || r.updated != 0 || r.heldSub != "sub_live" {
			t.Fatalf("err %v updated %d sub %q", err, r.updated, r.heldSub)
		}
	})

	t.Run("invoices act on a known subscription and ignore others", func(t *testing.T) {
		r := newPlanRig(t)
		r.heldSub = "sub_test1"
		paid, _, _ := mapEvent(fixtureEvent(t, "invoice_paid_parent"))
		failed, _, _ := mapEvent(fixtureEvent(t, "invoice_payment_failed"))
		if err := applyInvoice(paid); err != nil {
			t.Fatal(err)
		}
		if err := applyInvoice(failed); err != nil {
			t.Fatal(err)
		}
		paid.SubscriptionID = "sub_foreign"
		if err := applyInvoice(paid); err != nil {
			t.Fatalf("unknown subscription: %v", err)
		}
		if len(r.invs) != 3 || argInt(r.invs[0], 1) != 1802900000 || r.invs[0][2] != false ||
			r.invs[1][1] != nil || r.invs[1][2] != true || argInt(r.invs[1], 3) != failed.EventAt || failed.EventAt == 0 {
			t.Fatalf("invoice args %v", r.invs)
		}
	})

	t.Run("a late invoice event changes nothing", func(t *testing.T) {
		r := newPlanRig(t)
		r.heldSub, r.heldStatus = "sub_test1", "active"
		paid, _, _ := mapEvent(fixtureEvent(t, "invoice_paid_parent"))
		failed, _, _ := mapEvent(fixtureEvent(t, "invoice_payment_failed"))
		paid.EventAt, failed.EventAt = 1800500000, 1800400000 // the failure is older than the payment
		if err := applyInvoice(paid); err != nil {
			t.Fatal(err)
		}
		if err := applyInvoice(failed); err != nil {
			t.Fatal(err)
		}
		if r.heldStatus != "active" || r.heldInvoiceAt != 1800500000 {
			t.Fatalf("status %q invoice at %d", r.heldStatus, r.heldInvoiceAt)
		}
		// in order, the failure does count
		failed.EventAt = 1800600000
		if err := applyInvoice(failed); err != nil || r.heldStatus != "past_due" {
			t.Fatalf("err %v status %q", err, r.heldStatus)
		}
		// an invoice older than the last subscription event changes nothing either
		r.heldStatus, r.heldEventAt = "active", 1800700000
		if err := applyInvoice(failed); err != nil || r.heldStatus != "active" {
			t.Fatalf("err %v status %q", err, r.heldStatus)
		}
	})

	t.Run("planOf reads the plan columns", func(t *testing.T) {
		h := newFakeHost(t)
		end := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
		h.db[sqlPlanOf] = func(a []any) (string, int64, error) {
			return `{"tier":"pro","status":"active","interval":"month","period_end":"2027-02-01T00:00:00Z","cancel_at_period_end":true,"customer_id":"cus_test1","comp_tier":"","comp_until":null}`, 0, nil
		}
		p, err := planOf(5)
		if err != nil || p.Tier != "pro" || p.Status != "active" || !p.CancelAtEnd || p.PeriodEnd == nil || !p.PeriodEnd.Equal(end) || p.CompUntil != nil {
			t.Fatalf("plan %+v err %v", p, err)
		}
	})
}

func invoiceEvent(typ, status string, extra string) stripeEvent {
	obj := `{"id":"in_dues1","status":"` + status + `","currency":"eur","amount_due":48000,"amount_paid":0,` +
		`"collection_method":"send_invoice","billing_reason":"subscription_create","due_date":1802000000,` +
		`"subscription":"sub_dues1"` + extra + `}`
	return stripeEvent{ID: "evt_dues", Type: typ, Created: 1800000000, Data: struct {
		Object json.RawMessage `json:"object"`
	}{json.RawMessage(obj)}}
}

func TestInvoiceEvents(t *testing.T) {
	due := int64(1802000000)
	paidAt := int64(1800100000)
	for _, c := range []struct {
		typ, status, extra string
		pastDue, extend    bool
		want               invoicePatch
	}{
		{"invoice.finalized", "open", "", false, false,
			invoicePatch{ID: "in_dues1", Status: "open", Currency: "eur", Amount: 48000, DueAt: &due, First: true, SendInvoice: true}},
		{"invoice.paid", "paid", `,"amount_paid":48000,"status_transitions":{"paid_at":1800100000},"lines":{"data":[{"period":{"end":1830000000}}]}`, false, true,
			invoicePatch{ID: "in_dues1", Status: "paid", Currency: "eur", Amount: 48000, DueAt: &due, PaidAt: &paidAt, First: true, SendInvoice: true}},
		{"invoice.overdue", "open", "", true, false,
			invoicePatch{ID: "in_dues1", Status: "open", Currency: "eur", Amount: 48000, DueAt: &due, First: true, SendInvoice: true}},
		{"invoice.payment_failed", "open", "", false, false,
			invoicePatch{ID: "in_dues1", Status: "open", Currency: "eur", Amount: 48000, DueAt: &due, First: true, SendInvoice: true}},
		{"invoice.voided", "void", "", false, false,
			invoicePatch{ID: "in_dues1", Status: "void", Currency: "eur", Amount: 48000, DueAt: &due, First: true, SendInvoice: true}},
		{"invoice.marked_uncollectible", "uncollectible", "", false, false,
			invoicePatch{ID: "in_dues1", Status: "uncollectible", Currency: "eur", Amount: 48000, DueAt: &due, First: true, SendInvoice: true}},
	} {
		t.Run(c.typ, func(t *testing.T) {
			p, handled, err := mapEvent(invoiceEvent(c.typ, c.status, c.extra))
			if err != nil || !handled {
				t.Fatalf("handled %v err %v", handled, err)
			}
			if p.Match != "subscription" || p.SubscriptionID != "sub_dues1" || p.PastDue != c.pastDue || p.ExtendOnly != c.extend || (p.PeriodEnd != nil) != c.extend {
				t.Errorf("patch %+v", p)
			}
			if p.Invoice == nil || !reflect.DeepEqual(*p.Invoice, c.want) {
				t.Errorf("invoice %+v, want %+v", p.Invoice, c.want)
			}
			if !hookTypes[c.typ] {
				t.Errorf("%s is not in hookTypes", c.typ)
			}
		})
	}

	t.Run("a declined attempt on a card invoice is past due", func(t *testing.T) {
		ev := invoiceEvent("invoice.payment_failed", "open", "")
		ev.Data.Object = json.RawMessage(strings.Replace(string(ev.Data.Object), `"send_invoice"`, `"charge_automatically"`, 1))
		if p, handled, _ := mapEvent(ev); !handled || !p.PastDue {
			t.Errorf("handled %v %+v", handled, p)
		}
	})

	t.Run("the subscription id from the parent", func(t *testing.T) {
		ev := invoiceEvent("invoice.finalized", "open", "")
		ev.Data.Object = json.RawMessage(strings.Replace(string(ev.Data.Object), `"subscription":"sub_dues1"`, `"parent":{"subscription_details":{"subscription":"sub_dues1"}}`, 1))
		if p, handled, _ := mapEvent(ev); !handled || p.SubscriptionID != "sub_dues1" {
			t.Errorf("handled %v %+v", handled, p)
		}
	})

	t.Run("no subscription is not handled", func(t *testing.T) {
		ev := invoiceEvent("invoice.finalized", "open", "")
		ev.Data.Object = json.RawMessage(strings.Replace(string(ev.Data.Object), `"subscription":"sub_dues1"`, `"subscription":""`, 1))
		if _, handled, _ := mapEvent(ev); handled {
			t.Error("handled")
		}
	})

	t.Run("an unknown status or a bad id keeps the event but not the invoice", func(t *testing.T) {
		if p, handled, _ := mapEvent(invoiceEvent("invoice.finalized", "weird", "")); !handled || p.Invoice != nil {
			t.Errorf("status: handled %v %+v", handled, p.Invoice)
		}
		ev := invoiceEvent("invoice.finalized", "open", "")
		ev.Data.Object = json.RawMessage(strings.Replace(string(ev.Data.Object), `in_dues1`, `bad id`, 1))
		if p, handled, _ := mapEvent(ev); !handled || p.Invoice != nil {
			t.Errorf("id: handled %v %+v", handled, p.Invoice)
		}
	})

	t.Run("a card first invoice is not a send_invoice one", func(t *testing.T) {
		ev := invoiceEvent("invoice.paid", "paid", `,"amount_paid":900`)
		ev.Data.Object = json.RawMessage(strings.Replace(string(ev.Data.Object), `send_invoice`, `charge_automatically`, 1))
		p, _, _ := mapEvent(ev)
		if p.Invoice == nil || p.Invoice.SendInvoice || p.Invoice.Amount != 900 {
			t.Errorf("invoice %+v", p.Invoice)
		}
	})

	t.Run("the collection method of a subscription", func(t *testing.T) {
		for method, want := range map[string]string{"send_invoice": "invoice", "charge_automatically": "card", "": ""} {
			ev := fixtureEvent(t, "subscription_created")
			ev.Data.Object = json.RawMessage(strings.Replace(string(ev.Data.Object), `"metadata"`, `"collection_method":"`+method+`","metadata"`, 1))
			p, handled, err := mapEvent(ev)
			if err != nil || !handled || p.Collection != want {
				t.Errorf("%q: handled %v err %v collection %q", method, handled, err, p.Collection)
			}
		}
	})
}
