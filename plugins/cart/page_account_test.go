package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func accountIn(path string) sdk.PageContext {
	return sdk.PageContext{Path: path, Blocks: []sdk.Block{{ID: "kit1", Type: "members_account"}}}
}

func accountRow(n int, status string) string {
	return fmt.Sprintf(`{"id":%d,"number":%d,"token":"tok%d","status":"%s","total":5200,"currency":"GBP","paid_at":"2026-12-%02dT10:00:00Z"}`, n, 1000+n, n, status, n)
}

// accountHost answers the orders query with rows and counts the access.visitor reads.
func accountHost(t *testing.T, visitor func() (string, error), rows ...string) (*fakeHost, *int) {
	h := newFakeHost(t)
	reads := new(int)
	if visitor != nil {
		h.visitor = func() (string, error) { *reads++; return visitor() }
	}
	h.settings = `{"order_prefix":"A-"}`
	h.answer = func(c call) (string, error) {
		if c.sql == sqlAccountOrders {
			return "[" + strings.Join(rows, ",") + "]", nil
		}
		t.Errorf("unexpected statement %.60q", c.sql)
		return "null", nil
	}
	return h, reads
}

func TestPageAccountAppendsOrders(t *testing.T) {
	h, _ := accountHost(t, member("sub-1", "member@example.com", "members"), accountRow(2, "shipped"), accountRow(1, "paid"))
	out := runFilter(t, accountIn(pathAccount))
	if len(out.Blocks) != 2 || out.Blocks[0].ID != "kit1" || out.Blocks[1].ID != accountBlockID || out.Blocks[1].Type != secAccount {
		t.Fatalf("blocks = %+v", out.Blocks)
	}
	if args := h.calls[0].args; args[0] != "sub-1" || args[1] != "member@example.com" {
		t.Errorf("query args = %v", args)
	}
	html := renderSection(t, secAccount, out.Blocks[1].Content)
	wantAll(t, html, "A-1002", "A-1001", "Shipped", "Paid", "£52.00", `action="/p/cart/reorder"`, `name="t" value="tok2"`, "Reorder A-1002")
	if strings.Contains(html, "Find older orders") {
		t.Error("the older orders link shows for two orders")
	}
	golden(t, "cart_account_list", html)
}

func TestPageAccountMoreThanTen(t *testing.T) {
	var rows []string
	for i := 11; i >= 1; i-- {
		rows = append(rows, accountRow(i, "paid"))
	}
	accountHost(t, member("sub-1", "", "members"), rows...)
	out := runFilter(t, accountIn(pathAccount))
	html := renderSection(t, secAccount, out.Blocks[1].Content)
	if strings.Count(html, `action="/p/cart/reorder"`) != 10 || strings.Contains(html, "A-1001") {
		t.Errorf("want 10 orders without the 11th:\n%s", html)
	}
	wantAll(t, html, `<a href="/orders">Find older orders</a>`)
	golden(t, "cart_account_more", html)
}

// A8 and fail open: no block, and no order read, unless there is a member with orders.
func TestPageAccountLeavesThePageAlone(t *testing.T) {
	for name, c := range map[string]struct {
		visitor func() (string, error)
		rows    []string
	}{
		"no provider":    {nil, nil},
		"public":         {answer(`{"level":"public","tiers":[]}`), nil},
		"no orders":      {member("sub-1", "a@example.com", "members"), nil},
		"provider error": {func() (string, error) { return "", errors.New("boom") }, []string{accountRow(1, "paid")}},
	} {
		h, _ := accountHost(t, c.visitor, c.rows...)
		out := runFilter(t, accountIn(pathAccount))
		if len(out.Blocks) != 1 || out.Blocks[0].ID != "kit1" {
			t.Errorf("%s: blocks = %+v", name, out.Blocks)
		}
		if name != "no orders" && len(h.calls) != 0 {
			t.Errorf("%s: %d db calls, want none", name, len(h.calls))
		}
	}
}

func TestPageAccountDBErrorAndPanic(t *testing.T) {
	h, _ := accountHost(t, member("sub-1", "", "members"))
	h.answer = func(call) (string, error) { return "", errors.New("db down") }
	if out := runFilter(t, accountIn(pathAccount)); len(out.Blocks) != 1 {
		t.Errorf("db error: blocks = %+v", out.Blocks)
	}
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnAccessVisitor {
			panic("boom")
		}
		return inner(fn, args, out)
	}
	if out := runFilter(t, accountIn(pathAccount)); len(out.Blocks) != 1 {
		t.Errorf("panic: blocks = %+v", out.Blocks)
	}
}

// ISC-A-2: other pages never read the visitor.
func TestPageAccountOnlyOnAccountPath(t *testing.T) {
	_, reads := accountHost(t, member("sub-1", "", "members"), accountRow(1, "paid"))
	for _, path := range []string{"/products/tea", "/accounts", "/account/x", "/"} {
		runFilter(t, accountIn(path))
	}
	if *reads != 0 {
		t.Errorf("%d access.visitor reads on other pages", *reads)
	}
}

// The identity is the visitor core reports, never the request.
func TestPageAccountIgnoresRequestIdentity(t *testing.T) {
	h, _ := accountHost(t, member("sub-1", "", "members"), accountRow(1, "paid"))
	p := accountIn(pathAccount)
	p.Query = map[string]string{"email": "other@example.com", "subject": "sub-2"}
	p.Cookies = map[string]string{"email": "other@example.com"}
	runFilter(t, p)
	if args := h.calls[0].args; args[0] != "sub-1" || args[1] != "" {
		t.Errorf("query args = %v", args)
	}
}
