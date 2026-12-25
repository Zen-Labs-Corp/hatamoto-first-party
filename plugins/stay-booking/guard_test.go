package main

import (
	"errors"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// The guards of the whole flow: what no step may ever render, and what no log
// line may ever carry.

// stepHTML renders every section of the flow with each content the page tests
// use: every step, every notice, the refused and the failed states.
func stepHTML(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	add := func(name string, b sdk.Block) {
		t.Helper()
		out[name+" ("+b.Type+")"] = renderSection(t, b.Type, b.Content)
	}
	if page, _ := bookPage(t, twoPlanCell, searchQuery); len(page.Blocks) == 1 {
		add("results", page.Blocks[0])
	}
	add("search", searchForm(sdk.PageContext{}, stepState{}, testToday, "x").Blocks[0])
	for name, q := range map[string]map[string]string{"calendar": {"room": "h1"}, "calendar leave": {"room": "h1", "checkin": "2027-01-05"}} {
		cal, _ := calPage(t, calCell, q)
		add(name, cal.Blocks[0])
	}
	out["booking_search (booking_search)"] = renderSection(t, "booking_search", map[string]any{"note": "Best rate here"})
	out["room_from_price (room_from_price)"] = renderSection(t, "room_from_price", map[string]any{"room": "r1"})

	h := flowHost(t)
	add("rates", ratesPage(t, h, nil).Blocks[0])
	h.booking = screen4Booking
	add("details", detailsPage(t, h, nil).Blocks[0])
	add("details refused", detailsPage(t, h, map[string]string{"step": stepInvalid}).Blocks[0])

	out["pay (stay_pay)"] = renderSection(t, "stay_pay", map[string]any{"pay_href": "https://checkout.stripe.com/c/pay/x", "token": detailToken(), "amount": "EUR 5", "held_until": "10:00"})
	out["pay restart (stay_pay)"] = renderSection(t, "stay_pay", map[string]any{"restart": true, "token": detailToken(), "problem": "p"})

	pay := newPayHost(t, `"status":"held"`, `"status":"confirmed"`)
	add("confirmed", flowPage(t, pathConfirmed, nil).Blocks[0])
	_ = pay
	out["confirmed pending (stay_confirmed)"] = renderSection(t, "stay_confirmed", map[string]any{"pending": true, "reload_href": "/book/confirmed?t=x"})

	s := flowSettings{Base: defaultSettings(), ContactEmail: "desk@hotel.example", Phone: "+39 0583 000000"}
	for kind := range noticeText {
		add("notice "+kind, notice(sdk.PageContext{}, s, kind).Blocks[0])
	}

	m := manageHost(t)
	add("manage", managePage(t, m, nil).Blocks[0])
	for step := range manageSteps {
		add("manage "+step, managePage(t, m, map[string]string{"step": step}).Blocks[0])
	}
	old := now
	t.Cleanup(func() { now = old })
	now = func() time.Time { return time.Date(2027, 6, 10, 12, 0, 0, 0, time.UTC) }
	add("manage after deadline", managePage(t, m, nil).Blocks[0])
	now = old
	m.booking = confirmedCell(`"status":"confirmed"`, `"status":"cancelled"`)
	add("manage cancelled", managePage(t, m, nil).Blocks[0])
	for k, v := range checkinStepHTML(t) {
		out[k] = v
	}
	st := newStayHost(t)
	stayAt(t, "2027-06-19T10:00:00Z")
	for _, b := range stayPageOf(t, map[string]string{"t": detailToken()}).Blocks {
		add("stay open", b)
	}
	stayAt(t, "2027-06-01T10:00:00Z")
	add("stay locked", stayPageOf(t, map[string]string{"t": detailToken()}).Blocks[0])
	st.openErr = errors.New("no key")
	stayAt(t, "2027-06-19T10:00:00Z")
	add("stay unopened", stayPageOf(t, map[string]string{"t": detailToken()}).Blocks[0])
	return out
}

func TestNoScriptInAnyStep(t *testing.T) {
	handler := regexp.MustCompile(`\son\w+\s*=`)
	for name, html := range stepHTML(t) {
		low := strings.ToLower(html)
		if strings.TrimSpace(html) == "" {
			t.Errorf("%s renders nothing", name)
		}
		for _, bad := range []string{"<script", "javascript:", "formaction", "<textarea", "<iframe", "<style"} {
			if strings.Contains(low, bad) {
				t.Errorf("%s contains %q", name, bad)
			}
		}
		if handler.MatchString(low) {
			t.Errorf("%s has an inline event handler", name)
		}
	}
}

// Every section file is exercised by the fixtures above, so a new section
// cannot slip past the guards.
func TestEverySectionIsGuarded(t *testing.T) {
	files, err := filepath.Glob("sections/*.html")
	if err != nil || len(files) == 0 {
		t.Fatalf("no sections: %v", err)
	}
	rendered := stepHTML(t)
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".html")
		found := false
		for k := range rendered {
			found = found || strings.HasSuffix(k, "("+name+")")
		}
		if !found {
			t.Errorf("section %s has no fixture in stepHTML", name)
		}
	}
}

var (
	cardField  = regexp.MustCompile(`(?i)card|cvc|cvv|pan|number|expiry`)
	fieldNames = regexp.MustCompile(`<(?:input|select|button|textarea)\b[^>]*?\sname="([^"]*)"`)
)

// The plugin never asks for card data: payment is on Stripe's page.
func TestNoCardFields(t *testing.T) {
	seen := 0
	for name, html := range stepHTML(t) {
		for _, m := range fieldNames.FindAllStringSubmatch(html, -1) {
			seen++
			if cardField.MatchString(m[1]) {
				t.Errorf("%s has a field named %q", name, m[1])
			}
		}
	}
	if seen < 20 {
		t.Errorf("only %d fields found: the pattern or the fixtures are broken", seen)
	}
}

const askSentinel = "Could we move by a day"

// journeyLogs runs the paths that write log lines, with host errors whose text
// carries guest data, and returns every line logged.
func journeyLogs(t *testing.T) []string {
	t.Helper()
	var logs []string
	leak := func(code string) error {
		return &sdk.HostError{Code: code, Message: "Ana Lopez ana@example.com +34 600 000 000 " + detailToken() + " " + askSentinel}
	}

	m := newMailHost(t)
	m.settings = keysSettings // no contact email: owner mails are skipped
	m.put(4)
	for _, k := range []string{mailOwnerNew, mailConfirm, mailAsk} {
		_ = enqueueMail(k, 4, askSentinel)
	}
	m.sendErr = func(n int) error {
		if n == 1 {
			return leak(sdk.ErrInvalidArgument)
		}
		return nil
	}
	m.drain(t)
	inner := m.answer
	m.answer = func(c call) (string, error) { return "", leak(sdk.ErrUnavailable) }
	mailCron(8 * time.Second)
	maintain(time.Second)
	m.answer = inner
	logs = append(logs, m.logs...)

	c := newCancelHost(t)
	cin := c.answer
	c.answer = func(x call) (string, error) {
		if strings.Contains(x.sql, "INSERT INTO stay_mail_queue") {
			return "", leak(sdk.ErrUnavailable)
		}
		return cin(x)
	}
	post(t, cancelPost(nil))
	logs = append(logs, c.logs...)

	// The stay page with host errors that carry the stay info.
	sh := newStayHost(t)
	stayAt(t, "2027-06-19T10:00:00Z")
	stayPageOf(t, map[string]string{"t": detailToken()})
	sh.openErr = leak(sdk.ErrUnavailable)
	stayPageOf(t, map[string]string{"t": detailToken()})
	sInner := sh.answer
	sh.answer = func(x call) (string, error) {
		if strings.Contains(x.sql, "FROM stay_info WHERE room_type_id") {
			return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: stayTestAddress + " " + stayTestSpaced + " " + stayTestWifiPW}
		}
		return sInner(x)
	}
	stayPageOf(t, map[string]string{"t": detailToken()})
	logs = append(logs, sh.logs...)

	// Stripe trouble and a bad webhook leave no trace of the guest either.
	p := newPayHost(t)
	p.answers[stripeSess] = [2]string{"500", `{"error":"Ana Lopez ana@example.com"}`}
	post(t, detailsPost(nil, routeDetails))
	postHook(t, hookRequest(`{"id":"evt_x"}`, "t=1,v1=bad"))
	logs = append(logs, p.logs...)

	f := newFakeHost(t)
	f.entities = func(string, map[string]any) (string, error) { return "", errors.New("Ana Lopez ana@example.com") }
	_ = syncRooms()
	_ = onRoomUpdated(sdk.EntityEvent{ID: "r1", SchemaSlug: roomSchema})
	logs = append(logs, f.logs...)
	return logs
}

func TestNoGuestDataInLogs(t *testing.T) {
	logs := journeyLogs(t)
	if len(logs) < 5 {
		t.Fatalf("only %d log lines: the journey does not reach the logging paths", len(logs))
	}
	secret := detailSecret
	for _, l := range logs {
		for _, bad := range []string{"Ana", "Lopez", "ana@", "@example", "+34", "600", detailToken(), secret, askSentinel, stayTestAddress, stayTestSpaced, "4819", stayTestWifi, stayTestWifiPW, "token", "sk_", "whsec_", "Bearer"} {
			if strings.Contains(l, bad) {
				t.Errorf("log %q carries %q", l, bad)
			}
		}
		if tokenRe.MatchString(l) || regexp.MustCompile(`[0-9a-f]{32}`).MatchString(l) {
			t.Errorf("log %q carries a token or a secret", l)
		}
		if strings.Contains(l, "://") {
			t.Errorf("log %q carries a URL", l)
		}
	}
}

// The only identifiers a log line may carry besides fixed words are Stripe's
// own ids (cs_, pi_, re_) and room entry ids.
func TestLogsCarryOnlyStripeIDs(t *testing.T) {
	idLike := regexp.MustCompile(`\b[a-z]{2}_[A-Za-z0-9_]+`)
	for _, l := range journeyLogs(t) {
		for _, id := range idLike.FindAllString(l, -1) {
			if !regexp.MustCompile(`^(cs|pi|re)_[A-Za-z0-9_]+$`).MatchString(id) {
				t.Errorf("log %q carries the id %q", l, id)
			}
		}
	}
}
