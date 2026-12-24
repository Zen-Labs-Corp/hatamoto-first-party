package main

import (
	"errors"
	"strconv"
	"testing"

	"hatamoto.dev/sdk"
)

// reorderHost serves product p1 (moss 14.00, sand 20.00; sand is sold out),
// the order named by testToken and the ownership answer. Any other product is gone.
func reorderHost(t *testing.T, order string, owns bool, visitor func() (string, error)) *routeHost {
	h := newRouteHost(t, routeProduct)
	h.stock = `{"moss":5,"sand":0}`
	h.visitor = visitor
	h.entities = func(args map[string]any) (string, error) {
		if args["id"] == "p1" {
			return routeProduct, nil
		}
		return "", &sdk.HostError{Code: sdk.ErrNotFound, Message: "no such entry"}
	}
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlOrderByToken:
			return order, nil
		case sqlOwnsOrder:
			return strconv.FormatBool(owns), nil
		}
		return inner(c)
	}
	return h
}

func reorderLines(h *routeHost) []call {
	var out []call
	for _, c := range h.execs() {
		if c.sql == sqlUpsertLine {
			out = append(out, c)
		}
	}
	return out
}

func reorderPost(t *testing.T) sdk.HTTPResponse {
	t.Helper()
	return send(t, post{pattern: routeReorder, body: form("t", testToken)})
}

func reorderOf(lines ...any) string {
	return orderJSON(map[string]any{"lines": lines})
}

func oline(pos int, product, variant string, qty int) map[string]any {
	return map[string]any{"pos": pos, "product_id": product, "variant_key": variant, "name": "Item", "unit_amount": 1000, "qty": qty}
}

func TestReorderAddsLinesAtCurrentPrices(t *testing.T) {
	for name, v := range map[string]func() (string, error){
		"by subject":        member("sub-1", "", "members"),
		"by verified email": member("sub-1", "member@example.com", "members"),
	} {
		h := reorderHost(t, reorderOf(oline(1, "p1", "moss", 2)), true, v)
		res := reorderPost(t)
		wantSee(t, res, "/cart", "")
		if c, ok := cookieNamed(res, "cart"); !ok || !validCartID(c.Value) {
			t.Errorf("%s: cart cookie = %+v", name, c)
		}
		lines := reorderLines(h)
		if len(lines) != 1 || lines[0].args[1] != "p1" || lines[0].args[2] != "moss" || lines[0].args[3] != 2 || lines[0].args[4] != int64(1400) {
			t.Fatalf("%s: saved lines = %+v, want p1/moss x2 at the current 1400", name, lines)
		}
		var own call
		for _, c := range h.calls {
			if c.sql == sqlOwnsOrder {
				own = c
			}
		}
		if own.args[1] != "sub-1" || own.args[2] != map[string]string{"by subject": "", "by verified email": "member@example.com"}[name] {
			t.Errorf("%s: ownership args = %v", name, own.args)
		}
	}
}

func TestReorderKeepsTheExistingCart(t *testing.T) {
	h := reorderHost(t, reorderOf(oline(1, "p1", "moss", 2)), true, member("sub-1", "", "members"))
	h.lines = `[{"product_id":"p1","variant_key":"moss","qty":1,"price_seen":1000}]`
	res := reorderPost(t)
	wantSee(t, res, "/cart", "")
	lines := reorderLines(h)
	if len(lines) != 1 || lines[0].args[0] != liveID || lines[0].args[3] != 3 {
		t.Errorf("saved lines = %+v, want the cart's own id and 1 + 2 units", lines)
	}
}

func TestReorderSkipsWhatCannotBeAdded(t *testing.T) {
	order := orderJSON(map[string]any{
		"lines": []any{
			oline(1, "p1", "moss", 1),
			oline(2, "p1", "sand", 1), // sold out now
			oline(3, "p2", "", 1),     // product gone
			oline(4, "p1", "moss", 1), // sold as a gift card
		},
		"sold_cards": []any{map[string]any{"id": 1, "pos": 4}},
	})
	h := reorderHost(t, order, true, member("sub-1", "", "members"))
	res := reorderPost(t)
	wantSee(t, res, "/cart", "reorder3")
	if lines := reorderLines(h); len(lines) != 1 || lines[0].args[2] != "moss" {
		t.Errorf("saved lines = %+v, want only the moss line", lines)
	}
	if _, ok := cookieNamed(res, "cart"); !ok {
		t.Error("no cart cookie for the added line")
	}
}

func TestReorderNothingAddedSetsNoCart(t *testing.T) {
	h := reorderHost(t, reorderOf(oline(1, "p1", "sand", 1)), true, member("sub-1", "", "members"))
	res := reorderPost(t)
	wantSee(t, res, "/cart", "reorder1")
	if _, ok := cookieNamed(res, "cart"); ok || len(reorderLines(h)) != 0 {
		t.Errorf("cart cookie %v, lines %v", ok, reorderLines(h))
	}
}

// D7: whoever it is that may not reorder gets the same answer and nothing changes.
func TestReorderRefusalsAreIdentical(t *testing.T) {
	one := reorderOf(oline(1, "p1", "moss", 1))
	var first sdk.HTTPResponse
	for name, c := range map[string]struct {
		order   string
		owns    bool
		visitor func() (string, error)
	}{
		"not the owner":  {one, false, member("sub-2", "", "members")},
		"no provider":    {one, true, nil},
		"public":         {one, true, answer(`{"level":"public","tiers":[]}`)},
		"provider error": {one, true, func() (string, error) { return "", errors.New("boom") }},
		"unknown token":  {"null", true, member("sub-1", "", "members")},
	} {
		h := reorderHost(t, c.order, c.owns, c.visitor)
		res := reorderPost(t)
		wantSee(t, res, "/cart", "")
		if len(res.SetCookies) != 0 || len(h.execs()) != 0 {
			t.Errorf("%s: cookies %v, %d writes", name, res.SetCookies, len(h.execs()))
		}
		if first.Status == 0 {
			first = res
		} else if res.Headers["Location"] != first.Headers["Location"] || len(res.SetCookies) != len(first.SetCookies) {
			t.Errorf("%s: answer differs", name)
		}
	}
	// A malformed token costs no order read.
	h := reorderHost(t, one, true, member("sub-1", "", "members"))
	res := send(t, post{pattern: routeReorder, body: form("t", "../x")})
	wantSee(t, res, "/cart", "")
	if len(h.calls) != 0 {
		t.Error("a malformed token reached the database")
	}
}
