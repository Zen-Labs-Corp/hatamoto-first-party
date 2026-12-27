package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// payRig is the booking page rig with a catalogue, Stripe keys and a scripted
// Checkout of the customer's held booking.
type payRig struct {
	*pricingRig
	hold string // what holdCheckoutSQL answers
}

func newPayRig(t *testing.T, stripe bool) *payRig {
	t.Helper()
	pr := &payRig{pricingRig: newPricingRig(t, true, stripe), hold: "null"}
	delete(pr.view, "source") // nothing to pay with: the pay screen
	inner := pr.answer
	pr.answer = func(c call) (string, error) {
		if c.sql == holdCheckoutSQL {
			return pr.hold, nil
		}
		return inner(c)
	}
	return pr
}

func (pr *payRig) screen(t *testing.T, q map[string]string) map[string]any {
	t.Helper()
	if q == nil {
		q = map[string]string{"session": "9"}
	}
	c, _ := pr.render(t, "/book", q)
	var viaJSON map[string]any
	b, _ := json.Marshal(c)
	_ = json.Unmarshal(b, &viaJSON)
	return viaJSON
}

func optionNames(c map[string]any) []string {
	var out []string
	opts, _ := c["options"].([]any)
	for _, o := range opts {
		out = append(out, o.(map[string]any)["label"].(string))
	}
	return out
}

func TestPayStepShownWhenStripeReady(t *testing.T) {
	pr := newPayRig(t, true)
	c := pr.screen(t, nil)
	if c["screen"] != "pay" {
		t.Fatalf("screen %v", c["screen"])
	}
	want := "Sample Drop-in,Sample Pack,Intro: 3 classes,Sample Plan,Sample Unlimited"
	if got := strings.Join(optionNames(c), ","); got != want {
		t.Errorf("options %s, want %s", got, want)
	}
	if c["desk"] != "Pay at the desk" {
		t.Errorf("desk %v, want a label with no fixed price", c["desk"])
	}
	if c["button"] != "Pay with Stripe" || !strings.HasPrefix(c["greeting"].(string), "First time with us?") || c["note"] != payNote {
		t.Errorf("content %v", c)
	}
	opts := c["options"].([]any)
	// The intro offer (third) is the preselected option.
	if opts[0].(map[string]any)["checked"] != false || opts[2].(map[string]any)["checked"] != true {
		t.Errorf("checked %v", opts)
	}
}

func TestPayStepPrefersTheIntro(t *testing.T) {
	pr := newPayRig(t, true)
	checkedID := func(c map[string]any) string {
		var ids []string
		for _, o := range c["options"].([]any) {
			if m := o.(map[string]any); m["checked"] == true {
				ids = append(ids, m["id"].(string))
			}
		}
		return strings.Join(ids, ",")
	}
	// product 3 is the intro, 2 the pack
	if got := checkedID(pr.screen(t, nil)); got != "3" {
		t.Errorf("checked %q, want the intro (3)", got)
	}
	if got := checkedID(pr.screen(t, map[string]string{"session": "9", "product": "2"})); got != "2" {
		t.Errorf("checked %q with ?product=2, want 2", got)
	}
}

func TestPayStepFocusChecksTheProduct(t *testing.T) {
	pr := newPayRig(t, true)
	c := pr.screen(t, map[string]string{"session": "9", "product": "2"})
	opts := c["options"].([]any)
	if opts[1].(map[string]any)["checked"] != true || opts[0].(map[string]any)["checked"] != false {
		t.Errorf("checked %v", opts)
	}
}

func TestPayStepOnDeskConfirm(t *testing.T) {
	pr := newPayRig(t, true)
	pr.view["source"] = "desk"
	if c := pr.screen(t, nil); c["screen"] != "pay" || c["desk"] == nil {
		t.Errorf("screen %v desk %v", c["screen"], c["desk"])
	}
}

func TestPayStepUnconfiguredKeepsDeskConfirm(t *testing.T) {
	pr := newPayRig(t, false)
	pr.view["source"] = "desk"
	c := pr.screen(t, nil)
	if c["screen"] != "confirm" || c["expect"] != "desk" || c["options"] != nil {
		t.Errorf("content %v", c)
	}
	if len(pr.logs) != 0 {
		t.Errorf("logs %v", pr.logs)
	}
	delete(pr.view, "source")
	pr.settings = `{"timezone":"Europe/Berlin","pay_at_desk":false}`
	if c = pr.screen(t, nil); c["screen"] != "pay" || c["text"] != "You need a class pack or membership to book this class. Please contact us." {
		t.Errorf("no source, no Stripe: %v", c)
	}
}

func TestPayStepCreditCustomerUnchanged(t *testing.T) {
	pr := newPayRig(t, true)
	pr.view["source"] = "credit"
	n := countHostCalls(t)
	c := pr.screen(t, nil)
	if c["screen"] != "confirm" || c["expect"] != "credit" || c["options"] != nil {
		t.Errorf("content %v", c)
	}
	if *n > 5 {
		t.Errorf("%d host calls for a credit customer", *n)
	}
}

func TestPayStepHidesIntro(t *testing.T) {
	pr := newPayRig(t, true)
	pr.introUsed = true
	c := pr.screen(t, map[string]string{"session": "9", "product": "3"})
	for _, name := range optionNames(c) {
		if strings.Contains(name, "Intro") {
			t.Errorf("intro offered to a customer who used it: %v", optionNames(c))
		}
	}
	if c["intro_refused"] != "The intro offer is for first visits only." {
		t.Errorf("intro_refused %v", c["intro_refused"])
	}
	if c = pr.screen(t, nil); c["intro_refused"] != nil {
		t.Error("the refusal shows without the intro product in the query")
	}
}

func TestPayStepNoDeskWhenOff(t *testing.T) {
	pr := newPayRig(t, true)
	pr.settings = `{"timezone":"Europe/Berlin","stripe_secret_key":"` + testStripeKey + `","stripe_webhook_secret":"` + testStripeSecret + `","pay_at_desk":false}`
	c := pr.screen(t, nil)
	if c["screen"] != "pay" || c["desk"] != nil || c["options"] == nil {
		t.Errorf("content %v", c)
	}
}

func TestPayStepOnlyAppliesToTheClass(t *testing.T) {
	pr := newPayRig(t, true)
	pr.products[1].AppliesTo = "category:other"
	pr.products[2].AppliesTo = "category:yoga"
	pr.view["needs_category"] = false
	pr.entities = func(fn string, a map[string]any) (string, error) {
		return `{"id":"c1","fields":{"category":"yoga"}}`, nil
	}
	c := pr.screen(t, nil)
	got := strings.Join(optionNames(c), ",")
	if strings.Contains(got, "Sample Pack") || !strings.Contains(got, "Intro: 3 classes") {
		t.Errorf("options %s", got)
	}
}

// keepProducts leaves only the products with these ids in the catalogue.
func (pr *payRig) keepProducts(ids ...int64) {
	var kept []product
	for _, p := range pr.products {
		for _, id := range ids {
			if p.ID == id {
				kept = append(kept, p)
			}
		}
	}
	pr.products = kept
}

func TestPayStepDeskOnlyWhenAProductFits(t *testing.T) {
	for _, c := range []struct {
		name      string
		keep      []int64
		introUsed bool
		desk      bool
	}{
		{"intro and pack, intro unused", []int64{2, 3}, false, true},
		{"pack and membership only", []int64{2, 4, 5}, false, false},
		{"intro used, no drop-in", []int64{2, 3}, true, false},
		{"drop-in", []int64{1, 2}, true, true},
	} {
		pr := newPayRig(t, true)
		pr.view["source"] = "desk"
		pr.keepProducts(c.keep...)
		pr.introUsed = c.introUsed
		got := pr.screen(t, nil)
		if got["screen"] != "pay" || (got["desk"] != nil) != c.desk {
			t.Errorf("%s: screen %v desk %v", c.name, got["screen"], got["desk"])
		}
	}
}

func TestPayStepNoDeskNoStripeAsksTheStudio(t *testing.T) {
	pr := newPayRig(t, false)
	pr.view["source"] = "desk"
	pr.keepProducts(2, 4)
	c := pr.screen(t, nil)
	if c["screen"] != "pay" || c["text"] != "You need a class pack or membership to book this class. Please contact us." || c["expect"] != nil {
		t.Errorf("content %v", c)
	}
	pr = newPayRig(t, false)
	pr.view["source"] = "desk"
	pr.keepProducts(2, 3)
	if c = pr.screen(t, nil); c["screen"] != "confirm" || c["expect"] != "desk" {
		t.Errorf("an intro fits: %v", c)
	}
}

func TestDeskProduct(t *testing.T) {
	ps := priceList() // 1 drop-in 22, 2 pack, 3 intro 39, 4 and 5 memberships
	cheap := ps[0]
	cheap.ID, cheap.PriceCents = 6, 1500
	archived := ps[0]
	archived.ID, archived.PriceCents, archived.Active = 7, 100, false
	room := ps[0]
	room.ID, room.PriceCents, room.AppliesTo = 8, 100, "room:r1"
	catDrop := ps[0]
	catDrop.ID, catDrop.PriceCents, catDrop.AppliesTo = 9, 1800, "category:pilates"
	for _, c := range []struct {
		name     string
		ps       []product
		named    int64
		used     bool
		category string
		want     int64
	}{
		{"named drop-in", append(slices.Clone(ps), cheap), 1, false, "", 1},
		{"named intro", ps, 3, false, "", 3},
		{"named intro used", ps, 3, true, "", 1},
		{"named pack", ps, 2, false, "", 1},
		{"nothing named, cheapest drop-in", append(slices.Clone(ps), cheap), 0, false, "", 6},
		{"no drop-in, intro", ps[1:], 0, false, "", 3},
		{"no drop-in, intro used", ps[1:], 0, true, "", 0},
		{"nothing", ps[1:2], 0, false, "", 0},
		{"room and archived skipped", []product{room, archived, ps[1]}, 0, false, "", 0},
		{"named room", []product{room, ps[0]}, 8, false, "", 1},
		{"named drop-in of another category", []product{catDrop, cheap}, 9, false, "yoga", 6},
		{"named drop-in of the category", []product{catDrop, cheap}, 9, false, "pilates", 9},
	} {
		got := deskProduct(c.ps, c.named, c.category, c.used)
		if (got == nil && c.want != 0) || (got != nil && got.ID != c.want) {
			t.Errorf("%s: got %v, want %d", c.name, got, c.want)
		}
	}
}

func TestPayStepNothingToSell(t *testing.T) {
	pr := newPayRig(t, true)
	pr.products = nil
	pr.view["source"] = "desk"
	if c := pr.screen(t, nil); c["screen"] != "pay" || c["expect"] != nil || c["options"] != nil {
		t.Errorf("content %v", c)
	}
}

func heldCard(pr *payRig) {
	pr.view["booking_id"], pr.view["booking_status"], pr.view["booking_source"] = 4, "held", "card"
}

func TestPayStepOpenLink(t *testing.T) {
	pr := newPayRig(t, true)
	heldCard(pr)
	soon := now().Add(20 * time.Minute).UTC().Format(time.RFC3339)
	pr.hold = `{"url":"https://checkout.stripe.com/c/pay/cs_test_1","expires_at":"` + soon + `","product_id":2}`
	c := pr.screen(t, nil)
	if c["screen"] != "pay" || c["open_url"] != "https://checkout.stripe.com/c/pay/cs_test_1" {
		t.Fatalf("content %v", c)
	}
	ab := c["abandon"].(map[string]any)
	if ab["product"] != "2" || ab["session"] != "9" || ab["csrf"] == "" {
		t.Errorf("abandon %v", ab)
	}
	out := renderSection(t, "class_book", c)
	for _, w := range []string{`href="https://checkout.stripe.com/c/pay/cs_test_1">Continue to payment`, `name="action" value="abandon"`, "Choose another way", `action="/p/class-booking/checkout"`} {
		if !strings.Contains(out, w) {
			t.Errorf("section lacks %q:\n%s", w, out)
		}
	}
	// an expired link, a foreign host and a missing link are never printed
	past := now().Add(-time.Minute).UTC().Format(time.RFC3339)
	for _, hold := range []string{
		`{"url":"https://checkout.stripe.com/c/pay/cs_test_1","expires_at":"` + past + `","product_id":2}`,
		`{"url":"https://evil.example.test/pay","expires_at":"` + soon + `","product_id":2}`,
		`{"url":null,"expires_at":null,"product_id":2}`, `null`,
	} {
		pr.hold = hold
		c = pr.screen(t, nil)
		if c["screen"] != "pay" || c["open_url"] != nil || c["text"] != payHoldingMsg {
			t.Errorf("%s: content %v", hold, c)
		}
	}
}

func TestPayStepHeldWithoutStripeStaysBooked(t *testing.T) {
	pr := newPayRig(t, false)
	heldCard(pr)
	if c := pr.screen(t, nil); c["screen"] != "booked" {
		t.Errorf("screen %v", c["screen"])
	}
}

func TestPayStepHostCalls(t *testing.T) {
	pr := newPayRig(t, true)
	pr.screen(t, nil) // warms the signing key
	n := countHostCalls(t)
	pr.screen(t, nil)
	if *n > 7 {
		t.Errorf("%d host calls on the pay path, want at most 7", *n)
	}
}

func TestPayStepFailsOpen(t *testing.T) {
	pr := newPayRig(t, true)
	pr.view["source"] = "desk"
	pr.dbErr = true
	c := pr.screen(t, nil)
	if c["screen"] != "confirm" {
		t.Errorf("a products error must leave book's screen: %v", c["screen"])
	}
}

func TestPayStepMarkup(t *testing.T) {
	pr := newPayRig(t, true)
	c := pr.screen(t, map[string]string{"session": "9", "product": "3"})
	out := renderSection(t, "class_book", c)
	for _, w := range []string{
		`action="/p/class-booking/checkout"`, `name="csrf"`, `name="session" value="9"`, `type="radio" name="product" value="3" checked`,
		`type="radio" name="product" value="2">`, "Intro: 3 classes · EUR 39", "3 classes in 21 days, first visit only", "Pay with Stripe",
		"Card details are entered on Stripe&#39;s page.", `<button type="submit" name="pay" value="desk">Pay at the desk</button>`, "Renews every month at EUR 119",
	} {
		if !strings.Contains(out, w) {
			t.Errorf("section lacks %q:\n%s", w, out)
		}
	}
	if strings.Count(out, "<form") != 1 {
		t.Errorf("%d forms, want 1 (the desk button shares the product choice)", strings.Count(out, "<form"))
	}
	// no price in any hidden field
	if strings.Contains(out, `name="price"`) || strings.Contains(out, `name="amount"`) {
		t.Error("a price field in the form")
	}
	if single := pr.products[:1]; len(single) == 1 {
		pr.products = single
		pr.view["source"] = nil
		c = pr.screen(t, nil)
		if c["button"] != "Pay EUR 22 with Stripe" {
			t.Errorf("single product button %v", c["button"])
		}
	}
}

func TestOwingLineIsTheServersPrice(t *testing.T) {
	pr := newPayRig(t, true)
	for q, want := range map[string]string{
		"3": "You pay EUR 39 at the desk.", "1": "You pay EUR 22 at the desk.",
		"2": "You pay EUR 22 at the desk.", "99": "You pay EUR 22 at the desk.", "x": "You pay EUR 22 at the desk.",
	} {
		c := owingLine(map[string]any{"screen": "booked"}, q, 1)
		if c["owing"] != want {
			t.Errorf("owing=%s: %v, want %q", q, c["owing"], want)
		}
	}
	_ = pr
}

// A studio without Stripe, an intro that is not sellable and no drop-in: the
// page and the server agree that a customer who used the intro has no desk.
func TestDeskAgreesWithPageForAnUnsellableIntro(t *testing.T) {
	pr := newPayRig(t, false)
	pr.view["source"] = "desk"
	pr.keepProducts(2, 3)
	pr.products[1].StripePriceID = nil
	pr.introUsed = true
	if c := pr.screen(t, nil); c["screen"] != "pay" || c["expect"] != nil {
		t.Errorf("page offers the desk: %v", c)
	}
	if owing, err := deskOwing(1, "", "", false); err != nil || owing != nil {
		t.Errorf("server owing %v, %v", owing, err)
	}
	pr.introUsed = false
	if c := pr.screen(t, nil); c["expect"] != "desk" {
		t.Errorf("page, intro unused: %v", c)
	}
	if owing, err := deskOwing(1, "", "", false); err != nil || owing == nil || owing.ID != 3 {
		t.Errorf("server owing, intro unused: %v, %v", owing, err)
	}
}

// A products read error is a 503 only for a form that asks for the desk.
func TestBookSourceProductsErrorOnlyBlocksDesk(t *testing.T) {
	pr := newPayRig(t, true)
	pr.dbErr = true
	inner := pr.answer
	pr.answer = func(c call) (string, error) {
		if c.sql == sessionClassSQL {
			return `"c1"`, nil
		}
		return inner(c)
	}
	if _, err := deskOwing(1, "", "", false); err == nil {
		t.Fatal("no error from deskOwing")
	}
	sess := &customerSession{CustomerID: 1}
	if r := bookSource(url.Values{}, sess, nil, 9, "desk"); r.Status != http.StatusServiceUnavailable {
		t.Errorf("desk: status %d", r.Status)
	}
	if r := bookSource(url.Values{}, sess, nil, 9, ""); r.Status == http.StatusServiceUnavailable {
		t.Errorf("no source asked: status %d", r.Status)
	}
}
