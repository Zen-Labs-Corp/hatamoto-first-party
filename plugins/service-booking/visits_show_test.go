package main

import (
	"strings"
	"testing"
	"time"
)

func showSettings() settings {
	set := defaultSettings()
	set.Loc, _ = time.LoadLocation("Europe/Paris")
	return set
}

func TestWindowText(t *testing.T) {
	paris, _ := time.LoadLocation("Europe/Paris")
	at := func(h, m int) time.Time { return time.Date(2027, 1, 15, h, m, 0, 0, paris) }
	for _, c := range []struct {
		s, e time.Time
		want string
	}{
		{at(8, 0), at(12, 0), "8am to 12pm"},
		{at(12, 0), at(16, 0), "12pm to 4pm"},
		{at(8, 30), at(13, 15), "8:30am to 1:15pm"},
		{at(0, 0), at(23, 59), "12am to 11:59pm"},
	} {
		if got := windowText(c.s, c.e, paris); got != c.want {
			t.Errorf("windowText = %q, want %q", got, c.want)
		}
	}
}

// The confirmed and the manage page of a visit at the customer's address name
// the window and the address, never the start nor the access notes; a visit at
// the business is as before.
func TestVisitCustomerPages(t *testing.T) {
	set, key := showSettings(), []byte("0123456789abcdef0123456789abcdef")
	b := visitBooking()
	c := confirmedContent(set, b, key)
	if c["when"] != "Fri 15 Jan, arrival 9am to 1pm" || c["where"] != "12 Elm Road, Kelford, KF1 4RD" {
		t.Errorf("confirmed: when %v where %v", c["when"], c["where"])
	}
	html := renderFlow(t, "sbk_confirmed", c)
	for _, want := range []string{"Fri 15 Jan, arrival 9am to 1pm", "Where 12 Elm Road, Kelford, KF1 4RD"} {
		if !strings.Contains(html, want) {
			t.Errorf("confirmed html lacks %q:\n%s", want, html)
		}
	}
	if strings.Contains(html, "11:00") {
		t.Errorf("the start is shown:\n%s", html)
	}
	manage := map[string]any{"heading": "My booking", "services": b.serviceNames(), "when": b.whenText(set.Loc), "where": b.where(), "cancel_href": "/x"}
	if html := renderFlow(t, "sbk_manage", manage); !strings.Contains(html, "arrival 9am to 1pm") || !strings.Contains(html, "Where 12 Elm Road") {
		t.Errorf("manage html:\n%s", html)
	}

	b.Address = "12 Elm Road, Kelford KF1 4RD" // the postcode is not added twice
	if got := b.where(); got != "12 Elm Road, Kelford KF1 4RD" {
		t.Errorf("where = %q", got)
	}
	b.WindowStart, b.WindowEnd = "", "" // a desk move outside every window
	if got := b.whenText(set.Loc); got != "Fri 15 Jan, 11:00" {
		t.Errorf("no window: %q", got)
	}

	if _, ok := c["price"]; ok {
		t.Errorf("a free visit shows a price: %v", c["price"])
	}
	if c["free_cancel"] != "Free to cancel up to 48 hours before." {
		t.Errorf("free_cancel = %v", c["free_cancel"])
	}
	b.Items[0].PriceCents, b.Currency = 24500, "GBP"
	pc := confirmedContent(set, b, key)
	if html := renderFlow(t, "sbk_confirmed", pc); pc["price"] != "£245" || !strings.Contains(html, "<p>Price £245</p>") ||
		!strings.Contains(html, "Change or cancel</a> Free to cancel up to 48 hours before.") {
		t.Errorf("priced visit:\n%s", html)
	}

	biz := sampleBooking()
	bc := confirmedContent(set, biz, key)
	if _, ok := bc["free_cancel"]; ok {
		t.Error("an at-business booking has a free-cancel line")
	}
	if _, ok := bc["where"]; ok || bc["when"] != "Fri 15 Jan, 11:00" {
		t.Errorf("at business: %v", bc)
	}
	if html := renderFlow(t, "sbk_confirmed", bc); strings.Contains(html, "Where") || strings.Contains(html, "arrival") {
		t.Errorf("at-business html changed:\n%s", html)
	}
	for _, sql := range []string{bookingBySecretSQL, bookingByIDSQL} {
		if strings.Contains(sql, "access_notes") {
			t.Error("the client's booking read selects the access notes")
		}
	}
}

// The confirmed and manage pages read the visit from the booking row.
func TestPGVisitConfirmedAndManagePages(t *testing.T) {
	e := visitSalon(t)
	e.settings = `{"timezone":"Europe/Paris"}`
	hold := postHold(t, visitForm("0", "KF1 4RD", "12 Elm Road", "Side gate", raceFormToken(t)))
	done := postDetails(t, detailsForm(hold.Query().Get("t"), nil))
	tok := done.Query().Get("t")
	for _, path := range []string{pathConfirmed, pathManage} {
		b := renderPath(t, path, map[string]string{"t": tok})
		raw := contentJSON(b)
		if b.Content["when"] != "Fri 15 Jan, arrival 8am to 12pm" || b.Content["where"] != "12 Elm Road, KF1 4RD" {
			t.Errorf("%s: %s", path, raw)
		}
		if strings.Contains(raw, "gate") || strings.Contains(raw, "10:00") || strings.Contains(raw, "09:00") {
			t.Errorf("%s shows the access notes or the start: %s", path, raw)
		}
	}
}
