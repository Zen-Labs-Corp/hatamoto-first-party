package main

import (
	"bytes"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// flowHost is holdHost plus the site origin, the booking lookup and the
// confirm statement.
type flowHost struct {
	*fakeHost
	booking   string // the bookingByToken answer: a JSON object or null
	outcome   string // the confirm outcome
	confirmed int    // confirm statements run
}

func newFlowHost(t *testing.T, holdAnswer func(n int) (string, error)) *flowHost {
	if holdAnswer == nil {
		holdAnswer = func(int) (string, error) { return heldAnswer, nil }
	}
	h := &flowHost{fakeHost: holdHost(t, holdAnswer), booking: "null", outcome: "confirmed"}
	h.entities = func(string, map[string]any) (string, error) { return `{"url":"https://example.com/reserve"}`, nil }
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch {
		case strings.HasPrefix(c.sql, "SELECT COALESCE((SELECT to_jsonb(r)"):
			return h.booking, nil
		case strings.HasPrefix(c.sql, "WITH h AS (SELECT id FROM tb_holds"):
			h.confirmed++
			return `{"outcome":"` + h.outcome + `"}`, nil
		case strings.HasPrefix(c.sql, "SELECT to_jsonb((SELECT status"):
			return `"expired"`, nil
		}
		return inner(c)
	}
	return h
}

// freshToken is a form token issued a minute ago under the key holdHost serves.
func freshToken() string {
	orig := now
	now = func() time.Time { return orig().Add(-time.Minute) }
	defer func() { now = orig }()
	return formToken(bytes.Repeat([]byte{0xab}, 32))
}

func formPost(pattern string, kv ...string) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: "POST", Pattern: pattern,
		Headers: map[string]string{"content-type": "application/x-www-form-urlencoded", "origin": "https://example.com"},
		Body:    form(kv...).Encode()}
}

func holdPost(extra ...string) sdk.HTTPRequest {
	kv := []string{"date", "2027-01-15", "time", "19:00", "party", "2", "area", "inside", "service", "1", "ft", freshToken()}
	return formPost("/book/hold", append(kv, extra...)...)
}

// location is the redirect target of a 303 as path and query.
func location(t *testing.T, res sdk.HTTPResponse) (string, url.Values) {
	t.Helper()
	if res.Status != http.StatusSeeOther || res.Headers["Cache-Control"] != "no-store" {
		t.Fatalf("got %d %q, want a 303 with no-store", res.Status, res.Body)
	}
	u, err := url.Parse(res.Headers["Location"])
	if err != nil || u.Host != "" || !strings.HasPrefix(u.Path, "/") {
		t.Fatalf("Location %q is not a same-site path", res.Headers["Location"])
	}
	return u.Path, u.Query()
}

func TestPartyAboveLimitGoesToEnquire(t *testing.T) {
	h := newFlowHost(t, nil)
	// The search form target.
	res, _ := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/slots", Query: map[string][]string{"date": {"2027-01-15"}, "party": {"12"}, "time": {"19:30"}, "area": {"inside"}}})
	path, q := location(t, res)
	if path != "/enquire" || q.Get("date") != "2027-01-15" || q.Get("time") != "19:30" || q.Get("party") != "12" || q.Get("area") != "" {
		t.Errorf("GET /slots: %s?%v", path, q)
	}
	// A tampered hold post.
	res, _ = serve(holdPost("party", "12"))
	path, q = location(t, res)
	if path != "/enquire" || q.Get("date") != "2027-01-15" || q.Get("time") != "19:00" || q.Get("party") != "12" {
		t.Errorf("POST hold: %s?%v", path, q)
	}
	if n := len(holdCalls(h.fakeHost)); n != 0 {
		t.Errorf("%d hold statements for a party above the limit", n)
	}
	// Within the limit the search goes on to the times page.
	res, _ = serve(sdk.HTTPRequest{Method: "GET", Pattern: "/slots", Query: map[string][]string{"date": {"2027-01-15"}, "party": {"4"}, "area": {"inside"}, "service": {"x"}}})
	if path, q = location(t, res); path != "/reserve" || q.Get("party") != "4" || q.Get("area") != "inside" || q.Get("step") != "" {
		t.Errorf("GET /slots within limit: %s?%v", path, q)
	}
	// A bad search says so on the page and echoes nothing.
	res, _ = serve(sdk.HTTPRequest{Method: "GET", Pattern: "/slots", Query: map[string][]string{"date": {"<script>"}, "party": {"2"}}})
	if path, q = location(t, res); path != "/reserve" || q.Get("step") != "invalid" || q.Get("date") != "" {
		t.Errorf("GET /slots bad date: %s?%v", path, q)
	}
}

func TestHoldHoneypotAndStaleToken(t *testing.T) {
	for name, req := range map[string]sdk.HTTPRequest{
		"honeypot":    holdPost("website", "http://spam.example"),
		"stale token": formPost("/book/hold", "date", "2027-01-15", "time", "19:00", "party", "2", "service", "1", "ft", func() string { return formToken(bytes.Repeat([]byte{0xab}, 32)) }()),
		"forged":      formPost("/book/hold", "date", "2027-01-15", "time", "19:00", "party", "2", "service", "1", "ft", "1700000000000.00"),
		"no token":    formPost("/book/hold", "date", "2027-01-15", "time", "19:00", "party", "2", "service", "1"),
	} {
		h := newFlowHost(t, nil)
		res, _ := serve(req)
		path, q := location(t, res)
		if path != "/reserve" || q.Get("step") != "" || q.Get("date") != "2027-01-15" || q.Get("party") != "2" {
			t.Errorf("%s: %s?%v", name, path, q)
		}
		if n := len(holdCalls(h.fakeHost)); n != 0 {
			t.Errorf("%s ran %d hold statements", name, n)
		}
	}
	// A token that was used before comes back to the search too.
	h := newFlowHost(t, nil)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "WITH used AS") {
			return `false`, nil
		}
		return inner(c)
	}
	res, _ := serve(holdPost())
	if path, q := location(t, res); path != "/reserve" || q.Get("step") != "" || len(holdCalls(h.fakeHost)) != 0 {
		t.Errorf("used token: %s?%v", path, q)
	}
}

func TestHoldRedirectsToDetails(t *testing.T) {
	h := newFlowHost(t, nil)
	res, _ := serve(holdPost())
	path, q := location(t, res)
	if path != "/reserve/details" || !tokenRe.MatchString(q.Get("t")) || len(q) != 1 {
		t.Fatalf("held: %s?%v", path, q)
	}
	calls := holdCalls(h.fakeHost)
	if len(calls) != 1 || calls[0].args[7] != "[11]" {
		t.Fatalf("hold statements: %v", calls)
	}
	// The area filter reaches the allocation: the only area is "inside".
	res, _ = serve(holdPost("area", "terrace"))
	if path, q := location(t, res); path != "/reserve" || q.Get("step") != "taken" || q.Get("area") != "terrace" {
		t.Errorf("no table in the area: %s?%v", path, q)
	}
	for name, tc := range map[string]struct {
		answer func(int) (string, error)
		step   string
	}{
		"lost": {func(int) (string, error) {
			return "", &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: `database: violates check constraint "tb_holds_taken_chk"`}
		}, "taken"},
		"error": {func(int) (string, error) {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "secret db text"}
		}, "error"},
	} {
		newFlowHost(t, tc.answer)
		res, _ := serve(holdPost())
		path, q := location(t, res)
		if path != "/reserve" || q.Get("step") != tc.step || strings.Contains(res.Headers["Location"], "secret") {
			t.Errorf("%s: %s?%v", name, path, q)
		}
	}
	h = newFlowHost(t, nil)
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "SELECT to_jsonb((SELECT count(*) FROM tb_holds") {
			return `true`, nil
		}
		return inner(c)
	}
	res, _ = serve(holdPost())
	if path, q := location(t, res); path != "/reserve" || q.Get("step") != "busy" {
		t.Errorf("busy: %s?%v", path, q)
	}
}

const heldBooking = `{"id":9,"status":"held","service_id":1,"service_name":"Dinner","starts":1799000000,"ends":1799005400,"party":2,"confirm_text":""}`

func detailsPost(extra ...string) sdk.HTTPRequest {
	kv := []string{"t", strings.Repeat("a", 32), "name", "Ana Reis", "email", "ana@example.com"}
	return formPost("/book/details", append(kv, extra...)...)
}

func TestDetailsLapsedGoesBack(t *testing.T) {
	h := newFlowHost(t, nil)
	// An unknown token.
	res, _ := serve(detailsPost())
	if path, q := location(t, res); path != "/reserve" || q.Get("step") != "lapsed" {
		t.Errorf("unknown token: %s?%v", path, q)
	}
	// A booking whose hold ended goes back to its own search.
	h.booking = strings.Replace(heldBooking, `"held"`, `"expired"`, 1)
	res, _ = serve(detailsPost())
	path, q := location(t, res)
	if path != "/reserve" || q.Get("step") != "lapsed" || q.Get("party") != "2" || q.Get("date") == "" {
		t.Errorf("expired: %s?%v", path, q)
	}
	// Lost to a takeover at confirm.
	h.booking, h.outcome = heldBooking, "lapsed"
	res, _ = serve(detailsPost())
	if path, q := location(t, res); path != "/reserve" || q.Get("step") != "lapsed" {
		t.Errorf("lapsed at confirm: %s?%v", path, q)
	}
}

func TestDetailsConfirmFlow(t *testing.T) {
	h := newFlowHost(t, nil)
	h.booking = heldBooking
	var confirmedIDs []int64
	afterConfirm = func(id int64) { confirmedIDs = append(confirmedIDs, id) }
	t.Cleanup(func() { afterConfirm = func(int64) {} })
	res, _ := serve(detailsPost("notes", "vegan"))
	path, q := location(t, res)
	if path != "/reserve/confirmed" || q.Get("t") != strings.Repeat("a", 32) || q.Get("step") != "" || len(confirmedIDs) != 1 || confirmedIDs[0] != 9 {
		t.Errorf("confirmed: %s?%v %v", path, q, confirmedIDs)
	}
	// Bad fields go back to the form with the field named, and confirm nothing.
	h.confirmed = 0
	res, _ = serve(detailsPost("email", "nope"))
	if path, q := location(t, res); path != "/reserve/details" || q.Get("step") != "email" || q.Get("t") == "" || h.confirmed != 0 {
		t.Errorf("bad email: %s?%v", path, q)
	}
	// A second confirm of a confirmed booking shows the confirmation again.
	h.booking = strings.Replace(heldBooking, `"held"`, `"confirmed"`, 1)
	res, _ = serve(detailsPost())
	if path, _ := location(t, res); path != "/reserve/confirmed" || h.confirmed != 0 {
		t.Errorf("already confirmed: %s", path)
	}
	// Sealing unavailable: confirmed, the page says the note was not kept.
	h.booking, h.sealOff = heldBooking, true
	res, _ = serve(detailsPost("notes", "vegan"))
	if path, q := location(t, res); path != "/reserve/confirmed" || q.Get("step") != "nonote" {
		t.Errorf("no seal: %s?%v", path, q)
	}
}

func TestFormRules(t *testing.T) {
	h := newFlowHost(t, nil)
	h.booking = heldBooking
	ok := detailsPost()
	for name, tc := range map[string]struct {
		mod  func(r *sdk.HTTPRequest)
		want int
	}{
		"json body":    {func(r *sdk.HTTPRequest) { r.Headers["content-type"] = "application/json" }, http.StatusUnsupportedMediaType},
		"no content":   {func(r *sdk.HTTPRequest) { delete(r.Headers, "content-type") }, http.StatusUnsupportedMediaType},
		"too big":      {func(r *sdk.HTTPRequest) { r.Body = "x=" + strings.Repeat("a", maxFormBody) }, http.StatusRequestEntityTooLarge},
		"other origin": {func(r *sdk.HTTPRequest) { r.Headers["origin"] = "https://evil.example" }, http.StatusForbidden},
		"base64":       {func(r *sdk.HTTPRequest) { r.BodyB64 = "eD0x" }, http.StatusBadRequest},
		"unparsable":   {func(r *sdk.HTTPRequest) { r.Body = "a=%zz" }, http.StatusBadRequest},
		"mixed-case ctype": {func(r *sdk.HTTPRequest) {
			delete(r.Headers, "content-type")
			r.Headers["Content-Type"] = "Application/X-WWW-Form-Urlencoded; charset=utf-8"
		}, 0},
		"no origin": {func(r *sdk.HTTPRequest) { delete(r.Headers, "origin") }, 0},
	} {
		for _, route := range []string{"/book/hold", "/book/details"} {
			req := ok
			req.Pattern = route
			req.Headers = map[string]string{"content-type": ok.Headers["content-type"], "origin": ok.Headers["origin"]}
			tc.mod(&req)
			res, _ := serve(req)
			if tc.want == 0 {
				if res.Status != http.StatusSeeOther {
					t.Errorf("%s %s: %d, want a redirect", name, route, res.Status)
				}
				continue
			}
			if res.Status != tc.want || res.Headers["Cache-Control"] != "no-store" {
				t.Errorf("%s %s: %d, want %d", name, route, res.Status, tc.want)
			}
		}
	}
	// Without a known site origin no post is accepted.
	h.entities = nil
	if res, _ := serve(ok); res.Status != http.StatusServiceUnavailable {
		t.Errorf("unknown origin: %d", res.Status)
	}
}
