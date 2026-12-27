package main

import (
	"strconv"
	"strings"
	"testing"
)

const subURL = stripeAPI + "/v1/subscriptions/sub_live1"

// quantityRig is member 1 on a live plan of the given tier, with Stripe
// answering the subscription read and update.
type quantityRig struct {
	*personRig
	st *stripeFake
}

type personRig struct {
	h       *fakeHost
	m       *model
	cookies map[string]string
	csrf    string
}

func newQuantityRig(t *testing.T, tierSlug string, stripeQuantity string) *quantityRig {
	t.Helper()
	h, m, cookies, csrf := personSetup(t)
	h.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `"}`
	r := &quantityRig{personRig: &personRig{h, m, cookies, csrf}, st: useStripe(t)}
	m.plans[1] = planState{Tier: tierSlug, Status: "active"}
	m.subs[1] = "sub_live1"
	r.st.answers["GET "+subURL] = [2]string{"200", `{"items":{"data":[{"id":"si_1","quantity":` + stripeQuantity + `}]}}`}
	r.st.answers["POST "+subURL] = [2]string{"200", `{"id":"sub_live1"}`}
	return r
}

func (r *quantityRig) posts() []fetched {
	var out []fetched
	for _, c := range r.st.calls {
		if c.method == "POST" {
			out = append(out, c)
		}
	}
	return out
}

func (r *quantityRig) add(name string) int {
	return post("/prefs", personForm(r.csrf, "add", "household", "kids", "name", name, "dob", "2016-07-08", "parental", "1"), r.cookies).Status
}

func TestQuantityAddRaisesTheLivePlan(t *testing.T) {
	r := newQuantityRig(t, "kids", "2")
	_, _ = addPerson(1, "A", nil, ptr64(8), false)
	_, _ = addPerson(1, "B", nil, ptr64(8), false)
	if st := r.add("C"); st != 303 {
		t.Fatalf("add: %d", st)
	}
	posts := r.posts()
	if len(posts) != 1 {
		t.Fatalf("%d Stripe updates", len(posts))
	}
	f := posts[0].form()
	if f.Get("items[0][id]") != "si_1" || f.Get("items[0][quantity]") != "3" || f.Get("proration_behavior") != "create_prorations" {
		t.Errorf("update = %v", f)
	}
	if posts[0].headers["Idempotency-Key"] == "" || len(r.m.people) != 3 {
		t.Errorf("headers %v, %d people", posts[0].headers, len(r.m.people))
	}
}

func TestQuantityStripeFailureKeepsNoPerson(t *testing.T) {
	r := newQuantityRig(t, "kids", "1")
	_, _ = addPerson(1, "A", nil, ptr64(8), false)
	r.st.answers["POST "+subURL] = [2]string{"500", `{}`}
	if st := r.add("B"); st != 503 {
		t.Fatalf("add: %d", st)
	}
	if len(r.m.people) != 1 {
		t.Errorf("%d people kept", len(r.m.people))
	}
	for _, l := range r.h.logs {
		if strings.Contains(l, testStripeKey) {
			t.Errorf("log holds the key: %q", l)
		}
	}
}

func TestQuantityRemoveLowersThenDeletes(t *testing.T) {
	r := newQuantityRig(t, "kids", "3")
	a, _ := addPerson(1, "A", nil, ptr64(8), false)
	_, _ = addPerson(1, "B", nil, ptr64(8), false)
	_, _ = addPerson(1, "C", nil, ptr64(8), false)
	res := post("/prefs", personForm(r.csrf, "remove", "id", itoa(a), "household", "kids"), r.cookies)
	if res.Status != 303 || len(r.m.people) != 2 {
		t.Fatalf("remove: %d, %d people", res.Status, len(r.m.people))
	}
	if posts := r.posts(); len(posts) != 1 || posts[0].form().Get("items[0][quantity]") != "2" {
		t.Errorf("updates = %v", r.posts())
	}

	// A Stripe failure leaves the person in place.
	r.st.answers["GET "+subURL] = [2]string{"200", `{"items":{"data":[{"id":"si_1","quantity":2}]}}`}
	r.st.answers["POST "+subURL] = [2]string{"500", `{}`}
	b := r.m.people[0].ID
	if res := post("/prefs", personForm(r.csrf, "remove", "id", itoa(b)), r.cookies); res.Status != 503 || len(r.m.people) != 2 {
		t.Errorf("failed remove: %d, %d people", res.Status, len(r.m.people))
	}
}

func TestQuantityLastPersonOfLivePlanStays(t *testing.T) {
	r := newQuantityRig(t, "kids", "1")
	a, _ := addPerson(1, "A", nil, ptr64(8), false)
	res := post("/prefs", personForm(r.csrf, "remove", "id", itoa(a), "household", "kids"), r.cookies)
	if res.Status != 303 || !strings.Contains(loc(res), "e=last") || len(r.m.people) != 1 || len(r.st.calls) != 0 {
		t.Errorf("%d %q, %d people, %d Stripe calls", res.Status, loc(res), len(r.m.people), len(r.st.calls))
	}
}

func TestQuantityNoStripeCallWhenNotNeeded(t *testing.T) {
	for name, set := range map[string]func(r *quantityRig){
		"family tier":     func(r *quantityRig) { r.m.plans[1] = planState{Tier: "family", Status: "active"} },
		"single tier":     func(r *quantityRig) { r.m.plans[1] = planState{Tier: "solo", Status: "active"} },
		"canceled plan":   func(r *quantityRig) { r.m.plans[1] = planState{Tier: "kids", Status: "canceled"} },
		"no plan":         func(r *quantityRig) { r.m.plans[1] = planState{} },
		"no subscription": func(r *quantityRig) { r.m.subs[1] = "" },
		"comp only":       func(r *quantityRig) { r.m.plans[1] = planState{CompTier: "kids"} },
		"quantity matches": func(r *quantityRig) {
			r.st.answers["GET "+subURL] = [2]string{"200", `{"items":{"data":[{"id":"si_1","quantity":1}]}}`}
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newQuantityRig(t, "kids", "9")
			set(r)
			if st := r.add("A"); st != 303 || len(r.m.people) != 1 {
				t.Fatalf("add: %d, %d people", st, len(r.m.people))
			}
			if len(r.posts()) != 0 {
				t.Errorf("a Stripe update was made: %v", r.posts())
			}
			if name != "quantity matches" && len(r.st.calls) != 0 {
				t.Errorf("Stripe calls: %d", len(r.st.calls))
			}
		})
	}
}

func TestQuantitySQLGuardWords(t *testing.T) {
	assertGuardWords(t, sqlSubscriptionOf)
}

// People added between Checkout creation and payment are billed once the
// webhook makes the plan live.
func TestQuantityReconciledWhenCheckoutCompletes(t *testing.T) {
	r := newQuantityRig(t, "kids", "1") // Checkout was created for one person
	_, _ = addPerson(1, "A", nil, ptr64(8), false)
	_, _ = addPerson(1, "B", nil, ptr64(8), false)
	_, _ = addPerson(1, "C", nil, ptr64(8), false)
	seen := map[string]bool{}
	r.h.db[sqlEventSeen] = func(a []any) (string, int64, error) { return strconv.FormatBool(seen[argStr(a, 0)]), 0, nil }
	r.h.db[sqlRecordEvent] = func(a []any) (string, int64, error) { seen[argStr(a, 0)] = true; return "", 1, nil }
	r.h.db[sqlSetCheckoutPlan] = func([]any) (string, int64, error) { return "", 1, nil }
	body := `{"id":"evt_q1","type":"checkout.session.completed","created":1,"data":{"object":{"id":"cs_q1","mode":"subscription",` +
		`"customer":"cus_x","subscription":"sub_live1","payment_status":"paid","client_reference_id":"1",` +
		`"customer_details":{"email":"ada@example.com"},"metadata":{"hm_tier":"kids","hm_interval":"month"}}}}`
	if status, out := postHook(t, signedHook(body)); status != 200 {
		t.Fatalf("%d %s", status, out)
	}
	posts := r.posts()
	if len(posts) != 1 || posts[0].form().Get("items[0][quantity]") != "3" {
		t.Fatalf("updates = %+v", posts)
	}
}

// A Stripe refusal of the quantity update never fails the webhook.
func TestQuantityRefusalDoesNotFailCheckoutWebhook(t *testing.T) {
	r := newQuantityRig(t, "kids", "1")
	_, _ = addPerson(1, "A", nil, ptr64(8), false)
	_, _ = addPerson(1, "B", nil, ptr64(8), false)
	r.st.answers["POST "+subURL] = [2]string{"403", `{}`}
	seen := map[string]bool{}
	r.h.db[sqlEventSeen] = func(a []any) (string, int64, error) { return strconv.FormatBool(seen[argStr(a, 0)]), 0, nil }
	r.h.db[sqlRecordEvent] = func(a []any) (string, int64, error) { seen[argStr(a, 0)] = true; return "", 1, nil }
	r.h.db[sqlSetCheckoutPlan] = func([]any) (string, int64, error) { return "", 1, nil }
	body := `{"id":"evt_q2","type":"checkout.session.completed","created":1,"data":{"object":{"id":"cs_q2","mode":"subscription",` +
		`"customer":"cus_x","subscription":"sub_live1","payment_status":"paid","client_reference_id":"1",` +
		`"customer_details":{"email":"ada@example.com"},"metadata":{"hm_tier":"kids","hm_interval":"month"}}}}`
	if status, out := postHook(t, signedHook(body)); status != 200 {
		t.Fatalf("%d %s", status, out)
	}
	if len(r.posts()) != 1 {
		t.Fatalf("updates = %+v", r.posts())
	}
}
