package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

type offerRig struct {
	*courseAdmin
	inserted [][]any
	updated  [][]any
	clash    int
	stored   string
}

func newOfferRig(t *testing.T, cfg string) *offerRig {
	t.Helper()
	a := newCourseAdmin(t, cfg, true)
	r := &offerRig{courseAdmin: a}
	r.stored = `[{"id":7,"kind":"course","title":"Basics","courses":[4],"course_titles":["Basics"],"amount":8900,"currency":"EUR","open":true,` +
		`"stripe_product_id":"","stripe_price_id":"","price_amount":null,"price_currency":""}]`
	a.h.db[sqlOffers] = func([]any) (string, int64, error) { return r.stored, 0, nil }
	a.h.db[sqlOfferByID] = func(args []any) (string, int64, error) {
		if argInt(args, 0) != 7 {
			return `[]`, 0, nil
		}
		return r.stored, 0, nil
	}
	a.h.db[sqlOfferCourse] = func([]any) (string, int64, error) {
		return `[{"id":4,"title":"Basics"},{"id":5,"title":"Advanced"},{"id":6,"title":"Expert"}]`, 0, nil
	}
	a.h.db[sqlOfferClash] = func([]any) (string, int64, error) {
		return `{"n":` + string(rune('0'+r.clash)) + `}`, 0, nil
	}
	a.h.db[sqlInsertOffer] = func(args []any) (string, int64, error) {
		r.inserted = append(r.inserted, args)
		return `[{"id":7}]`, 0, nil
	}
	a.h.db[sqlUpdateOffer] = func(args []any) (string, int64, error) {
		r.updated = append(r.updated, args)
		return "", 1, nil
	}
	return r
}

func TestCourseOffersAdminRoutes(t *testing.T) {
	routes := []struct{ method, pattern, body string }{
		{"GET", "/admin/courses/offers", ""},
		{"POST", "/admin/courses/offers", `{"kind":"course","courses":[4],"amount":"89"}`},
	}
	for _, user := range []*sdk.HTTPUser{nil, asEditor} {
		rig := newOfferRig(t, `{}`)
		for _, rt := range routes {
			if code, _ := callCourse(t, rt.method, rt.pattern, user, nil, rt.body); code != 403 {
				t.Errorf("%s %s as %v: %d", rt.method, rt.pattern, user, code)
			}
		}
		if rig.sqlSeen(sqlOffers) || len(rig.inserted) != 0 {
			t.Error("a refused request reached the database")
		}
	}
	rig := newOfferRig(t, `{"courses_enabled":"off"}`)
	for _, rt := range routes {
		if code, _ := callCourse(t, rt.method, rt.pattern, asOwner, nil, rt.body); code != 404 {
			t.Errorf("%s %s with courses off: %d", rt.method, rt.pattern, code)
		}
	}
	if rig.sqlSeen(sqlOffers) || len(rig.inserted) != 0 {
		t.Error("courses off reached the offers")
	}
}

func TestCourseOffersList(t *testing.T) {
	newOfferRig(t, `{"stripe_tax":true}`)
	code, out := callCourse(t, "GET", "/admin/courses/offers", asOwner, nil, "")
	if code != 200 || out["ok"] != true || out["tax"] != true {
		t.Fatalf("%d %v", code, out)
	}
	offers := out["offers"].([]any)
	o := offers[0].(map[string]any)
	if len(offers) != 1 || o["amount"] != "89.00" || o["currency"] != "EUR" || o["synced"] != false || o["free"] != false {
		t.Errorf("offer %v", o)
	}
	if len(out["courses"].([]any)) != 3 || out["stripe"] == nil {
		t.Errorf("answer %v", out)
	}
}

func TestCourseOffersSave(t *testing.T) {
	rig := newOfferRig(t, `{}`)
	post := func(body string) (int, map[string]any) {
		return callCourse(t, "POST", "/admin/courses/offers", asOwner, nil, body)
	}
	t.Run("a new course offer is stored in minor units with the course title", func(t *testing.T) {
		rig.inserted = nil
		code, out := post(`{"kind":"course","courses":[4],"amount":"89.50","currency":"eur","open":true}`)
		if code != 200 || out["ok"] != true || len(rig.inserted) != 1 {
			t.Fatalf("%d %v", code, out)
		}
		a := rig.inserted[0]
		if a[0] != "course" || a[1] != "Basics" || a[2] != "[4]" || argInt(a, 3) != 8950 || a[4] != "EUR" || a[5] != true {
			t.Errorf("args %v", a)
		}
	})
	t.Run("a free course offer and a bundle", func(t *testing.T) {
		rig.inserted = nil
		if code, out := post(`{"kind":"course","courses":[5],"amount":"0","open":true}`); code != 200 || argInt(rig.inserted[0], 3) != 0 {
			t.Fatalf("free: %d %v", code, out)
		}
		if code, out := post(`{"kind":"bundle","title":"All","courses":[6,4],"amount":"199","open":true}`); code != 200 || rig.inserted[1][2] != "[4,6]" {
			t.Fatalf("bundle: %d %v %v", code, out, rig.inserted)
		}
	})
	t.Run("an update keeps the kind and the courses", func(t *testing.T) {
		rig.updated = nil
		if code, out := post(`{"id":7,"kind":"course","courses":[4],"amount":"99","open":false}`); code != 200 || len(rig.updated) != 1 || argInt(rig.updated[0], 2) != 9900 || rig.updated[0][4] != false {
			t.Fatalf("%d %v %v", code, out, rig.updated)
		}
		if code, _ := post(`{"id":7,"kind":"course","courses":[5],"amount":"99"}`); code != 400 {
			t.Errorf("changed course: %d", code)
		}
		if code, _ := post(`{"id":8,"kind":"course","courses":[4],"amount":"99"}`); code != 404 {
			t.Errorf("unknown offer: %d", code)
		}
	})
	t.Run("a second open offer for a course is a conflict", func(t *testing.T) {
		rig.inserted, rig.clash = nil, 1
		defer func() { rig.clash = 0 }()
		code, out := post(`{"kind":"course","courses":[4],"amount":"89","open":true}`)
		if code != 409 || out["error"] != "this course already has an open offer" || len(rig.inserted) != 0 {
			t.Fatalf("%d %v", code, out)
		}
		if code, _ := post(`{"kind":"course","courses":[4],"amount":"89","open":false}`); code != 200 {
			t.Errorf("a closed offer cannot clash: %d", code)
		}
	})
	t.Run("validation", func(t *testing.T) {
		rig.inserted = nil
		long := strings.Repeat("x", 121)
		for name, body := range map[string]string{
			"no kind":          `{"courses":[4],"amount":"89"}`,
			"two in a course":  `{"kind":"course","courses":[4,5],"amount":"89"}`,
			"one in a bundle":  `{"kind":"bundle","title":"B","courses":[4],"amount":"89"}`,
			"free bundle":      `{"kind":"bundle","title":"B","courses":[4,5],"amount":"0"}`,
			"unknown course":   `{"kind":"course","courses":[99],"amount":"89"}`,
			"repeated course":  `{"kind":"bundle","title":"B","courses":[4,4],"amount":"89"}`,
			"bad currency":     `{"kind":"course","courses":[4],"amount":"89","currency":"EURO"}`,
			"bad amount":       `{"kind":"course","courses":[4],"amount":"-1"}`,
			"empty amount":     `{"kind":"course","courses":[4],"amount":""}`,
			"too many places":  `{"kind":"course","courses":[4],"amount":"1.234"}`,
			"title too long":   `{"kind":"course","courses":[4],"amount":"89","title":"` + long + `"}`,
			"bundle no title":  `{"kind":"bundle","courses":[4,5],"amount":"89"}`,
			"unknown field":    `{"kind":"course","courses":[4],"amount":"89","price":"1"}`,
			"too many courses": `{"kind":"bundle","title":"B","courses":[` + strings.TrimSuffix(strings.Repeat("4,", 21), ",") + `],"amount":"89"}`,
		} {
			if code, out := post(body); code != 400 {
				t.Errorf("%s: %d %v", name, code, out)
			}
		}
		if len(rig.inserted) != 0 {
			t.Error("a refused offer was stored")
		}
	})
}

func TestCourseOfferPriceReady(t *testing.T) {
	n := int64(8900)
	o := offer{Amount: 8900, Currency: "EUR", PriceID: "price_1", PriceAmount: &n, PriceCurrency: "EUR"}
	if !o.priceReady() {
		t.Error("a synced offer is ready")
	}
	for name, mut := range map[string]func(*offer){
		"free":          func(o *offer) { o.Amount = 0 },
		"amount moved":  func(o *offer) { o.Amount = 9900 },
		"currency":      func(o *offer) { o.Currency = "USD" },
		"no price":      func(o *offer) { o.PriceID = "" },
		"bad price id":  func(o *offer) { o.PriceID = "a/b" },
		"never amounts": func(o *offer) { o.PriceAmount = nil },
	} {
		c := o
		mut(&c)
		if c.priceReady() {
			t.Errorf("%s: ready", name)
		}
	}
}

func TestCourseOffersSQLGuardWords(t *testing.T) {
	for _, s := range []string{sqlOffers, sqlOfferByID, sqlOfferCourse, sqlOfferClash, sqlInsertOffer, sqlUpdateOffer} {
		assertGuardWords(t, s)
	}
}
