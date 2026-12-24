package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
)

const (
	tenOff   = `{"id":1,"code":null,"title":"Spring","type":"percent","scope":"order","value":1000,"scope_ids":[],"min_spend":0,"min_qty":0,"starts_at":null,"ends_at":null,"max_uses":0,"uses":0,"once_per_email":false,"active":true}`
	codeKnit = `{"id":2,"code":"Knit20","title":"","type":"percent","scope":"collections","value":2000,"scope_ids":["7"],"min_spend":0,"min_qty":0,"starts_at":"2027-01-01T00:00:00Z","ends_at":null,"max_uses":0,"uses":0,"once_per_email":false,"active":true}`
	picks    = `{"id":7,"slug":"picks","title":"Picks","kind":"manual","match":"all","rules":[],"entry_ids":["p1"],"sort":"manual","published":false,"updated_at":""}`
)

func discountBasket() basket {
	b := testBasket(bl("", 7200, 1, product{}), bl("", 2400, 1, product{}))
	b.Lines[0].Line.ProductID = "p1"
	b.Lines[1].Line.ProductID = "p2"
	return b
}

// discountHost answers the discount and collection reads.
func discountHost(t *testing.T, discounts string) *fakeHost {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlLiveDiscounts:
			return "[" + discounts + "]", nil
		case sqlCollectionsAll:
			return "[" + picks + "]", nil
		}
		t.Errorf("unexpected statement %.60q", c.sql)
		return "null", nil
	}
	return h
}

func TestDiscountForSettingOff(t *testing.T) {
	h := discountHost(t, tenOff)
	a, ok, err := discountFor(flow{}, discountBasket(), "KNIT20", now(), nil)
	if err != nil || ok || !a.None() || len(h.calls) != 0 {
		t.Errorf("setting off: %+v %v %v, %d calls", a, ok, err, len(h.calls))
	}
}

func TestDiscountForAutomaticOffer(t *testing.T) {
	h := discountHost(t, tenOff)
	a, ok, err := discountFor(flow{DiscountCodes: true}, discountBasket(), "", now(), nil)
	if err != nil || ok || a.Off != 960 || a.Discount.ID != 1 {
		t.Errorf("auto offer: %+v %v %v", a, ok, err)
	}
	if len(h.calls) != 1 || h.calls[0].sql != sqlLiveDiscounts {
		t.Errorf("want one discount statement, got %d: no collection read without a collection scope", len(h.calls))
	}
	assertGuardWords(t, sqlLiveDiscounts)
	assertGuardWords(t, sqlAnyLiveDiscount)
}

func TestDiscountForCodeIsCaseInsensitiveAndScoped(t *testing.T) {
	h := discountHost(t, tenOff+","+codeKnit)
	for _, typed := range []string{"knit20", " KNIT20 ", "Knit20"} {
		a, ok, err := discountFor(flow{DiscountCodes: true}, discountBasket(), typed, now(), nil)
		// 20% of the jumper (in manual collection 7) = 1440 beats the 10% offer's 960.
		if err != nil || !ok || a.Discount.ID != 2 || a.Off != 1440 || a.Alloc[0] != 1440 || a.Alloc[1] != 0 {
			t.Errorf("%q: %+v %v %v", typed, a, ok, err)
		}
	}
	if got := h.calls[0].args[0]; got != "knit20" {
		t.Errorf("code argument = %v, want the trimmed input", got)
	}
	var sawCollections bool
	for _, c := range h.calls {
		sawCollections = sawCollections || c.sql == sqlCollectionsAll
	}
	if !sawCollections {
		t.Error("a collection scope must read the collections")
	}
}

func TestDiscountForCodeLosesToBetterOffer(t *testing.T) {
	small := strings.Replace(codeKnit, `"value":2000`, `"value":500`, 1)
	discountHost(t, tenOff+","+small)
	a, ok, err := discountFor(flow{DiscountCodes: true}, discountBasket(), "KNIT20", now(), nil)
	if err != nil || !ok || a.Discount.ID != 1 {
		t.Errorf("valid but smaller code: %+v %v %v", a, ok, err)
	}
}

func TestDiscountForCapsTheCode(t *testing.T) {
	h := discountHost(t, "")
	_, _, _ = discountFor(flow{DiscountCodes: true}, discountBasket(), strings.Repeat("a", 200), now(), nil)
	if got := h.calls[0].args[0].(string); len(got) != maxCodeInput {
		t.Errorf("code argument has %d runes, want %d", len(got), maxCodeInput)
	}
}

func TestDiscountForReturnsTheReadError(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "", errors.New("db down") }
	if _, _, err := discountFor(flow{DiscountCodes: true}, discountBasket(), "", now(), nil); err == nil {
		t.Error("a read error must be returned")
	}
}

func TestBasketDLinesRuleCollection(t *testing.T) {
	cs := []collection{builtinAll(), {ID: 3, Slug: "cheap", Kind: kindRules, Match: matchAll, Rules: []collectionRule{{Field: rulePrice, Max: 5000}}}}
	b := discountBasket()
	b.Lines[0].P = product{Price: 7200}
	b.Lines[1].P = product{Price: 2400}
	got := basketDLines(b, cs, now())
	if len(got[0].Keys) != 1 || len(got[1].Keys) != 2 || got[1].Keys[1] != "c:3" || got[1].Amount != 2400 {
		t.Errorf("lines = %+v", got)
	}
}

func TestItemsBasisAfterDiscount(t *testing.T) {
	b := discountBasket()
	if itemsBasis(b) != 9600 {
		t.Errorf("no discount: %d", itemsBasis(b))
	}
	b.Discount = 960
	if got := itemsBasis(b); got != 8640 {
		t.Errorf("itemsBasis = %d, want 8640", got)
	}
	if got := basketBasis(b); got != (cartmath.Basis{Items: 8640}) {
		t.Errorf("basketBasis = %+v", got)
	}
}

func TestAnyLiveDiscount(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) { return `{"live":true}`, nil }
	if live, err := anyLiveDiscount(now()); err != nil || !live || len(h.calls[0].args) != 1 {
		t.Errorf("live %v err %v args %v", live, err, h.calls[0].args)
	}
}

func TestFlowReadsDiscountCodesSetting(t *testing.T) {
	if f := readFlowFrom(t, `{}`); !f.DiscountCodes {
		t.Error("discount_codes defaults on")
	}
	if f := readFlowFrom(t, `{"discount_codes":false}`); f.DiscountCodes {
		t.Error("discount_codes false must read off")
	}
}

func TestDiscountForSkipsGiftCardLines(t *testing.T) {
	discountHost(t, tenOff)
	b := giftBasket()
	b.Lines[0].Line.ProductID = "p1"
	b.Lines[1].Line.ProductID = "p2"
	a, _, err := discountFor(flow{DiscountCodes: true}, b, "", now(), nil)
	if err != nil || a.Off != 600 || len(a.Alloc) != 2 || a.Alloc[0] != 0 || a.Alloc[1] != 600 {
		t.Errorf("gift basket: %+v %v", a, err)
	}
}

// membersOff is tenOff limited to members and to the "friends" tier.
func membersOff(level, tiers string) string {
	s := strings.Replace(tenOff, `"active":true`, `"active":true,"access_level":"`+level+`","access_tiers":`+tiers, 1)
	return s
}

func visitorCalls(h *fakeHost, answer func() (string, error)) *int {
	n := new(int)
	h.visitor = func() (string, error) {
		*n++
		return answer()
	}
	return n
}

func TestDiscountForMemberOffer(t *testing.T) {
	flowOn := flow{DiscountCodes: true}
	h := discountHost(t, membersOff("members", "[]"))
	n := visitorCalls(h, member("s1", "a@example.test", "members"))
	a, _, err := discountFor(flowOn, discountBasket(), "", now(), lazyVisitor())
	if err != nil || a.Off != 960 || *n != 1 {
		t.Errorf("member: off %d err %v, %d visitor reads", a.Off, err, *n)
	}
	// no who, or a host without a provider: anonymous
	if a, _, _ := discountFor(flowOn, discountBasket(), "", now(), nil); !a.None() {
		t.Errorf("nil visitor got %+v", a)
	}
	h.visitor = nil
	if a, _, _ := discountFor(flowOn, discountBasket(), "", now(), lazyVisitor()); !a.None() {
		t.Errorf("no provider got %+v", a)
	}
	// a tier-scoped offer needs the tier
	h = discountHost(t, membersOff("", `["friends"]`))
	h.visitor = member("s1", "", "members")
	if a, _, _ := discountFor(flowOn, discountBasket(), "", now(), lazyVisitor()); !a.None() {
		t.Errorf("member without the tier got %+v", a)
	}
	h.visitor = member("s1", "", "members", "friends")
	if a, _, _ := discountFor(flowOn, discountBasket(), "", now(), lazyVisitor()); a.Off != 960 {
		t.Errorf("member with the tier got %+v", a)
	}
}

func TestDiscountForMemberCode(t *testing.T) {
	scoped := strings.Replace(codeKnit, `"active":true`, `"active":true,"access_level":"paid","access_tiers":[]`, 1)
	scoped = strings.Replace(scoped, `"starts_at":"2027-01-01T00:00:00Z"`, `"starts_at":null`, 1)
	flowOn := flow{DiscountCodes: true}
	h := discountHost(t, scoped)
	h.visitor = member("s1", "", "members")
	if _, ok, _ := discountFor(flowOn, discountBasket(), "KNIT20", now(), lazyVisitor()); ok {
		t.Error("a members visitor used a paid-only code")
	}
	h.visitor = member("s1", "", "paid")
	if a, ok, _ := discountFor(flowOn, discountBasket(), "KNIT20", now(), lazyVisitor()); !ok || a.Discount.ID != 2 {
		t.Errorf("paid visitor: %+v %v", a, ok)
	}
}

func TestDiscountForReadsNoVisitorWithoutScope(t *testing.T) {
	h := discountHost(t, tenOff)
	n := visitorCalls(h, member("s1", "", "members"))
	if _, _, err := discountFor(flow{DiscountCodes: true}, discountBasket(), "", now(), lazyVisitor()); err != nil || *n != 0 {
		t.Errorf("%d visitor reads, want none (err %v)", *n, err)
	}
}

// A stored order keeps its member discount at /pay and in the webhook, where
// there is no visitor.
func TestDiscountHoldsIgnoresMemberScope(t *testing.T) {
	h := discountHost(t, membersOff("paid", `["friends"]`))
	n := visitorCalls(h, member("s1", "", "public"))
	id := int64(1)
	o := orderView{DiscountID: &id, DiscountTotal: 960, Lines: []orderLine{{Discount: 720}, {Discount: 240}}}
	if _, same := discountHolds(o, flow{DiscountCodes: true}, discountBasket()); !same || *n != 0 {
		t.Errorf("holds = %v with %d visitor reads, want true and none", same, *n)
	}
}
