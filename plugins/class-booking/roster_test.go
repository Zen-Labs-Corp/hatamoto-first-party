package main

import (
	"fmt"
	"net/http"
	"testing"
)

func TestPaysWithText(t *testing.T) {
	price := &deskMoney{2200, "EUR"}
	intro := int64(3900)
	for _, c := range []struct {
		name string
		row  rosterRow
		desk *deskMoney
		want string
	}{
		{"membership", rosterRow{Source: "membership", Status: "booked"}, price, "Membership"},
		{"unlimited membership", rosterRow{Source: "membership", Status: "booked", Unlimited: true}, price, "Membership"},
		{"pack", rosterRow{Source: "credit", Status: "booked", ProductName: "10 pack", LotLeft: 4, LotCredits: 10}, price, "10 pack 4/10"},
		{"intro", rosterRow{Source: "credit", Status: "booked", ProductName: "Intro", LotLeft: 2, LotCredits: 3}, price, "Intro 2/3"},
		{"credit by hand", rosterRow{Source: "credit", Status: "booked"}, price, "Credit"},
		{"desk unpaid", rosterRow{Source: "desk", Status: "booked", FirstClass: true}, price, "Pay at desk EUR 22"},
		{"desk unpaid cents", rosterRow{Source: "desk", Status: "booked"}, &deskMoney{2250, "EUR"}, "Pay at desk EUR 22.50"},
		{"desk party", rosterRow{Source: "desk", Status: "booked", AttendeeCount: 2}, price, "Pay at desk 2 x EUR 22"},
		{"desk named party", rosterRow{Source: "desk", Status: "booked", AttendeeCount: 3, DeskCents: &intro, DeskCurrency: "EUR"}, price, "Pay at desk 3 x EUR 39"},
		{"desk unpaid no product", rosterRow{Source: "desk", Status: "booked"}, nil, "Pay at desk"},
		{"desk named intro", rosterRow{Source: "desk", Status: "booked", DeskCents: &intro, DeskCurrency: "EUR"}, price, "Pay at desk EUR 39"},
		{"desk named, paid", rosterRow{Source: "desk", Status: "attended", PaidMethod: "cash", DeskCents: &intro, DeskCurrency: "EUR"}, price, "Paid at desk (cash)"},
		{"desk paid cash", rosterRow{Source: "desk", Status: "attended", PaidMethod: "cash"}, price, "Paid at desk (cash)"},
		{"desk paid card", rosterRow{Source: "desk", Status: "booked", PaidMethod: "card"}, price, "Paid at desk (card)"},
		{"paying online", rosterRow{Source: "card", Status: "held"}, price, "Paying online"},
		{"paid online", rosterRow{Source: "card", Status: "booked", ProductName: "Drop-in", LotLeft: 0, LotCredits: 1}, price, "Paid online"},
		{"paid online attended", rosterRow{Source: "card", Status: "attended"}, price, "Paid online"},
	} {
		if got := paysWithText(c.row, c.desk); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestRosterSQLGuardWords(t *testing.T) { assertGuardWords(t, rosterSQL) }

func TestRosterUnknownSession(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return `{"session":null,"desk_price":null,"rows":[]}`, nil }
	if code, _ := adminGet(t, "/admin/sessions/{id}/roster", map[string]string{"id": "9"}, asEditor, nil); code != http.StatusNotFound {
		t.Errorf("%d, want 404", code)
	}
	if code, _ := adminGet(t, "/admin/sessions/{id}/roster", map[string]string{"id": "x"}, asEditor, nil); code != http.StatusBadRequest {
		t.Errorf("%d, want 400", code)
	}
}

func TestDeskChoices(t *testing.T) {
	ps := []product{
		{ID: 1, Name: "Pack", Kind: "pack", PriceCents: 18000, Currency: "EUR", Active: true, AppliesTo: "all"},
		{ID: 2, Name: "Intro", Kind: "intro", PriceCents: 3900, Currency: "EUR", Active: true, AppliesTo: "all"},
		{ID: 3, Name: "Dear", Kind: "drop-in", PriceCents: 2500, Currency: "EUR", Active: true, AppliesTo: "all"},
		{ID: 4, Name: "Cheap", Kind: "drop-in", PriceCents: 2200, Currency: "EUR", Active: true, AppliesTo: "category:yoga"},
		{ID: 5, Name: "Monthly", Kind: "membership", PriceCents: 9000, Active: true, AppliesTo: "all"},
		{ID: 6, Name: "Room", Kind: "drop-in", PriceCents: 100, Active: true, AppliesTo: "room:1"},
		{ID: 7, Name: "Other", Kind: "pack", PriceCents: 100, Active: true, AppliesTo: "category:pilates"},
		{ID: 8, Name: "Archived", Kind: "drop-in", PriceCents: 100, Active: false, AppliesTo: "all"},
	}
	var got []int64
	for _, c := range deskChoices(ps, "yoga") {
		got = append(got, c.ID)
	}
	if want := []int64{4, 3, 2, 1}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("choices %v, want %v", got, want)
	}
	if c := deskChoices(nil, ""); c == nil || len(c) != 0 {
		t.Errorf("no products: %#v, want an empty list", c)
	}
}
