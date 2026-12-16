package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// manageHost serves a confirmed booking a week away and records the cancel
// and change statements. cancelOut and changeOut are their answers.
type manageHost struct {
	*flowHost
	cancelOut, changeOut string
	cancels, changes     []call
}

func newManageHost(t *testing.T) *manageHost {
	h := &manageHost{flowHost: newFlowHost(t, nil), cancelOut: `{"cancelled":true}`, changeOut: `{"changed":true}`}
	h.booking = bookingJSON("confirmed", `,"seq":3,"pay_kind":"none","currency":"EUR"`)
	setNow(t, time.Unix(1799000000, 0).Add(-7*24*time.Hour))
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch {
		case strings.HasPrefix(c.sql, "WITH b AS (UPDATE tb_bookings SET status = 'cancelled'"):
			h.cancels = append(h.cancels, c)
			return h.cancelOut, nil
		case strings.HasPrefix(c.sql, "WITH n AS (SELECT $3"):
			h.changes = append(h.changes, c)
			return h.changeOut, nil
		}
		return inner(c)
	}
	return h
}

func manageForm(route string, kv ...string) sdk.HTTPRequest {
	return formPost(route, append([]string{"t", strings.Repeat("a", 32)}, kv...)...)
}

func TestCancelRoute(t *testing.T) {
	h := newManageHost(t)
	var cancelled []int64
	afterCancel = func(id int64) { cancelled = append(cancelled, id) }
	t.Cleanup(func() { afterCancel = func(int64) {} })
	res, _ := serve(manageForm("/my-booking/cancel"))
	path, q := location(t, res)
	if path != "/my-reservation" || q.Get("step") != "cancelled" || q.Get("t") != strings.Repeat("a", 32) {
		t.Errorf("cancel: %s?%v", path, q)
	}
	if len(h.cancels) != 1 || h.cancels[0].args[3] != float64(3) && h.cancels[0].args[3] != 3 {
		t.Errorf("cancel statements = %+v", h.cancels)
	}
	if len(cancelled) != 1 || cancelled[0] != 9 {
		t.Errorf("afterCancel = %v", cancelled)
	}
	// Nothing to cancel and already cancelled: the page says cancelled, no second mail.
	h.cancelOut = `{"cancelled":false}`
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, bookingStatusSQL[:30]) {
			return `"cancelled"`, nil
		}
		return inner(c)
	}
	res, _ = serve(manageForm("/my-booking/cancel"))
	if _, q := location(t, res); q.Get("step") != "cancelled" || len(cancelled) != 1 {
		t.Errorf("repeat: %v %v", q, cancelled)
	}
}

func TestCancelRouteLateAndUnknown(t *testing.T) {
	h := newManageHost(t)
	h.cancelOut = `{"cancelled":false}`
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, bookingStatusSQL[:30]) {
			return `"confirmed"`, nil
		}
		return inner(c)
	}
	setNow(t, time.Unix(1799000000, 0).Add(-time.Hour))
	res, _ := serve(manageForm("/my-booking/cancel"))
	if _, q := location(t, res); q.Get("step") != "late" {
		t.Errorf("late: %v", q)
	}
	h.booking = "null"
	res, _ = serve(manageForm("/my-booking/cancel"))
	if path, q := location(t, res); path != "/my-reservation" || len(q) != 0 {
		t.Errorf("unknown: %s?%v", path, q)
	}
	// Rules shared with the other posts.
	req := manageForm("/my-booking/cancel")
	req.Headers["origin"] = "https://evil.example"
	if res, _ := serve(req); res.Status != http.StatusForbidden {
		t.Errorf("origin: %d", res.Status)
	}
}

func TestChangeRoute(t *testing.T) {
	h := newManageHost(t)
	var changed []int64
	afterChange = func(id int64) { changed = append(changed, id) }
	t.Cleanup(func() { afterChange = func(int64) {} })
	post := func(party string) sdk.HTTPResponse {
		res, _ := serve(manageForm("/my-booking/change", "date", "2027-01-15", "party", party, "service", "1", "time", "20:00"))
		return res
	}
	path, q := location(t, post("2"))
	if path != "/my-reservation" || q.Get("step") != "changed" || len(h.changes) != 1 || len(changed) != 1 {
		t.Fatalf("change: %s?%v %d %v", path, q, len(h.changes), changed)
	}
	if got := h.changes[0].args[15]; got != float64(3) && got != 3 {
		t.Errorf("seq argument = %v (%T)", got, got)
	}
	// Lost to a concurrent change on every try: reads again, then gives up politely.
	h.changeOut = `{"changed":false}`
	if _, q := location(t, post("2")); q.Get("step") != "late" {
		t.Errorf("not changed: %v", q)
	}
	if len(h.changes) != 1+manageTries {
		t.Errorf("tries = %d", len(h.changes)-1)
	}
	// A party above the limit goes to the enquiry.
	if path, q := location(t, post("12")); path != "/enquire" || q.Get("party") != "12" {
		t.Errorf("large: %s?%v", path, q)
	}
	if _, q := location(t, post("0")); q.Get("step") != "invalid" {
		t.Errorf("zero party: %v", q)
	}
	// Past the cut-off nothing runs.
	h.changeOut = `{"changed":true}`
	n := len(h.changes)
	setNow(t, time.Unix(1799000000, 0).Add(-time.Hour))
	if _, q := location(t, post("2")); q.Get("step") != "late" || len(h.changes) != n {
		t.Errorf("late: %v", q)
	}
}

func TestManagePage(t *testing.T) {
	tok := strings.Repeat("a", 32)
	h := newManageHost(t)
	out, _ := pageFilter(pageIn("/my-reservation", map[string]string{"t": tok}))
	b := placed(t, out, "tb_manage")
	if b.Content["can_change"] != true || b.Content["ref"] != "TB-1001" || b.Content["ics_href"] == nil {
		t.Errorf("content = %v", b.Content)
	}
	html := renderSection(t, "tb_manage", b.Content)
	assertFlowMarkup(t, "tb_manage", html)
	if !strings.Contains(html, `action="/p/table-booking/my-booking/cancel"`) || strings.Contains(html, `my-booking/change`) {
		t.Error("the form set is wrong before a search")
	}
	// A search lists times, each its own change form.
	out, _ = pageFilter(pageIn("/my-reservation", map[string]string{"t": tok, "date": "2027-01-15", "party": "2"}))
	html = renderSection(t, "tb_manage", placed(t, out, "tb_manage").Content)
	if n := strings.Count(html, `action="/p/table-booking/my-booking/change"`); n != 9 {
		t.Errorf("%d change forms, want 9", n)
	}
	// Inside the cut-off: no forms, only the late text.
	setNow(t, time.Unix(1799000000, 0).Add(-time.Hour))
	out, _ = pageFilter(pageIn("/my-reservation", map[string]string{"t": tok}))
	html = renderSection(t, "tb_manage", placed(t, out, "tb_manage").Content)
	if strings.Contains(html, "my-booking/") || !strings.Contains(html, "too close") && !strings.Contains(html, "too_late") && !strings.Contains(html, "no longer be changed") {
		t.Errorf("late page: %s", markup(html))
	}
	// Cancelled and unknown bookings get a notice that tells them apart only by title.
	h.booking = bookingJSON("cancelled", "")
	out, _ = pageFilter(pageIn("/my-reservation", map[string]string{"t": tok}))
	if b := placed(t, out, "tb_notice"); b.Content["title"] != "This booking was cancelled" {
		t.Errorf("cancelled: %v", b.Content)
	}
	h.booking = "null"
	out, _ = pageFilter(pageIn("/my-reservation", map[string]string{"t": tok}))
	if b := placed(t, out, "tb_notice"); b.Content["title"] != "Booking not found" {
		t.Errorf("unknown: %v", b.Content)
	}
}

func TestCancelMoneyText(t *testing.T) {
	at := time.Unix(1800000000, 0)
	setNow(t, at)
	by := func(d time.Duration) int64 { return at.Add(d).Unix() }
	cases := []struct {
		b    bookingView
		want string
	}{
		{bookingView{}, ""},
		{bookingView{PayKind: "deposit", PayCents: 6000, Currency: "EUR", CancelByUnix: by(time.Hour)}, "Cancel now: your €60 deposit is refunded."},
		{bookingView{PayKind: "deposit", PayCents: 6000, Currency: "EUR", CancelByUnix: by(-time.Hour)}, "Cancel now: your €60 deposit is kept."},
		{bookingView{PayKind: "prepaid", PayCents: 17000, Currency: "EUR", CancelByUnix: by(time.Hour)}, "Cancel now: your payment of €170 is refunded."},
		{bookingView{PayKind: "guarantee", NoShowFee: 4000, Currency: "EUR", CancelByUnix: by(time.Hour)}, "Cancel now: no no-show fee will be charged."},
		{bookingView{PayKind: "guarantee", NoShowFee: 4000, Currency: "EUR", CancelByUnix: by(-time.Hour)}, "Cancel now: the no-show fee of €40 may still be charged."},
	}
	for _, c := range cases {
		if got := cancelMoneyText(&c.b); got != c.want {
			t.Errorf("%+v: %q, want %q", c.b, got, c.want)
		}
	}
}
