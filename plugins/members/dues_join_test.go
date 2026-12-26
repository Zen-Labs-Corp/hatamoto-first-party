package main

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	dueCustomerURL     = "POST " + stripeAPI + "/v1/customers"
	dueSubscriptionURL = "POST " + stripeAPI + "/v1/subscriptions"
)

// dueRig is a checkout rig with one signed-up member, an invoice tier and
// recorded writes. order lists the Stripe calls and the plan writes in the
// order they happened.
type dueRig struct {
	*checkoutRig
	order    []string
	prepared [][]any
	setPlans [][]any
	cleared  int
	invoices [][]any
	recomps  [][]any
	dl       deadline
}

func newDueRig(t *testing.T) *dueRig {
	t.Helper()
	r := &dueRig{checkoutRig: newCheckoutRig(t)}
	useClock(t, t0)
	r.m.members = append(r.m.members, &memberRow{ID: 1, Email: "ada@example.com", Status: "active", Created: t0})
	r.m.plans[1] = planState{}
	r.m.nextID = 1
	tr := r.tiers["pro"]
	tr.InvoiceAllowed = true
	r.tiers["pro"] = tr
	r.st.answer = func(c fetched) ([2]string, bool) {
		r.order = append(r.order, c.method+" "+strings.TrimPrefix(c.url, stripeAPI))
		switch c.method + " " + c.url {
		case dueCustomerURL:
			return [2]string{"200", `{"id":"cus_new1"}`}, true
		case dueSubscriptionURL:
			return [2]string{"200", `{"id":"sub_inv1","status":"active","current_period_end":1830297600,"latest_invoice":` +
				`{"id":"in_first1","status":"open","currency":"eur","amount_due":5000,"billing_reason":"subscription_create",` +
				`"collection_method":"send_invoice","due_date":1803000000,"hosted_invoice_url":"https://invoice.stripe.com/i/acct_1/test_1"}}`}, true
		}
		return [2]string{}, false
	}
	r.h.db[sqlPrepareInvoicePlan] = func(a []any) (string, int64, error) {
		r.order = append(r.order, "db prepare")
		r.prepared = append(r.prepared, a)
		return "", 1, nil
	}
	r.h.db[sqlSetInvoicePlan] = func(a []any) (string, int64, error) {
		r.order = append(r.order, "db set plan")
		r.setPlans = append(r.setPlans, a)
		return "", 1, nil
	}
	r.h.db[sqlClearInvoiceDue] = func([]any) (string, int64, error) { r.cleared++; return "", 1, nil }
	r.h.db[sqlUpsertInvoice] = func(a []any) (string, int64, error) { r.invoices = append(r.invoices, a); return "", 1, nil }
	r.h.db[sqlRecomputeInvoiceDue] = func(a []any) (string, int64, error) { r.recomps = append(r.recomps, a); return "", 1, nil }
	return r
}

func dueRequest() invoiceRequest {
	return invoiceRequest{Tier: "pro", Company: "Example Ltd", BillingEmail: "Accounts@Example.com", Line1: "1 Main Street", City: "Town",
		Postcode: "AB1 2CD", Country: "gb", TaxNumber: "gb 123 4567 89", From: "/"}
}

func (r *dueRig) join(t *testing.T, q invoiceRequest) (joinResult, error) {
	t.Helper()
	s, err := loadSettings()
	if err != nil {
		t.Fatal(err)
	}
	return startInvoicePlan(1, q, s, newDeadline(7*time.Second))
}

func (r *dueRig) stripeCount(call string) int {
	n := 0
	for _, o := range r.order {
		if o == call {
			n++
		}
	}
	return n
}

func TestStartInvoicePlan(t *testing.T) {
	r := newDueRig(t)
	res, err := r.join(t, dueRequest())
	if err != nil {
		t.Fatal(err)
	}
	if res.PeriodEnd == nil || res.PeriodEnd.Unix() != 1830297600 {
		t.Errorf("period end %v", res.PeriodEnd)
	}
	// The customer and the provisional due date are stored before the subscription call.
	want := []string{"POST /v1/customers", "db prepare", "POST /v1/subscriptions", "db set plan"}
	if strings.Join(r.order, ",") != strings.Join(want, ",") {
		t.Fatalf("order %v, want %v", r.order, want)
	}
	if got := r.prepared[0]; got[1] != "cus_new1" || got[2] != "Example Ltd" || got[3] != timeArg(t0.AddDate(0, 0, 30)) {
		t.Errorf("prepare args %v", got)
	}
	var cust, sub fetched
	for _, c := range r.st.calls {
		switch c.method + " " + c.url {
		case dueCustomerURL:
			cust = c
		case dueSubscriptionURL:
			sub = c
		}
	}
	cf := cust.form()
	for k, v := range map[string]string{"name": "Example Ltd", "email": "accounts@example.com", "address[line1]": "1 Main Street",
		"address[city]": "Town", "address[postal_code]": "AB1 2CD", "address[country]": "GB", "tax_id_data[0][type]": "gb_vat", "tax_id_data[0][value]": "GB123456789"} {
		if cf.Get(k) != v {
			t.Errorf("customer %s = %q, want %q", k, cf.Get(k), v)
		}
	}
	sf := sub.form()
	for k, v := range map[string]string{"customer": "cus_new1", "items[0][price]": "price_y1", "collection_method": "send_invoice",
		"days_until_due": "30", "metadata[hm_tier]": "pro", "expand[]": "latest_invoice", "trial_period_days": "14"} {
		if sf.Get(k) != v {
			t.Errorf("subscription %s = %q, want %q", k, sf.Get(k), v)
		}
	}
	if sf.Has("payment_settings[payment_method_types][]") || sf.Has("automatic_tax[enabled]") {
		t.Errorf("subscription form %v", sf)
	}
	if cust.headers["Idempotency-Key"] == "" || sub.headers["Idempotency-Key"] == "" {
		t.Error("no idempotency key")
	}
	if got := r.setPlans[0]; got[1] != "sub_inv1" || got[2] != "pro" || got[3] != "active" {
		t.Errorf("plan args %v", got)
	}
	// The first invoice is recorded with the policy of the settings.
	if len(r.invoices) != 1 || r.invoices[0][0] != "in_first1" || r.invoices[0][3] != true || r.invoices[0][4] != float64(5000) {
		t.Fatalf("invoice rows %v", r.invoices)
	}
	if len(r.recomps) != 1 || r.recomps[0][1] != "until_due" {
		t.Errorf("recompute %v", r.recomps)
	}
	if len(r.h.mails) != 1 {
		t.Fatalf("%d mails", len(r.h.mails))
	}
	text := r.h.mails[0]["text"].(string)
	for _, w := range []string{"EUR 50.00", "https://invoice.stripe.com/i/acct_1/test_1"} {
		if !strings.Contains(text, w) {
			t.Errorf("mail lacks %q:\n%s", w, text)
		}
	}
	if to := r.h.mails[0]["to"].([]any); to[0] != "ada@example.com" {
		t.Errorf("mail to %v: the sign-in address, not the billing address", to)
	}
	// Billing details reach Stripe only: no database argument or log line holds them.
	for _, c := range r.h.dbCalls() {
		for _, a := range c.args {
			if s, ok := a.(string); ok && (strings.Contains(s, "accounts@") || strings.Contains(s, "1 Main Street") || strings.Contains(s, "123456789")) {
				t.Errorf("database argument holds a billing detail: %q", s)
			}
		}
	}
	assertNoSecrets(t, r.h.logs, testStripeKey, "123456789", "Main Street")
}

func TestStartInvoicePlanRefusals(t *testing.T) {
	cases := []struct {
		name string
		edit func(r *dueRig, q *invoiceRequest)
		want error
	}{
		{"tier not open to invoices", func(r *dueRig, q *invoiceRequest) {
			tr := r.tiers["pro"]
			tr.InvoiceAllowed = false
			r.tiers["pro"] = tr
		}, errInvoiceTier},
		{"archived tier", func(r *dueRig, q *invoiceRequest) {
			tr := r.tiers["pro"]
			tr.Archived = true
			r.tiers["pro"] = tr
		}, errInvoiceTier},
		{"annual price not synced", func(r *dueRig, q *invoiceRequest) {
			tr := r.tiers["pro"]
			tr.AnnualPriceAmount = i64(1)
			r.tiers["pro"] = tr
		}, errInvoiceTier},
		{"unknown tier", func(r *dueRig, q *invoiceRequest) { q.Tier = "nope" }, errInvoiceTier},
		{"monthly only tier", func(r *dueRig, q *invoiceRequest) { q.Tier = "founding" }, errInvoiceTier},
		{"missing address", func(r *dueRig, q *invoiceRequest) { q.Line1 = "" }, errFields},
		{"unknown country", func(r *dueRig, q *invoiceRequest) { q.Country = "ZZ" }, errFields},
		{"bad billing email", func(r *dueRig, q *invoiceRequest) { q.BillingEmail = "nope" }, errFields},
		{"live subscription", func(r *dueRig, q *invoiceRequest) {
			end := t0.AddDate(0, 6, 0)
			r.m.plans[1] = planState{Status: "active", PeriodEnd: &end}
		}, errHasPlan},
		{"invoice plan that is owed is live", func(r *dueRig, q *invoiceRequest) {
			end, due := t0.AddDate(0, 6, 0), time.Unix(0, 0)
			r.m.plans[1] = planState{Status: "active", PeriodEnd: &end, InvoiceDueAt: &due}
		}, errHasPlan},
		{"canceled plan that still runs", func(r *dueRig, q *invoiceRequest) {
			end := t0.AddDate(0, 0, 10)
			r.m.plans[1] = planState{Status: "canceled", PeriodEnd: &end}
		}, errPlanRuns},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newDueRig(t)
			q := dueRequest()
			c.edit(r, &q)
			if _, err := r.join(t, q); !errors.Is(err, c.want) {
				t.Fatalf("err %v, want %v", err, c.want)
			}
			if len(r.st.calls) != 0 || len(r.order) != 0 {
				t.Errorf("a refused request reached Stripe or the plan: %v", r.order)
			}
		})
	}

	t.Run("tier full", func(t *testing.T) {
		r := newDueRig(t)
		cap1 := 1
		tr := r.tiers["pro"]
		tr.FoundingCap = &cap1
		r.tiers["pro"] = tr
		r.taken = 1
		if _, err := r.join(t, dueRequest()); !errors.Is(err, errTierFull) || len(r.st.calls) != 0 {
			t.Fatalf("err %v, %d calls", err, len(r.st.calls))
		}
	})

	t.Run("the client's amount and price are not read", func(t *testing.T) {
		// invoiceRequest has no price or amount field; the price comes from the tier row.
		r := newDueRig(t)
		if _, err := r.join(t, dueRequest()); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(r.st.calls[len(r.st.calls)-1].body, "price_attacker") {
			t.Error("price from outside")
		}
	})
}

func TestStartInvoicePlanTaxNumberRefused(t *testing.T) {
	r := newDueRig(t)
	r.st.answer = func(c fetched) ([2]string, bool) {
		r.order = append(r.order, c.method+" "+strings.TrimPrefix(c.url, stripeAPI))
		return [2]string{"400", `{"error":{"message":"Invalid value"}}`}, true
	}
	if _, err := r.join(t, dueRequest()); !errors.Is(err, errTaxID) {
		t.Fatalf("err %v", err)
	}
	if r.stripeCount("POST /v1/subscriptions") != 0 || len(r.prepared) != 0 {
		t.Errorf("a refused tax number went on: %v", r.order)
	}
	// Without a tax number the same refusal is a plain provider error.
	r = newDueRig(t)
	r.st.answer = func(c fetched) ([2]string, bool) { return [2]string{"400", `{}`}, true }
	q := dueRequest()
	q.TaxNumber = ""
	if _, err := r.join(t, q); !errors.Is(err, errProviderRefused) {
		t.Fatalf("err %v", err)
	}
}

func TestStartInvoicePlanKnownCustomer(t *testing.T) {
	r := newDueRig(t)
	r.m.plans[1] = planState{CustomerID: "cus_old1"}
	q := dueRequest()
	q.Country, q.TaxNumber = "US", "12-3456789"
	r.st.answers["POST "+stripeAPI+"/v1/customers/cus_old1"] = [2]string{"200", `{"id":"cus_old1"}`}
	if _, err := r.join(t, q); err != nil {
		t.Fatal(err)
	}
	if r.stripeCount("POST /v1/customers") != 0 || r.stripeCount("POST /v1/customers/cus_old1") != 1 {
		t.Fatalf("order %v", r.order)
	}
	// A country without a Stripe type keeps the number as metadata.
	var upd url.Values
	for _, c := range r.st.calls {
		if strings.HasSuffix(c.url, "/v1/customers/cus_old1") {
			upd = c.form()
		}
	}
	if upd.Get("metadata[tax_id]") != "123456789" || upd.Has("tax_id_data[0][type]") {
		t.Errorf("customer update %v", upd)
	}
	if r.prepared[0][1] != "cus_old1" {
		t.Errorf("prepare %v", r.prepared[0])
	}
}

func TestStartInvoicePlanFirstAccessNone(t *testing.T) {
	r := newDueRig(t)
	r.h.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `","invoice_first_access":"none","invoice_days_until_due":14}`
	if _, err := r.join(t, dueRequest()); err != nil {
		t.Fatal(err)
	}
	if r.prepared[0][3] != timeArg(time.Unix(0, 0)) {
		t.Errorf("provisional due %v, want the epoch", r.prepared[0][3])
	}
	if r.recomps[0][1] != "none" {
		t.Errorf("recompute %v", r.recomps[0])
	}
	for _, c := range r.st.calls {
		if strings.HasSuffix(c.url, "/v1/subscriptions") && c.form().Get("days_until_due") != "14" {
			t.Errorf("days_until_due %q", c.form().Get("days_until_due"))
		}
	}
}

func TestStartInvoicePlanSubscriptionFails(t *testing.T) {
	r := newDueRig(t)
	inner := r.st.answer
	r.st.answer = func(c fetched) ([2]string, bool) {
		if c.url == stripeAPI+"/v1/subscriptions" {
			return [2]string{"402", `{}`}, true
		}
		return inner(c)
	}
	if _, err := r.join(t, dueRequest()); !errors.Is(err, errProviderRefused) {
		t.Fatalf("err %v", err)
	}
	if r.cleared != 1 || len(r.setPlans) != 0 || len(r.h.mails) != 0 {
		t.Errorf("cleared %d, plans %d, mails %d", r.cleared, len(r.setPlans), len(r.h.mails))
	}
}

func TestStartInvoicePlanDraftInvoiceKeepsProvisionalDue(t *testing.T) {
	r := newDueRig(t)
	inner := r.st.answer
	r.st.answer = func(c fetched) ([2]string, bool) {
		if c.url == stripeAPI+"/v1/subscriptions" {
			return [2]string{"200", `{"id":"sub_inv1","status":"active","latest_invoice":"in_first1"}`}, true
		}
		return inner(c)
	}
	if _, err := r.join(t, dueRequest()); err != nil {
		t.Fatal(err)
	}
	if len(r.invoices) != 0 || len(r.setPlans) != 1 {
		t.Errorf("invoices %d, plans %d", len(r.invoices), len(r.setPlans))
	}
}

func TestInvoicePlanFreeFirstInvoiceSendsNoMail(t *testing.T) {
	r := newDueRig(t)
	inner := r.st.answer
	r.st.answer = func(c fetched) ([2]string, bool) {
		if c.url == stripeAPI+"/v1/subscriptions" {
			return [2]string{"200", `{"id":"sub_inv1","status":"active","latest_invoice":` +
				`{"id":"in_first1","status":"paid","currency":"eur","amount_due":0,"amount_paid":0,"billing_reason":"subscription_create",` +
				`"collection_method":"send_invoice","hosted_invoice_url":"https://invoice.stripe.com/i/acct_1/test_1"}}`}, true
		}
		return inner(c)
	}
	if _, err := r.join(t, dueRequest()); err != nil {
		t.Fatal(err)
	}
	if len(r.h.mails) != 0 {
		t.Errorf("%d mails for a 0 invoice", len(r.h.mails))
	}
}

func TestInvoicePlanRenewalDate(t *testing.T) {
	m, d := 9, 1
	anchor := strconv.FormatInt(utc(2027, 9, 1, 0).Unix(), 10)
	for _, tc := range []struct {
		name  string
		first string
		want  map[string]string
		none  []string
	}{
		{"prorate", "", map[string]string{"billing_cycle_anchor": anchor, "proration_behavior": "create_prorations"}, []string{"add_invoice_items[0][quantity]"}},
		{"full", "full", map[string]string{"billing_cycle_anchor": anchor, "proration_behavior": "none", "add_invoice_items[0][price_data][currency]": "eur",
			"add_invoice_items[0][price_data][product]": "prod_pro", "add_invoice_items[0][price_data][unit_amount]": "5000", "add_invoice_items[0][quantity]": "1"}, nil},
	} {
		r := newDueRig(t)
		tr := r.tiers["pro"]
		tr.RenewsMonth, tr.RenewsDay, tr.ProductID = &m, &d, "prod_pro"
		r.tiers["pro"] = tr
		if tc.first != "" {
			r.h.settings = `{"stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `","first_payment":"` + tc.first + `"}`
		}
		if _, err := r.join(t, dueRequest()); err != nil {
			t.Fatal(err)
		}
		var sf url.Values
		for _, c := range r.st.calls {
			if c.method+" "+c.url == dueSubscriptionURL {
				sf = c.form()
			}
		}
		checkKeys(t, sf, tc.want, append(tc.none, "trial_period_days")...)
	}
}

func TestInvoicePlanKeyFollowsParams(t *testing.T) {
	m, d := 9, 1
	keyAt := func(at time.Time, dated bool) string {
		r := newDueRig(t)
		if dated {
			tr := r.tiers["pro"]
			tr.RenewsMonth, tr.RenewsDay = &m, &d
			r.tiers["pro"] = tr
		}
		useClock(t, at)
		if _, err := r.join(t, dueRequest()); err != nil {
			t.Fatal(err)
		}
		for _, c := range r.st.calls {
			if c.method+" "+c.url == dueSubscriptionURL {
				return c.headers["Idempotency-Key"]
			}
		}
		t.Fatal("no subscription call")
		return ""
	}
	// Either side of the 14-day boundary the proration differs.
	if a, b := keyAt(utc(2027, 8, 10, 10), true), keyAt(utc(2027, 8, 20, 10), true); a == b {
		t.Errorf("same key %q for different parameters", a)
	}
	if got, want := keyAt(t0, false), idemKey("inv", "1", "pro", "cus_new1"); got != want {
		t.Errorf("undated key %q, want %q", got, want)
	}
}

func TestSetCancelAtRejectsBadID(t *testing.T) {
	newStripeHookRig(t)
	f := useStripe(t)
	if err := setCancelAt("sub_1/../x", 1900000000); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 0 {
		t.Errorf("%d calls for a bad id", len(f.calls))
	}
}

func TestInvoicePlanUndatedNoAnchor(t *testing.T) {
	r := newDueRig(t)
	if _, err := r.join(t, dueRequest()); err != nil {
		t.Fatal(err)
	}
	for _, c := range r.st.calls {
		if c.method+" "+c.url == dueSubscriptionURL {
			checkKeys(t, c.form(), map[string]string{"trial_period_days": "14"}, "billing_cycle_anchor", "proration_behavior", "add_invoice_items[0][quantity]")
		}
	}
}
