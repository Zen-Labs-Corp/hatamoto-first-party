package main

import "testing"

func TestPriceText(t *testing.T) {
	for name, c := range map[string]struct {
		o    *offer
		want string
	}{
		"no offer":     {nil, ""},
		"free":         {&offer{Amount: 0, Currency: "EUR"}, "Free"},
		"whole":        {&offer{Amount: 8900, Currency: "EUR"}, "EUR 89"},
		"cents":        {&offer{Amount: 8950, Currency: "EUR"}, "EUR 89.50"},
		"no decimals":  {&offer{Amount: 5000, Currency: "JPY"}, "JPY 5000"},
		"three places": {&offer{Amount: 1500, Currency: "KWD"}, "KWD 1.500"},
	} {
		if got := priceText(c.o); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestEnrolState(t *testing.T) {
	n := int64(8900)
	synced := &offer{Amount: 8900, Currency: "EUR", PriceID: "price_1", PriceAmount: &n, PriceCurrency: "EUR"}
	unsynced := &offer{Amount: 8900, Currency: "EUR"}
	free := &offer{Amount: 0, Currency: "EUR"}
	keys := withStripe()
	for name, c := range map[string]struct {
		course coursePrice
		cfg    settings
		want   string
	}{
		"closed course":          {coursePrice{Open: false, Offer: free}, keys, "none"},
		"no offer":               {coursePrice{Open: true}, keys, "none"},
		"free":                   {coursePrice{Open: true, Offer: free}, settings{}, "free"},
		"paid ready":             {coursePrice{Open: true, Offer: synced}, keys, "paid"},
		"paid without keys":      {coursePrice{Open: true, Offer: synced}, settings{}, "soon"},
		"paid, price not synced": {coursePrice{Open: true, Offer: unsynced}, keys, "soon"},
		"enrolled":               {coursePrice{Open: true, Offer: synced, Enrolled: true}, keys, "enrolled"},
		"enrolled, closed":       {coursePrice{Open: false, Enrolled: true}, keys, "enrolled"},
	} {
		if got := enrolState(&c.course, c.cfg); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestLoadCoursePrice(t *testing.T) {
	h := newFakeHost(t)
	useClock(t, t0)
	var args []any
	h.db[sqlCoursePrice] = func(a []any) (string, int64, error) {
		args = a
		if a[0] != "basics" {
			return "null", 0, nil
		}
		return `{"id":4,"entity_id":"c1","key":"basics","title":"Basics","open":true,"lessons":3,"previews":1,` +
			`"offer":{"id":7,"kind":"course","title":"Basics","courses":[4],"amount":8900,"currency":"EUR","open":true,"stripe_price_id":"price_1","price_amount":8900,"price_currency":"EUR"},"enrolled":false}`, 0, nil
	}
	c, err := loadCoursePrice("basics", 0)
	if err != nil || c == nil || c.Key != "basics" || c.Offer == nil || !c.Offer.priceReady() || c.Enrolled {
		t.Fatalf("%+v %v", c, err)
	}
	if argInt(args, 1) != 0 || len(h.dbCalls()) != 1 || len(h.calls) != 1 {
		t.Errorf("signed out: args %v, calls %v", args, h.calls)
	}
	if c, err := loadCoursePrice("gone", 3); c != nil || err != nil || argInt(args, 1) != 3 {
		t.Errorf("unknown course: %+v %v", c, err)
	}
}

func TestCoursePriceSQLGuardWords(t *testing.T) {
	assertGuardWords(t, sqlCoursePrice)
}
