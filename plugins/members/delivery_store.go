package main

import (
	"encoding/json"
	"regexp"
	"strings"
)

// deliveryAddress is the shape of members.delivery_address and
// delivery_items.address: a postal address as Stripe collected it. It is
// written only from the signed webhook.
type deliveryAddress struct {
	Name     string `json:"name"`
	Line1    string `json:"line1"`
	Line2    string `json:"line2"`
	City     string `json:"city"`
	Region   string `json:"region"`
	Postcode string `json:"postcode"`
	Country  string `json:"country"`
}

// deliveryPatch is what a Checkout session says about how the member gets
// the perks: Fulfilment is "delivery" or "pickup"; a pickup carries no address.
type deliveryPatch struct {
	Fulfilment string           `json:"fulfilment"`
	Address    *deliveryAddress `json:"delivery_address,omitempty"`
}

// shipping is Stripe's shipping details of a Checkout session.
type shipping struct {
	Name    string `json:"name"`
	Address struct {
		Line1      string `json:"line1"`
		Line2      string `json:"line2"`
		City       string `json:"city"`
		State      string `json:"state"`
		PostalCode string `json:"postal_code"`
		Country    string `json:"country"`
	} `json:"address"`
}

var countryCodeRe = regexp.MustCompile(`^[A-Z]{2}$`)

// clampLine is one line of at most n characters: control characters become
// spaces, and an over-long value is cut, never refused (a refused webhook is
// retried forever).
func clampLine(s string, n int) string {
	r := []rune(oneLine(s))
	if len(r) > n {
		r = r[:n]
	}
	return strings.TrimSpace(string(r))
}

// toDelivery is the delivery patch of a session's hm_fulfil value and
// shipping details, or nil when the value is not one this plugin sets.
func toDelivery(fulfil string, sh *shipping) *deliveryPatch {
	if fulfil != "delivery" && fulfil != "pickup" {
		return nil
	}
	p := &deliveryPatch{Fulfilment: fulfil}
	if fulfil == "pickup" || sh == nil {
		return p
	}
	a := deliveryAddress{
		Name: clampLine(sh.Name, 200), Line1: clampLine(sh.Address.Line1, 200), Line2: clampLine(sh.Address.Line2, 200),
		City: clampLine(sh.Address.City, 100), Region: clampLine(sh.Address.State, 100), Postcode: clampLine(sh.Address.PostalCode, 30),
		Country: strings.ToUpper(clampLine(sh.Address.Country, 10)),
	}
	if !countryCodeRe.MatchString(a.Country) {
		a.Country = ""
	}
	if a != (deliveryAddress{}) {
		p.Address = &a
	}
	return p
}

// sqlSaveMemberDelivery and sqlSaveClaimDelivery store the choice and the
// address; $3 is the address JSON, or NULL for a pickup.
const (
	sqlSaveMemberDelivery = `UPDATE members SET fulfilment = $2::text, delivery_address = $3::jsonb WHERE id = $1::bigint`
	sqlSaveClaimDelivery  = `UPDATE pending_claims SET fulfilment = $2::text, delivery_address = $3::jsonb WHERE session_hash = $1::text`
)

// addressArg is the address as the JSON argument, or nil for none.
func (p deliveryPatch) addressArg() any {
	if p.Address == nil {
		return nil
	}
	b, err := json.Marshal(p.Address)
	if err != nil {
		return nil
	}
	return string(b)
}

func saveMemberDelivery(id int64, p deliveryPatch) error {
	return dbExec(sqlSaveMemberDelivery, id, p.Fulfilment, p.addressArg())
}

// saveClaimDelivery stores the choice on the held claim; it moves to the
// member only when the claim is attached.
func saveClaimDelivery(sessionHash string, p deliveryPatch) error {
	return dbExec(sqlSaveClaimDelivery, sessionHash, p.Fulfilment, p.addressArg())
}
