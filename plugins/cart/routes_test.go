package main

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

const routeProduct = `{"id":"p1","schema_slug":"product","slug":"waffle-tea-towel","name":"Tea towel","status":"published","path":"/products/waffle-tea-towel",
 "attributes":{"price":20,"variants":[{"key":"moss","label":"Moss","price":14},{"key":"sand","label":"Sand"}]}}`

// routeHost is a fake host with one live cart holding the given lines.
type routeHost struct {
	*fakeHost
	live  bool
	lines string
	stock string
}

func newRouteHost(t *testing.T, product string) *routeHost {
	h := &routeHost{fakeHost: hostWithProduct(t, product), live: true, lines: `[]`, stock: `{"moss":5,"sand":5}`}
	h.settings = `{"currency":"GBP"}`
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlCartLive:
			return map[bool]string{true: "true", false: "false"}[h.live], nil
		case sqlCartLines:
			return h.lines, nil
		case sqlStock:
			return h.stock, nil
		}
		return "null", nil
	}
	return h
}

func (h *routeHost) execs() []call {
	var out []call
	for _, c := range h.calls {
		if c.fn == sdk.FnDBExec {
			out = append(out, c)
		}
	}
	return out
}

func (h *routeHost) total() int { return len(h.calls) + h.entityCalls }

type post struct {
	pattern string
	body    string
	headers map[string]string
	cookies map[string]string
	b64     string
}

func send(t *testing.T, p post) sdk.HTTPResponse {
	t.Helper()
	if p.headers == nil {
		p.headers = map[string]string{"content-type": "application/x-www-form-urlencoded"}
	}
	if p.cookies == nil {
		p.cookies = map[string]string{"cart": liveID}
	}
	in, _ := json.Marshal(sdk.HTTPRequest{Method: "POST", Path: p.pattern, Pattern: p.pattern, Headers: p.headers, Body: p.body, BodyB64: p.b64, Cookies: p.cookies})
	out, err := guest.Handle(guest.HTTPExport, in)
	if err != nil {
		t.Fatal(err)
	}
	var res sdk.HTTPResponse
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatal(err)
	}
	return res
}

func cookieNamed(res sdk.HTTPResponse, name string) (sdk.SetCookie, bool) {
	for _, c := range res.SetCookies {
		if c.Name == name {
			return c, true
		}
	}
	return sdk.SetCookie{}, false
}

func wantSee(t *testing.T, res sdk.HTTPResponse, loc, msg string) {
	t.Helper()
	if res.Status != 303 || res.Headers["Location"] != loc {
		t.Fatalf("response = %d %v, want 303 %s", res.Status, res.Headers, loc)
	}
	c, has := cookieNamed(res, "msg")
	if msg == "" && has || msg != "" && c.Value != msg {
		t.Errorf("msg cookie = %+v (%v), want %q", c, has, msg)
	}
}

func form(kv ...string) string {
	v := url.Values{}
	for i := 0; i < len(kv); i += 2 {
		v.Set(kv[i], kv[i+1])
	}
	return v.Encode()
}

// A2: the price and the redirect come from the entry, whatever the form says.
func TestRouteAddForgedPrice(t *testing.T) {
	h := newRouteHost(t, routeProduct)
	h.live = false
	res := send(t, post{pattern: "/add", cookies: map[string]string{"cart": "client-chosen"},
		body: form("entry", "p1", "variant", "moss", "qty", "1", "price", "1", "return_to", "https://evil.example/")})
	wantSee(t, res, "/products/waffle-tea-towel", "")
	c, ok := cookieNamed(res, "cart")
	if !ok || !validCartID(c.Value) || c.Value == "client-chosen" {
		t.Fatalf("cart cookie = %+v", c)
	}
	ex := h.execs()
	if len(ex) != 2 || ex[0].sql != sqlTouchCart || ex[1].sql != sqlUpsertLine {
		t.Fatalf("execs = %+v", ex)
	}
	if ex[1].args[0] != c.Value || ex[1].args[1] != "p1" || ex[1].args[2] != "moss" || ex[1].args[3] != float64(1) && ex[1].args[3] != 1 || ex[1].args[4] != int64(1400) {
		t.Errorf("upsert args = %#v", ex[1].args)
	}
	for _, call := range h.calls {
		for _, a := range call.args {
			if a == "client-chosen" {
				t.Errorf("client id reached %s", call.sql)
			}
		}
	}
}

func TestRouteAddAddsToExistingLine(t *testing.T) {
	h := newRouteHost(t, routeProduct)
	h.lines = `[{"product_id":"p1","variant_key":"moss","qty":2,"price_seen":1000}]`
	res := send(t, post{pattern: "/add", body: form("entry", "p1", "variant", "moss", "qty", "1")})
	wantSee(t, res, "/products/waffle-tea-towel", "")
	ex := h.execs()
	if len(ex) != 2 || ex[1].args[3] != 3 || ex[1].args[4] != int64(1400) {
		t.Errorf("execs = %+v", ex)
	}
	if c, _ := cookieNamed(res, "cart"); c.Value != liveID {
		t.Errorf("a live cart keeps its id, got %q", c.Value)
	}
}

// A3: every refusal is a 303 with the code and writes nothing.
func TestRouteAddRefusals(t *testing.T) {
	draft := strings.Replace(routeProduct, `"published"`, `"draft"`, 1)
	max2 := strings.Replace(routeProduct, `"price":20,`, `"price":20,"max_per_order":2,`, 1)
	for _, c := range []struct {
		name, product, body, msg, loc string
		entities                      func(map[string]any) (string, error)
	}{
		{"unknown variant", routeProduct, form("entry", "p1", "variant", "nope", "qty", "1"), "unknown", "/products/waffle-tea-towel", nil},
		{"bad variant key", routeProduct, form("entry", "p1", "variant", "BAD KEY", "qty", "1"), "unknown", "/cart", nil},
		{"variant on plain", strings.Replace(routeProduct, `"variants"`, `"x"`, 1), form("entry", "p1", "variant", "moss", "qty", "1"), "unknown", "/products/waffle-tea-towel", nil},
		{"draft", draft, form("entry", "p1", "variant", "moss", "qty", "1"), "gone", "/cart", nil},
		{"not found", routeProduct, form("entry", "p1", "variant", "moss", "qty", "1"), "gone", "/cart",
			func(map[string]any) (string, error) { return "", &sdk.HostError{Code: sdk.ErrNotFound} }},
		{"host down", routeProduct, form("entry", "p1", "variant", "moss", "qty", "1"), "error", "/cart",
			func(map[string]any) (string, error) { return "", &sdk.HostError{Code: sdk.ErrUnavailable} }},
		{"qty 0", routeProduct, form("entry", "p1", "variant", "moss", "qty", "0"), "qty99", "/products/waffle-tea-towel", nil},
		{"qty -1", routeProduct, form("entry", "p1", "variant", "moss", "qty", "-1"), "qty99", "/products/waffle-tea-towel", nil},
		{"qty 100", routeProduct, form("entry", "p1", "variant", "moss", "qty", "100"), "qty99", "/products/waffle-tea-towel", nil},
		{"qty text", routeProduct, form("entry", "p1", "variant", "moss", "qty", "two"), "qty99", "/cart", nil},
		{"over max", max2, form("entry", "p1", "variant", "moss", "qty", "3"), "max2", "/products/waffle-tea-towel", nil},
		{"product field", routeProduct, form("product", "p1", "variant", "moss", "qty", "1"), "gone", "/cart", nil},
		{"bad entry", routeProduct, form("entry", "p1;drop", "variant", "moss", "qty", "1"), "gone", "/cart", nil},
		{"over stock", routeProduct, form("entry", "p1", "variant", "moss", "qty", "6"), "stock5", "/products/waffle-tea-towel", nil},
	} {
		h := newRouteHost(t, c.product)
		if c.entities != nil {
			h.entities = c.entities
		}
		res := send(t, post{pattern: "/add", body: c.body})
		wantSee(t, res, c.loc, c.msg)
		if _, ok := cookieNamed(res, "cart"); ok {
			t.Errorf("%s: a refusal sets no cart cookie", c.name)
		}
		if n := len(h.execs()); n != 0 {
			t.Errorf("%s: %d db.exec calls, want 0", c.name, n)
		}
	}
}

func TestRouteAddSoldOutAndUntracked(t *testing.T) {
	h := newRouteHost(t, routeProduct)
	h.stock = `{}`
	wantSee(t, send(t, post{pattern: "/add", body: form("entry", "p1", "variant", "moss", "qty", "1")}), "/products/waffle-tea-towel", "soldout")
	h.settings = `{"new_product_stock":"untracked"}`
	wantSee(t, send(t, post{pattern: "/add", body: form("entry", "p1", "variant", "moss", "qty", "1")}), "/products/waffle-tea-towel", "")
	if len(h.execs()) != 2 {
		t.Errorf("untracked add wrote %d statements", len(h.execs()))
	}
}

// A7: step, minimum and limit count all variants of a product together.
func TestRouteRules(t *testing.T) {
	step2 := strings.Replace(routeProduct, `"price":20,`, `"price":20,"quantity_step":2,`, 1)
	min4 := strings.Replace(routeProduct, `"price":20,`, `"price":20,"min_per_order":4,`, 1)
	max5 := strings.Replace(routeProduct, `"price":20,`, `"price":20,"max_per_order":5,`, 1)
	owner := strings.Replace(routeProduct, `"price":20,`, `"price":20,"quantity_step":2,"max_per_order":5,`, 1)
	moss2 := `[{"product_id":"p1","variant_key":"moss","qty":2,"price_seen":1400}]`
	both2 := `[{"product_id":"p1","variant_key":"moss","qty":2,"price_seen":1400},{"product_id":"p1","variant_key":"sand","qty":2,"price_seen":2000}]`
	for _, c := range []struct {
		name, product, path, lines, body, msg string
		writes                                int
	}{
		{"step", step2, "/add", `[]`, form("entry", "p1", "variant", "moss", "qty", "3"), "step2", 0},
		{"step ok", step2, "/add", `[]`, form("entry", "p1", "variant", "moss", "qty", "4"), "", 2},
		{"min", min4, "/add", `[]`, form("entry", "p1", "variant", "moss", "qty", "2"), "min4", 0},
		{"min met by the other variant", min4, "/add", moss2, form("entry", "p1", "variant", "sand", "qty", "2"), "", 2},
		{"update counts both variants", max5, "/update", both2, form("entry", "p1", "variant", "sand", "qty", "4"), "max5", 0},
		{"update within the limit", max5, "/update", both2, form("entry", "p1", "variant", "sand", "qty", "3"), "", 2},
		{"owner conflict", owner, "/add", `[]`, form("entry", "p1", "variant", "moss", "qty", "2"), "owner", 0},
		{"defaults", routeProduct, "/add", `[]`, form("entry", "p1", "variant", "moss", "qty", "5"), "", 2},
	} {
		h := newRouteHost(t, c.product)
		h.lines = c.lines
		res := send(t, post{pattern: c.path, body: c.body})
		if got, _ := cookieNamed(res, "msg"); got.Value != c.msg {
			t.Errorf("%s: msg %q want %q", c.name, got.Value, c.msg)
		}
		if n := len(h.execs()); n != c.writes {
			t.Errorf("%s: %d writes, want %d", c.name, n, c.writes)
		}
	}
}

func TestRouteUpdate(t *testing.T) {
	h := newRouteHost(t, routeProduct)
	h.lines = `[{"product_id":"p1","variant_key":"moss","qty":2,"price_seen":900}]`
	res := send(t, post{pattern: "/update", body: form("entry", "p1", "variant", "moss", "qty", "4")})
	wantSee(t, res, "/cart", "")
	ex := h.execs()
	if len(ex) != 2 || ex[1].args[3] != 4 || ex[1].args[4] != int64(1400) {
		t.Errorf("execs = %+v", ex)
	}
	wantSee(t, send(t, post{pattern: "/update", body: form("entry", "p1", "variant", "sand", "qty", "1")}), "/cart", "gone")
	wantSee(t, send(t, post{pattern: "/update", body: form("entry", "p1", "variant", "moss", "qty", "0")}), "/cart", "qty99")
}

func TestRouteRemove(t *testing.T) {
	h := newRouteHost(t, routeProduct)
	h.lines = `[{"product_id":"p1","variant_key":"moss","qty":2,"price_seen":900}]`
	wantSee(t, send(t, post{pattern: "/remove", body: form("entry", "p1", "variant", "moss")}), "/cart", "")
	ex := h.execs()
	if len(ex) != 2 || ex[1].sql != sqlRemoveLine || ex[1].args[1] != "p1" || ex[1].args[2] != "moss" {
		t.Fatalf("execs = %+v", ex)
	}
	h.calls = nil
	wantSee(t, send(t, post{pattern: "/remove", body: form("entry", "p1", "variant", "sand")}), "/cart", "")
	if len(h.execs()) != 0 {
		t.Error("removing a line that is not there writes nothing")
	}
	h.live = false
	wantSee(t, send(t, post{pattern: "/remove", body: form("entry", "p1", "variant", "moss")}), "/cart", "")
	if len(h.execs()) != 0 {
		t.Error("no live cart, no write")
	}
	wantSee(t, send(t, post{pattern: "/remove", body: form("entry", "bad id", "variant", "moss")}), "/cart", "gone")
}

func TestRouteNote(t *testing.T) {
	h := newRouteHost(t, routeProduct)
	wantSee(t, send(t, post{pattern: "/note", body: form("note", "  leave\x00 at the \x07door\n ")}), "/cart", "")
	ex := h.execs()
	if len(ex) != 2 || ex[1].sql != sqlSetNote || ex[1].args[1] != "leave at the door" {
		t.Fatalf("execs = %+v", ex)
	}
	h.calls = nil
	wantSee(t, send(t, post{pattern: "/note", body: form("note", strings.Repeat("é", 501))}), "/cart", "note")
	if len(h.execs()) != 0 {
		t.Error("a long note writes nothing")
	}
	wantSee(t, send(t, post{pattern: "/note", body: form("note", strings.Repeat("é", 500))}), "/cart", "")
	if len(h.execs()) != 2 {
		t.Error("a note of 500 characters is stored")
	}
}

// § 8: a cross-site post is a 403 with no cookie and no host call; other
// values of the header, or none, are handled normally.
func TestRouteCrossSite(t *testing.T) {
	for _, pattern := range []string{"/add", "/update", "/remove", "/note", "/orders", "/gift-card", "/gift-card/apply"} {
		h := newRouteHost(t, routeProduct)
		h.lines = `[{"product_id":"p1","variant_key":"moss","qty":2,"price_seen":900}]`
		body := form("entry", "p1", "variant", "moss", "qty", "1", "note", "x")
		res := send(t, post{pattern: pattern, body: body, headers: map[string]string{"content-type": "application/x-www-form-urlencoded", "sec-fetch-site": "cross-site"}})
		if res.Status != 403 || len(res.SetCookies) != 0 || h.total() != 0 {
			t.Errorf("%s: cross-site = %d, %d cookies, %d host calls", pattern, res.Status, len(res.SetCookies), h.total())
		}
		for _, v := range []string{"same-origin", "same-site", "none", ""} {
			hdr := map[string]string{"content-type": "application/x-www-form-urlencoded"}
			if v != "" {
				hdr["Sec-Fetch-Site"] = v
			}
			if res := send(t, post{pattern: pattern, body: body, headers: hdr}); res.Status != 303 {
				t.Errorf("%s %q: status %d, want 303", pattern, v, res.Status)
			}
		}
	}
}

func TestRouteBadBodies(t *testing.T) {
	good := form("entry", "p1", "variant", "moss", "qty", "1")
	for name, p := range map[string]post{
		"content type": {pattern: "/add", body: good, headers: map[string]string{"content-type": "application/json"}},
		"no type":      {pattern: "/add", body: good, headers: map[string]string{"x": "y"}},
		"base64":       {pattern: "/add", body: good, b64: "AAAA"},
		"9 KiB":        {pattern: "/add", body: good + "&pad=" + strings.Repeat("a", 9*1024)},
	} {
		h := newRouteHost(t, routeProduct)
		res := send(t, p)
		wantSee(t, res, "/cart", "")
		if len(res.SetCookies) != 0 || h.total() != 0 {
			t.Errorf("%s: cookies %v, host calls %d", name, res.SetCookies, h.total())
		}
	}
}

func TestRouteUnknown(t *testing.T) {
	h := newRouteHost(t, routeProduct)
	// "/withdraw" is a real route, but a form without an order token is a plain
	// 404 that costs no host call.
	for _, pattern := range []string{"/order", "/withdraw", "/nope"} {
		if res := send(t, post{pattern: pattern, body: "a=b"}); res.Status != 404 || len(res.SetCookies) != 0 {
			t.Errorf("%s = %d", pattern, res.Status)
		}
	}
	if h.total() != 0 {
		t.Error("an unknown route calls no host function")
	}
}

// A client-chosen cart id that is not live never reaches an insert.
func TestRouteUnknownCartCookie(t *testing.T) {
	h := newRouteHost(t, routeProduct)
	h.live = false
	res := send(t, post{pattern: "/add", cookies: map[string]string{"cart": liveID}, body: form("entry", "p1", "variant", "moss", "qty", "1")})
	c, _ := cookieNamed(res, "cart")
	if !validCartID(c.Value) || c.Value == liveID {
		t.Fatalf("cookie = %+v", c)
	}
	for _, e := range h.execs() {
		if e.args[0] == liveID {
			t.Errorf("client id in %s", e.sql)
		}
	}
}

// A host failure while writing answers 303 with the error code, not an error page.
func TestRouteWriteError(t *testing.T) {
	h := newRouteHost(t, routeProduct)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if c.fn == sdk.FnDBExec {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable}
		}
		return inner(c)
	}
	wantSee(t, send(t, post{pattern: "/add", body: form("entry", "p1", "variant", "moss", "qty", "1")}), "/products/waffle-tea-towel", "error")
}

func TestSee303Guard(t *testing.T) {
	for _, bad := range []string{"", "//evil.example", "https://evil.example", "/a\\b", "/a\r\nSet-Cookie: x", "/\t/evil.example", "/a\x00b", "/a\x7fb"} {
		if got := see303(bad).Headers["Location"]; got != "/cart" {
			t.Errorf("see303(%q) = %q", bad, got)
		}
	}
}

// A note with no live cart is dropped: it creates no cart and sets no cookie.
func TestRouteNoteWithoutLiveCart(t *testing.T) {
	h := newRouteHost(t, routeProduct)
	h.live = false
	resp := send(t, post{pattern: "/note", cookies: map[string]string{"cart": liveID}, body: form("note", "hello")})
	wantSee(t, resp, "/cart", "")
	if len(h.execs()) != 0 || len(resp.SetCookies) != 0 {
		t.Errorf("execs %+v, cookies %+v", h.execs(), resp.SetCookies)
	}
}

func TestRouteCrossSiteCheckout(t *testing.T) {
	for _, pattern := range []string{"/checkout", "/pay"} {
		h := newRouteHost(t, routeProduct)
		res := send(t, post{pattern: pattern, body: form("do", "pay", "t", "0123456789abcdef0123456789abcdef"), headers: map[string]string{"content-type": "application/x-www-form-urlencoded", "sec-fetch-site": "cross-site"}})
		if res.Status != 403 || len(res.SetCookies) != 0 || h.total() != 0 {
			t.Errorf("%s: cross-site = %d, %d cookies, %d host calls", pattern, res.Status, len(res.SetCookies), h.total())
		}
	}
}

func TestReadSettingsLowStock(t *testing.T) {
	h := newFakeHost(t)
	for _, c := range []struct {
		raw  string
		low  int
		hour string
	}{
		{`{}`, 3, "08:00"},
		{`{"low_stock_threshold":0,"low_stock_hour":"23:59"}`, 0, "23:59"},
		{`{"low_stock_threshold":999,"low_stock_hour":"00:00"}`, 999, "00:00"},
		{`{"low_stock_threshold":-1,"low_stock_hour":"8:00"}`, 3, "08:00"},
		{`{"low_stock_threshold":1000,"low_stock_hour":"24:00"}`, 3, "08:00"},
		{`{"low_stock_threshold":2.5,"low_stock_hour":"08:60"}`, 3, "08:00"},
		{`{"low_stock_threshold":"5","low_stock_hour":8}`, 3, "08:00"},
	} {
		h.settings = c.raw
		s, err := readSettings()
		if err != nil || s.LowStock != c.low || s.LowStockHour != c.hour {
			t.Errorf("%s -> %d %q %v, want %d %q", c.raw, s.LowStock, s.LowStockHour, err, c.low, c.hour)
		}
	}
}

// A continue variant sells at zero stock, a deny one next to it does not.
func TestRouteAddContinueVariantAtZeroStock(t *testing.T) {
	h := newRouteHost(t, routeProduct)
	h.stock = `{"moss":0,"sand":0}`
	h.variants = func(call) (string, error) {
		return `{"options":[{"name":"Colour","values":["Moss","Sand"]}],"variants":[
 {"key":"moss","option1":"Moss","oversell":"continue","position":1},{"key":"sand","option1":"Sand","position":2}]}`, nil
	}
	wantSee(t, send(t, post{pattern: "/add", body: form("entry", "p1", "variant", "moss", "qty", "2")}), "/products/waffle-tea-towel", "")
	wantSee(t, send(t, post{pattern: "/add", body: form("entry", "p1", "variant", "sand", "qty", "1")}), "/products/waffle-tea-towel", "soldout")
}

const optionRows = `{"options":[{"name":"Colour","values":["Sand","Ink"]},{"name":"Size","values":["S","M","XL"]}],"variants":[
 {"key":"sand-s","option1":"Sand","option2":"S","position":1},
 {"key":"ink-m","option1":"Ink","option2":"M","price":1900,"position":2},
 {"key":"ink-xl","option1":"Ink","option2":"XL","price":2100,"position":3}]}`

func newOptionHost(t *testing.T) *routeHost {
	h := newRouteHost(t, routeProduct)
	h.stock = `{"sand-s":5,"ink-m":5,"ink-xl":0}`
	h.variants = func(call) (string, error) { return optionRows, nil }
	return h
}

func TestRouteAddByOptionValues(t *testing.T) {
	h := newOptionHost(t)
	body := form("entry", "p1", "o1", "Ink", "o2", " M ", "qty", "2", "price", "1", "variant", "sand-s")
	wantSee(t, send(t, post{pattern: "/add", body: body}), "/products/waffle-tea-towel", "")
	ex := h.execs()
	if len(ex) != 2 || ex[1].args[2] != "ink-m" || ex[1].args[4] != int64(1900) {
		t.Fatalf("execs = %+v", ex)
	}
}

// Choosing a continue pair by option values at zero stock adds the line (the
// back-ordered path) and returns to the product page without a refusal.
func TestRouteAddByOptionValuesContinueAtZero(t *testing.T) {
	h := newRouteHost(t, routeProduct)
	h.stock = `{"ink-xl":0}`
	h.variants = func(call) (string, error) {
		return `{"options":[{"name":"Colour","values":["Ink","Moss"]},{"name":"Size","values":["S","XL"]}],"variants":[
 {"key":"ink-s","option1":"Ink","option2":"S","position":1},
 {"key":"moss-xl","option1":"Moss","option2":"XL","price":2100,"oversell":"continue","oversell_text":"Ships from 20 Jan","position":2}]}`, nil
	}
	body := form("entry", "p1", "o1", "Moss", "o2", "XL", "qty", "1")
	wantSee(t, send(t, post{pattern: "/add", body: body}), "/products/waffle-tea-towel", "")
	ex := h.execs()
	if len(ex) != 2 || ex[1].args[2] != "moss-xl" || ex[1].args[3] != 1 || ex[1].args[4] != int64(2100) {
		t.Fatalf("execs = %+v", ex)
	}
}

func TestRouteAddOptionRefusals(t *testing.T) {
	cases := []struct{ name, body, msg string }{
		{"missing size", form("entry", "p1", "o1", "Ink", "o2", "", "qty", "1"), "option401"},
		{"missing colour", form("entry", "p1", "o2", "M", "qty", "1"), "option21"},
		{"no such pair", form("entry", "p1", "o1", "Sand", "o2", "XL", "qty", "1"), "unknown41"},
		{"no such value", form("entry", "p1", "o1", "Ink", "o2", "XXL", "qty", "1"), "unknown"},
		{"extra option", form("entry", "p1", "o1", "Ink", "o2", "M", "o3", "x", "qty", "1"), "unknown"},
		{"long value", form("entry", "p1", "o1", strings.Repeat("a", 41), "o2", "M", "qty", "1"), "unknown"},
		{"deny at zero", form("entry", "p1", "o1", "Ink", "o2", "XL", "qty", "1"), "soldout441"},
	}
	for _, c := range cases {
		h := newOptionHost(t)
		wantSee(t, send(t, post{pattern: "/add", body: c.body}), "/products/waffle-tea-towel", c.msg)
		if len(h.execs()) != 0 {
			t.Errorf("%s: refusal wrote %+v", c.name, h.execs())
		}
	}
}

// § 25: every input to POST /orders ends in the same 303, with no cookie, also a panic in the host.
func TestRouteOrdersOneAnswer(t *testing.T) {
	const orders = `[{"number":1042,"token":"` + testToken + `","created_at":"2026-12-01T10:00:00Z"}]`
	valid := form("email", "sam@example.com")
	cases := map[string]struct {
		p      post
		orders string
		panics bool
	}{
		"json type":     {p: post{pattern: "/orders", body: valid, headers: map[string]string{"content-type": "application/json"}}},
		"no type":       {p: post{pattern: "/orders", body: valid, headers: map[string]string{"x": "y"}}},
		"base64":        {p: post{pattern: "/orders", body: valid, b64: "AAAA"}},
		"9 KiB":         {p: post{pattern: "/orders", body: valid + "&pad=" + strings.Repeat("a", 9*1024)}},
		"invalid email": {p: post{pattern: "/orders", body: form("email", "nope")}},
		"no orders":     {p: post{pattern: "/orders", body: valid}, orders: "[]"},
		"orders found":  {p: post{pattern: "/orders", body: valid}, orders: orders},
		"host panics":   {p: post{pattern: "/orders", body: valid}, orders: orders, panics: true},
	}
	for name, c := range cases {
		h := newLookupHost(t, c.orders)
		if c.panics {
			callHost = func(string, any, any) error { panic("boom") }
		}
		res := send(t, c.p)
		wantSee(t, res, "/orders?sent=1", "")
		if len(res.SetCookies) != 0 {
			t.Errorf("%s: cookies %v", name, res.SetCookies)
		}
		if name == "orders found" && len(h.mails) != 1 {
			t.Errorf("%s: %d mails, want 1", name, len(h.mails))
		}
		if strings.HasPrefix(name, "9 KiB") || name == "json type" || name == "no type" || name == "base64" || name == "invalid email" {
			if len(h.calls) != 0 || len(h.mails) != 0 {
				t.Errorf("%s: host calls %d, mails %d", name, len(h.calls), len(h.mails))
			}
		}
	}
	// the other routes keep sending a bad body to the cart
	h := newRouteHost(t, routeProduct)
	res := send(t, post{pattern: "/add", body: "x=1", headers: map[string]string{"content-type": "application/json"}})
	wantSee(t, res, "/cart", "")
	_ = h
}

// storedPWYW names the pwyw argument of an upsert: its amount or NULL.
func storedPWYW(a any) string {
	if p, ok := a.(*int64); ok && p != nil {
		return strconv.FormatInt(*p, 10)
	}
	return "NULL"
}

// pwywVariants makes the product's variants pay what you want (moss, minimum
// 5.00, suggested 12.00) beside a fixed price one (sand).
func pwywVariants(h *routeHost) {
	h.variants = func(call) (string, error) {
		return `{"variants":[{"key":"moss","option1":"Moss","kind":"digital","pwyw_min":500,"pwyw_suggested":1200,"position":1},
 {"key":"sand","option1":"Sand","price":2000,"position":2}]}`, nil
	}
}

func TestRoutePWYWAdd(t *testing.T) {
	h := newRouteHost(t, routeProduct)
	pwywVariants(h)
	wantSee(t, send(t, post{pattern: "/add", body: form("entry", "p1", "variant", "moss", "qty", "1", "pwyw", "12.00")}), "/products/waffle-tea-towel", "")
	ex := h.execs()
	if len(ex) != 2 || ex[1].sql != sqlUpsertLine {
		t.Fatalf("execs = %+v", ex)
	}
	if ex[1].args[4] != int64(1200) || storedPWYW(ex[1].args[6]) != "1200" {
		t.Errorf("upsert args = %#v", ex[1].args)
	}
}

func TestRoutePWYWRefused(t *testing.T) {
	for _, amount := range []string{"4", "4.99", "", "abc", "-5", "1200.01", "1e3"} {
		h := newRouteHost(t, routeProduct)
		pwywVariants(h)
		wantSee(t, send(t, post{pattern: "/add", body: form("entry", "p1", "variant", "moss", "qty", "1", "pwyw", amount)}), "/products/waffle-tea-towel", "pwyw")
		if len(h.execs()) != 0 {
			t.Errorf("amount %q wrote %+v", amount, h.execs())
		}
	}
}

func TestRoutePWYWUpdateKeepsAmount(t *testing.T) {
	h := newRouteHost(t, routeProduct)
	pwywVariants(h)
	h.lines = `[{"product_id":"p1","variant_key":"moss","qty":1,"price_seen":900,"pwyw":900}]`
	wantSee(t, send(t, post{pattern: "/update", body: form("entry", "p1", "variant", "moss", "qty", "3", "pwyw", "7")}), "/cart", "")
	ex := h.execs()
	if len(ex) != 2 || ex[1].args[3] != 3 || ex[1].args[4] != int64(900) || storedPWYW(ex[1].args[6]) != "900" {
		t.Errorf("execs = %+v", ex)
	}
}

func TestRouteFixedVariantIgnoresPWYWField(t *testing.T) {
	h := newRouteHost(t, routeProduct)
	pwywVariants(h)
	wantSee(t, send(t, post{pattern: "/add", body: form("entry", "p1", "variant", "sand", "qty", "1", "pwyw", "1")}), "/products/waffle-tea-towel", "")
	ex := h.execs()
	if len(ex) != 2 || ex[1].args[4] != int64(2000) || storedPWYW(ex[1].args[6]) != "NULL" {
		t.Errorf("execs = %+v", ex)
	}
}

func TestStripeLocationOK(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://checkout.stripe.com/c/pay/cs_test_x#frag": true,
		"http://checkout.stripe.com/c/pay/x":               false,
		"https://checkout.stripe.com.evil.example/":        false,
		"https://checkout.stripe.com:443/":                 false,
		"https://user@checkout.stripe.com/":                false,
		"https://checkout.stripe.com\\@x/":                 false,
		"https://checkout.stripe.com/c/pay/a\tb":           false,
		"https://checkout.stripe.com/c/pay/a\nb":           false,
		"https://checkout.stripe.com/c/pay/a b":            false,
		"//checkout.stripe.com/":                           false,
		"https://checkout.stripe.com":                      false,
		"https://api.stripe.com/c/pay/x":                   false,
		"/checkout?step=pay":                               false,
		"":                                                 false,
	} {
		if got := stripeLocationOK(raw); got != want {
			t.Errorf("stripeLocationOK(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestSeeStripe(t *testing.T) {
	ck := cartCookie("abc")
	res := seeStripe("https://checkout.stripe.com/c/pay/cs_test_x", "/checkout?step=pay&t=x", ck)
	if res.Status != 303 || res.Headers["Location"] != "https://checkout.stripe.com/c/pay/cs_test_x" || res.Headers["Cache-Control"] != "no-store" || len(res.SetCookies) != 1 {
		t.Errorf("stripe answer = %+v", res)
	}
	res = seeStripe("https://evil.example/", "/checkout?step=pay&t=x", ck)
	if res.Headers["Location"] != "/checkout?step=pay&t=x" || len(res.SetCookies) != 1 {
		t.Errorf("fallback answer = %+v", res)
	}
	// see303 stays same-site only.
	if got := see303("https://checkout.stripe.com/x").Headers["Location"]; got != pathCart {
		t.Errorf("see303 let an absolute address through: %q", got)
	}
}

// giftVariants makes the product's moss variant a gift card beside a physical one.
func giftVariants(h *routeHost) {
	h.variants = func(call) (string, error) {
		return `{"variants":[{"key":"moss","option1":"Moss","kind":"gift_card","price":5000,"position":1},
 {"key":"sand","option1":"Sand","price":2000,"position":2}]}`, nil
	}
}

func TestRouteGiftAdd(t *testing.T) {
	h := newRouteHost(t, routeProduct)
	giftVariants(h)
	long := strings.Repeat("é", 600)
	wantSee(t, send(t, post{pattern: "/add", body: form("entry", "p1", "variant", "moss", "qty", "1",
		"gc_to", " friend@example.com ", "gc_msg", long, "gc_on", "2027-01-11")}), "/products/waffle-tea-towel", "")
	ex := h.execs()
	if len(ex) != 2 || ex[1].sql != sqlUpsertLine {
		t.Fatalf("execs = %+v", ex)
	}
	a := ex[1].args
	if a[7] != true || a[8] != "friend@example.com" || a[9] != strings.Repeat("é", 500) || a[10] != "2027-01-11" {
		t.Errorf("gift args = %#v", a[7:])
	}
}

func TestRouteGiftAddRefused(t *testing.T) {
	for name, c := range map[string]struct{ field, value, code string }{
		"too far":     {"gc_on", "2028-01-07", "gcdate"},
		"past":        {"gc_on", "2026-12-31", "gcdate"},
		"not a date":  {"gc_on", "soon", "gcdate"},
		"bad address": {"gc_to", "not an address", "email"},
	} {
		h := newRouteHost(t, routeProduct)
		giftVariants(h)
		wantSee(t, send(t, post{pattern: "/add", body: form("entry", "p1", "variant", "moss", "qty", "1", c.field, c.value)}), "/products/waffle-tea-towel", c.code)
		if len(h.execs()) != 0 {
			t.Errorf("%s wrote %+v", name, h.execs())
		}
	}
}

func TestRouteGiftDateEdges(t *testing.T) {
	for _, on := range []string{"2027-01-01", "2028-01-01"} {
		h := newRouteHost(t, routeProduct)
		giftVariants(h)
		wantSee(t, send(t, post{pattern: "/add", body: form("entry", "p1", "variant", "moss", "qty", "1", "gc_on", on)}), "/products/waffle-tea-towel", "")
		if ex := h.execs(); len(ex) != 2 || ex[1].args[10] != on {
			t.Errorf("%s: execs = %+v", on, ex)
		}
	}
}

func TestRouteGiftFieldsIgnoredForOtherVariants(t *testing.T) {
	h := newRouteHost(t, routeProduct)
	giftVariants(h)
	wantSee(t, send(t, post{pattern: "/add", body: form("entry", "p1", "variant", "sand", "qty", "1", "gc_to", "bad", "gc_on", "soon", "gc_msg", "hi")}), "/products/waffle-tea-towel", "")
	ex := h.execs()
	if len(ex) != 2 || ex[1].args[7] != false || ex[1].args[8] != "" || ex[1].args[10] != "" {
		t.Errorf("execs = %+v", ex)
	}
}

func TestRouteGiftUpdateKeepsRecipient(t *testing.T) {
	h := newRouteHost(t, routeProduct)
	giftVariants(h)
	h.lines = `[{"product_id":"p1","variant_key":"moss","qty":1,"price_seen":5000,"gift_to":"a@example.com"}]`
	wantSee(t, send(t, post{pattern: "/update", body: form("entry", "p1", "variant", "moss", "qty", "2", "gc_to", "b@example.com")}), "/cart", "")
	if ex := h.execs(); len(ex) != 2 || ex[1].args[7] != false {
		t.Errorf("execs = %+v", ex)
	}
}

func TestRouteReorderGuards(t *testing.T) {
	h := newRouteHost(t, routeProduct)
	h.visitor = member("sub-1", "", "members")
	res := send(t, post{pattern: routeReorder, body: form("t", testToken),
		headers: map[string]string{"content-type": "application/x-www-form-urlencoded", "Sec-Fetch-Site": "cross-site"}})
	if res.Status != 403 || len(res.SetCookies) != 0 || len(h.calls) != 0 {
		t.Errorf("cross-site = %d %+v, %d calls", res.Status, res.SetCookies, len(h.calls))
	}
	res = send(t, post{pattern: routeReorder, body: `{"t":"x"}`, headers: map[string]string{"content-type": "application/json"}})
	wantSee(t, res, "/cart", "")
	if len(h.calls) != 0 {
		t.Errorf("a bad content type ran %d queries", len(h.calls))
	}
}
