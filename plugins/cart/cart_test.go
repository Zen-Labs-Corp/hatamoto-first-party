package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/cart/cartmath"
)

const liveID = "0123456789abcdef0123456789abcdef"

func TestCartIDs(t *testing.T) {
	a, err := newCartID()
	b, _ := newCartID()
	if err != nil || !validCartID(a) || a == b {
		t.Fatalf("ids %q %q %v", a, b, err)
	}
	for _, bad := range []string{"", "xyz", liveID + "0", strings.ToUpper(liveID), liveID[:31], "0123456789abcdef0123456789abcdeg"} {
		if validCartID(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

// A5: a missing, malformed or unknown cart id gets a new id; a live one is kept.
func TestCartWriteID(t *testing.T) {
	for _, c := range []struct {
		name, cookie string
		live         string
		wantSame     bool
		wantCalls    int
	}{
		{"missing", "", "false", false, 0},
		{"short", "xyz", "false", false, 0},
		{"too long", liveID + "0", "false", false, 0},
		{"uppercase", strings.ToUpper(liveID), "false", false, 0},
		{"unknown", liveID, "false", false, 1},
		{"live", liveID, "true", true, 1},
	} {
		h := newFakeHost(t)
		h.answer = func(call) (string, error) { return c.live, nil }
		id, err := writeCart(c.cookie)
		if err != nil || !validCartID(id) {
			t.Fatalf("%s: id %q err %v", c.name, id, err)
		}
		if (id == c.cookie) != c.wantSame {
			t.Errorf("%s: id %q, cookie %q", c.name, id, c.cookie)
		}
		if len(h.calls) != c.wantCalls {
			t.Errorf("%s: %d db calls, want %d", c.name, len(h.calls), c.wantCalls)
		}
		for _, call := range h.calls {
			if call.sql != sqlCartLive || call.args[0] != c.cookie || call.args[1] != "2026-12-02T12:00:00Z" {
				t.Errorf("%s: call %+v", c.name, call)
			}
		}
	}
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "", errors.New("db down") }
	if _, err := writeCart(liveID); err == nil {
		t.Error("a database error must surface")
	}
}

func TestCartStore(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlCartLines:
			return `[{"product_id":"p1","variant_key":"moss","qty":2,"price_seen":1400}]`, nil
		case sqlCartNote:
			return `"leave at the door"`, nil
		case sqlCartCount:
			return `3`, nil
		}
		return "null", nil
	}
	lines, err := loadLines(liveID)
	if err != nil || len(lines) != 1 || lines[0] != (cartLine{ProductID: "p1", VariantKey: "moss", Qty: 2, PriceSeen: 1400}) {
		t.Errorf("lines = %+v, %v", lines, err)
	}
	if note, err := loadNote(liveID); err != nil || note != "leave at the door" {
		t.Errorf("note = %q, %v", note, err)
	}
	if n := inCartQty(liveID, "p1"); n != 3 {
		t.Errorf("inCartQty = %d", n)
	}
	h.calls = nil
	if n := inCartQty("bogus", "p1"); n != 0 || len(h.calls) != 0 {
		t.Errorf("malformed cookie: %d, %d calls", n, len(h.calls))
	}

	if err := saveLine(liveID, "p1", "moss", 2, 1400, nil, nil); err != nil {
		t.Fatal(err)
	}
	if len(h.calls) != 2 || h.calls[0].sql != sqlTouchCart || h.calls[1].sql != sqlUpsertLine {
		t.Fatalf("calls = %+v", h.calls)
	}
	up := h.calls[1].args
	if up[0] != liveID || up[1] != "p1" || up[2] != "moss" || up[3] != 2 || up[4] != int64(1400) || up[5] != "2027-01-01T12:00:00Z" {
		t.Errorf("upsert args = %v", up)
	}
	h.calls = nil
	if err := saveLine(liveID, "p1", "moss", 1, 5000, nil, &giftLineInput{To: "a@example.com", Msg: "hi", On: "2027-02-01"}); err != nil {
		t.Fatal(err)
	}
	if up := h.calls[1].args; up[7] != true || up[8] != "a@example.com" || up[9] != "hi" || up[10] != "2027-02-01" {
		t.Errorf("gift upsert args = %v", up)
	}
	h.calls = nil
	if err := deleteLine(liveID, "p1", "moss"); err != nil || len(h.calls) != 2 || h.calls[1].sql != sqlRemoveLine {
		t.Errorf("delete calls = %+v, %v", h.calls, err)
	}
	h.calls = nil
	if err := saveNote(liveID, "hi"); err != nil || len(h.calls) != 2 || h.calls[1].sql != sqlSetNote || h.calls[1].args[1] != "hi" {
		t.Errorf("note calls = %+v, %v", h.calls, err)
	}
}

func TestLoadLinesGiftFields(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		return `[{"product_id":"p1","variant_key":"moss","qty":1,"price_seen":5000,"pwyw":null,"gift_to":"a@example.com","gift_msg":"hi","gift_on":"2027-02-01"}]`, nil
	}
	lines, err := loadLines(liveID)
	want := cartLine{ProductID: "p1", VariantKey: "moss", Qty: 1, PriceSeen: 5000, GiftTo: "a@example.com", GiftMsg: "hi", GiftOn: "2027-02-01"}
	if err != nil || len(lines) != 1 || lines[0] != want {
		t.Errorf("lines = %+v, %v", lines, err)
	}
}

func TestCartStatementsPassGuard(t *testing.T) {
	for _, s := range []string{sqlCartLive, sqlCartLines, sqlCartNote, sqlCartCount, sqlTouchCart, sqlUpsertLine, sqlRemoveLine, sqlSetNote, sqlPruneCarts} {
		assertGuardWords(t, s)
	}
}

func TestCartCookies(t *testing.T) {
	c := cartCookie(liveID)
	if c.Name != "cart" || c.Value != liveID || c.MaxAge != 2592000 || c.Path != "/" {
		t.Errorf("cart cookie = %+v", c)
	}
	m := msgCookie(cartmath.Refusal{Code: "step", N: 6})
	if m.Name != "msg" || m.Value != "step6" || m.MaxAge != 60 {
		t.Errorf("msg cookie = %+v", m)
	}
	if v := msgCookie(cartmath.Refusal{Code: "gone"}).Value; v != "gone" {
		t.Errorf("no number: %q", v)
	}
	if c := clearMsg(); c.Name != "msg" || c.Value != "" || c.MaxAge != 1 {
		t.Errorf("clear = %+v", c)
	}
}

func TestMsgParse(t *testing.T) {
	for _, c := range []struct {
		in   string
		code string
		n    int
		ok   bool
	}{{"step6", "step", 6, true}, {"gone", "gone", 0, true}, {"stock12", "stock", 12, true}, {"max999", "max", 999, true}, {"max9999", "max", 9999, true},
		{"STEP6", "", 0, false}, {"step12345", "", 0, false}, {"nope", "", 0, false}, {"", "", 0, false}, {"6", "", 0, false}, {"step 6", "", 0, false}} {
		code, n, ok := parseMsg(c.in)
		if code != c.code || n != c.n || ok != c.ok {
			t.Errorf("parseMsg(%q) = %q,%d,%v", c.in, code, n, ok)
		}
	}
	if got := messageFor("step", 6); got != "This item is sold in 6s." {
		t.Errorf("step text %q", got)
	}
	if got := messageFor("gone", 0); got != "This item is no longer available." {
		t.Errorf("gone text %q", got)
	}
	if messageFor("nope", 1) != "" {
		t.Error("unknown code has text")
	}
}

func TestMsgGiftCardCodes(t *testing.T) {
	if c, n, ok := parseMsg("gcbal999999999"); !ok || c != "gcbal" || n != 999999999 {
		t.Errorf("gcbal999999999 = %q,%d,%v", c, n, ok)
	}
	for _, in := range []string{"qty12345", "gcbal1234567890", "gcnone12345"} {
		if _, _, ok := parseMsg(in); ok {
			t.Errorf("parseMsg(%q) is a message", in)
		}
	}
	for code, want := range map[string]string{
		"gcnone": "We could not find a card with that code.",
		"gctax":  "With automatic tax, a gift card must pay the whole order.",
		"gcdate": "Choose a send date within the next 365 days.",
	} {
		if c, n, ok := parseMsg(code); !ok || c != code || n != 0 || messageFor(code, 0) != want {
			t.Errorf("%s = %q,%d,%v %q", code, c, n, ok, messageFor(code, 0))
		}
	}
	if got := messageForCur("gcbal", 2550, "EUR"); got != "Balance: "+cartmath.Full(2550, "EUR")+"." {
		t.Errorf("gcbal text %q", got)
	}
	if got := messageFor("gcbal", 2550); got != "Balance: 25.50." {
		t.Errorf("gcbal plain text %q", got)
	}
	if v := msgCookie(cartmath.Refusal{Code: "gcbal", N: 999999999}).Value; v != "gcbal999999999" {
		t.Errorf("cookie %q", v)
	}
}

func TestEveryMsgCodeIsInContract(t *testing.T) {
	doc := readFile(t, "CONTRACT.md")
	for code := range msgText {
		if !strings.Contains(doc, "`"+code+"`") {
			t.Errorf("code %q is not in CONTRACT.md", code)
		}
	}
}

// A note that looks like JSON is still just text: it must read back as typed.
func TestLoadNoteJSONLookingText(t *testing.T) {
	h := newFakeHost(t)
	for _, note := range []string{"[Gift] no receipt", `{"a":1} please`, "[x]", "{no prices}"} {
		h.answer = func(call) (string, error) { return fmt.Sprintf("%q", note), nil }
		if got, err := loadNote(liveID); err != nil || got != note {
			t.Errorf("loadNote(%q) = %q, %v", note, got, err)
		}
	}
}

// Every refusal number the rules can produce survives the cookie round trip.
func TestMsgRoundTripMax(t *testing.T) {
	for _, n := range []int{1, 999, 1000, 9999} {
		v := msgCookie(cartmath.Refusal{Code: "max", N: n}).Value
		if code, got, ok := parseMsg(v); !ok || code != "max" || got != n {
			t.Errorf("max %d: cookie %q parsed as %q,%d,%v", n, v, code, got, ok)
		}
	}
}

func TestMsgCheckoutCodes(t *testing.T) {
	for _, code := range []string{"method", "region", "ticks", "payment", "pwyw", "consent", "dl"} {
		if c, n, ok := parseMsg(code); !ok || c != code || n != 0 {
			t.Errorf("parseMsg(%q) = %q,%d,%v", code, c, n, ok)
		}
		if messageFor(code, 0) == "" {
			t.Errorf("no text for %q", code)
		}
		if v := msgCookie(cartmath.Refusal{Code: code}).Value; v != code {
			t.Errorf("cookie for %q = %q", code, v)
		}
	}
}
