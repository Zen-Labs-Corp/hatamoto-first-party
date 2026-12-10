package main

import (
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
