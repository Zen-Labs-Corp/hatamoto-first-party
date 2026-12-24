package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

type offerSyncRig struct {
	h      *fakeHost
	st     *stripeFake
	writes map[string][][]any
}

func newOfferSyncRig(t *testing.T) *offerSyncRig {
	t.Helper()
	r := &offerSyncRig{h: newFakeHost(t), writes: map[string][][]any{}}
	r.st = useStripe(t)
	useClock(t, time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC))
	for _, sql := range []string{sqlOfferSetProduct, sqlOfferSetPrice, sqlOfferMarkSynced} {
		r.h.db[sql] = func(a []any) (string, int64, error) {
			r.writes[sql] = append(r.writes[sql], a)
			return "", 1, nil
		}
	}
	r.st.answers["POST "+stripeAPI+"/v1/products"] = [2]string{"200", `{"id":"prod_new"}`}
	r.st.answers["POST "+stripeAPI+"/v1/prices"] = [2]string{"200", `{"id":"price_new"}`}
	r.st.answers["POST "+stripeAPI+"/v1/products/prod_old"] = [2]string{"200", `{"id":"prod_old"}`}
	r.st.answers["POST "+stripeAPI+"/v1/prices/price_old"] = [2]string{"200", `{"id":"price_old"}`}
	return r
}

func (r *offerSyncRig) paths() []string {
	var out []string
	for _, c := range r.st.calls {
		out = append(out, c.method+" "+strings.TrimPrefix(c.url, stripeAPI))
	}
	return out
}

func TestSyncOffer(t *testing.T) {
	t.Run("a new offer gets a product and a price", func(t *testing.T) {
		r := newOfferSyncRig(t)
		o := offer{ID: 7, Kind: "course", Title: "Basics", Courses: []int64{4}, Amount: 8900, Currency: "EUR", Open: true}
		res, err := syncOffer(withStripe(), o, deadline{})
		if err != nil || !res.Synced || strings.Join(res.Created, ",") != "product,price" {
			t.Fatalf("%+v %v", res, err)
		}
		if got := strings.Join(r.paths(), "|"); got != "POST /v1/products|POST /v1/prices" {
			t.Fatalf("calls %s", got)
		}
		prod, price := r.st.calls[0], r.st.calls[1]
		if f := prod.form(); f.Get("name") != "Basics" || f.Get("metadata[hm_course_offer]") != "7" {
			t.Errorf("product form %v", f)
		}
		f := price.form()
		if f.Get("product") != "prod_new" || f.Get("unit_amount") != "8900" || f.Get("currency") != "eur" || f.Get("metadata[hm_course_offer]") != "7" || f.Get("recurring[interval]") != "" {
			t.Errorf("price form %v", f)
		}
		if k := prod.headers["Idempotency-Key"]; k != "hm-course-product-7" {
			t.Errorf("product key %q", k)
		}
		if k := price.headers["Idempotency-Key"]; !strings.HasPrefix(k, "hm-course-price-7-8900-EUR") {
			t.Errorf("price key %q", k)
		}
		if w := r.writes[sqlOfferSetProduct]; len(w) != 1 || w[0][1] != "prod_new" {
			t.Errorf("product write %v", w)
		}
		if w := r.writes[sqlOfferSetPrice]; len(w) != 1 || w[0][1] != "price_new" || argInt(w[0], 2) != 8900 || w[0][3] != "EUR" {
			t.Errorf("price write %v", w)
		}
	})
	t.Run("a changed amount is a new price and the old one is archived", func(t *testing.T) {
		r := newOfferSyncRig(t)
		old := int64(8900)
		o := offer{ID: 7, Title: "Basics", Amount: 9900, Currency: "EUR", ProductID: "prod_old", PriceID: "price_old", PriceAmount: &old, PriceCurrency: "EUR"}
		res, err := syncOffer(withStripe(), o, deadline{})
		if err != nil || !res.Synced || strings.Join(res.Created, ",") != "price" {
			t.Fatalf("%+v %v", res, err)
		}
		if got := strings.Join(r.paths(), "|"); got != "POST /v1/products/prod_old|POST /v1/prices|POST /v1/prices/price_old" {
			t.Fatalf("calls %s", got)
		}
		if r.st.calls[2].form().Get("active") != "false" || !strings.HasPrefix(r.st.calls[2].headers["Idempotency-Key"], "hm-course-price-") {
			t.Errorf("archive %+v", r.st.calls[2])
		}
		if r.st.calls[1].form().Get("unit_amount") != "9900" {
			t.Errorf("price form %v", r.st.calls[1].form())
		}
	})
	t.Run("the same amount makes no price", func(t *testing.T) {
		r := newOfferSyncRig(t)
		n := int64(8900)
		o := offer{ID: 7, Title: "Basics", Amount: 8900, Currency: "EUR", ProductID: "prod_old", PriceID: "price_old", PriceAmount: &n, PriceCurrency: "EUR"}
		res, err := syncOffer(withStripe(), o, deadline{})
		if err != nil || !res.Synced || len(res.Created) != 0 {
			t.Fatalf("%+v %v", res, err)
		}
		if got := strings.Join(r.paths(), "|"); got != "POST /v1/products/prod_old" {
			t.Errorf("calls %s", got)
		}
		if len(r.writes[sqlOfferSetPrice]) != 0 || len(r.writes[sqlOfferMarkSynced]) != 1 {
			t.Errorf("writes %v", r.writes)
		}
	})
	t.Run("a currency change is a new price", func(t *testing.T) {
		r := newOfferSyncRig(t)
		n := int64(8900)
		o := offer{ID: 7, Title: "Basics", Amount: 8900, Currency: "USD", ProductID: "prod_old", PriceID: "price_old", PriceAmount: &n, PriceCurrency: "EUR"}
		if _, err := syncOffer(withStripe(), o, deadline{}); err != nil || r.st.calls[1].form().Get("currency") != "usd" {
			t.Fatalf("%v %v", err, r.paths())
		}
	})
	t.Run("a short deadline asks to run again", func(t *testing.T) {
		r := newOfferSyncRig(t)
		res, err := syncOffer(withStripe(), offer{ID: 7, Title: "Basics", Amount: 100, Currency: "EUR"}, deadline(now().Add(time.Second)))
		if err != nil || res.Reason != "again" || res.Synced || len(r.st.calls) != 0 {
			t.Errorf("%+v %v %v", res, err, r.paths())
		}
	})
}

func TestRunOfferSync(t *testing.T) {
	o := offer{ID: 7, Title: "Basics", Amount: 8900, Currency: "EUR"}
	t.Run("free offers make no call", func(t *testing.T) {
		r := newOfferSyncRig(t)
		if res := runOfferSync(withStripe(), offer{ID: 7, Title: "Basics", Currency: "EUR"}); res.Reason != "free" || len(r.st.calls) != 0 {
			t.Errorf("%+v", res)
		}
	})
	t.Run("not configured makes no call", func(t *testing.T) {
		r := newOfferSyncRig(t)
		if res := runOfferSync(settings{}, o); res.Reason != "not_configured" || len(r.st.calls) != 0 {
			t.Errorf("%+v", res)
		}
	})
	for status, reason := range map[string]string{"402": "refused", "503": "down"} {
		t.Run("stripe "+status, func(t *testing.T) {
			r := newOfferSyncRig(t)
			r.st.answers["POST "+stripeAPI+"/v1/products"] = [2]string{status, `{"error":"` + testStripeKey + `"}`}
			if res := runOfferSync(withStripe(), o); res.Reason != reason || res.Synced {
				t.Errorf("%+v", res)
			}
			assertNoSecrets(t, r.h.logs, testStripeKey, testStripeSecret)
		})
	}
	t.Run("a network error is down", func(t *testing.T) {
		r := newOfferSyncRig(t)
		r.st.netErr = errors.New("net")
		if res := runOfferSync(withStripe(), o); res.Reason != "down" {
			t.Errorf("%+v", res)
		}
	})
}

func TestCourseIdemKey(t *testing.T) {
	if got := courseIdem("price", "7", "8900"); got != "hm-course-price-7-8900" {
		t.Errorf("key %q", got)
	}
	long := courseIdem("price", strings.Repeat("x", 300))
	if len(long) > maxIdemKey || !strings.HasPrefix(long, "hm-course-price-") || long == courseIdem("price", strings.Repeat("x", 301)) {
		t.Errorf("long key %q", long)
	}
}

func TestOfferSyncRoute(t *testing.T) {
	rig := newOfferRig(t, `{"stripe_secret_key":"`+testStripeKey+`","stripe_webhook_secret":"`+testStripeSecret+`"}`)
	st := useStripe(t)
	st.answers["POST "+stripeAPI+"/v1/products"] = [2]string{"200", `{"id":"prod_new"}`}
	st.answers["POST "+stripeAPI+"/v1/prices"] = [2]string{"200", `{"id":"price_new"}`}
	rig.h.db[sqlOfferSetProduct] = func([]any) (string, int64, error) { return "", 1, nil }
	rig.h.db[sqlOfferSetPrice] = func([]any) (string, int64, error) { return "", 1, nil }
	route := func(u *sdk.HTTPUser, id string) (int, map[string]any) {
		return adminCall(t, "POST", "/admin/courses/offers/{id}/sync", map[string]string{"id": id}, u, nil, "")
	}
	if code, _ := route(asEditor, "7"); code != 403 || len(st.calls) != 0 {
		t.Errorf("editor: %d", code)
	}
	if code, _ := route(asOwner, "8"); code != 404 || len(st.calls) != 0 {
		t.Errorf("unknown: %d", code)
	}
	code, out := route(asOwner, "7")
	sync, _ := out["sync"].(map[string]any)
	if code != 200 || sync["synced"] != true || len(st.calls) != 2 {
		t.Fatalf("%d %v %d calls", code, out, len(st.calls))
	}
}

func TestSaveOfferSyncs(t *testing.T) {
	t.Run("a failed sync still saves the offer", func(t *testing.T) {
		rig := newOfferRig(t, `{"stripe_secret_key":"`+testStripeKey+`","stripe_webhook_secret":"`+testStripeSecret+`"}`)
		st := useStripe(t)
		st.answers["POST "+stripeAPI+"/v1/products"] = [2]string{"503", `{}`}
		code, out := callCourse(t, "POST", "/admin/courses/offers", asOwner, nil, `{"kind":"course","courses":[4],"amount":"89","open":true}`)
		sync, _ := out["sync"].(map[string]any)
		if code != 200 || len(rig.inserted) != 1 || sync["reason"] != "down" {
			t.Fatalf("%d %v", code, out)
		}
	})
	t.Run("a free offer is not synced", func(t *testing.T) {
		rig := newOfferRig(t, `{"stripe_secret_key":"`+testStripeKey+`","stripe_webhook_secret":"`+testStripeSecret+`"}`)
		rig.stored = strings.Replace(rig.stored, `"amount":8900`, `"amount":0`, 1)
		st := useStripe(t)
		_, out := callCourse(t, "POST", "/admin/courses/offers", asOwner, nil, `{"kind":"course","courses":[4],"amount":"0","open":true}`)
		if sync, _ := out["sync"].(map[string]any); sync["reason"] != "free" || len(st.calls) != 0 {
			t.Errorf("%v", out)
		}
	})
}

func TestOfferSyncSQLGuardWords(t *testing.T) {
	for _, s := range []string{sqlOfferSetProduct, sqlOfferSetPrice, sqlOfferMarkSynced} {
		assertGuardWords(t, s)
	}
}
