package main

import (
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// textHost is a mail host whose stored email texts are set per kind. fail makes
// the template read answer with a host error.
type textHostT struct {
	*mailHostT
	texts map[string]string // kind -> jsonb cell
	fail  bool
	reads int
}

func newTextHost(t *testing.T) *textHostT {
	h := &textHostT{mailHostT: newMailHost(t), texts: map[string]string{}}
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "FROM stay_email_templates WHERE kind = $1") {
			h.reads++
			if h.fail {
				return "", &sdk.HostError{Code: sdk.ErrUnavailable, Message: "host unavailable"}
			}
			if cell, ok := h.texts[c.args[0].(string)]; ok {
				return cell, nil
			}
			return `null`, nil
		}
		return inner(c)
	}
	return h
}

func (h *textHostT) send(t *testing.T, kind string, mods ...string) outMail {
	t.Helper()
	h.put(4, mods...)
	_ = enqueueMail(kind, 4, "")
	h.drain(t)
	if len(h.sent) != 1 {
		t.Fatalf("sent %d mails", len(h.sent))
	}
	return h.sent[0]
}

func TestEmailTextsDefaults(t *testing.T) {
	h := newTextHost(t)
	m := h.send(t, mailConfirm)
	if m.Subject != "Booking confirmed AB-2345" || !strings.Contains(m.Text, "Hello Ana,\n\nYour booking AB-2345 is confirmed.\n") {
		t.Errorf("default confirmation:\n%s\n%s", m.Subject, m.Text)
	}
	if h.reads != 1 {
		t.Errorf("%d template reads for one mail, want 1", h.reads)
	}
	for _, kind := range emailKinds {
		subject, body := defaultEmail(kind)
		if subject == "" || body == "" {
			t.Errorf("%s has no default", kind)
		}
	}
}

func TestEmailTextsCustomKeepsRowsAndLinks(t *testing.T) {
	h := newTextHost(t)
	h.texts["confirmation"] = `{"subject":"Welcome {guest}, {code}","body":"Hi {guest}!\n\nSee you in {room} from {check_in}. Manage: {link} {unknown}"}`
	m := h.send(t, mailConfirm)
	if m.Subject != "Welcome Ana Lopez, AB-2345" {
		t.Errorf("subject = %q", m.Subject)
	}
	for _, want := range []string{"Hello Ana,\n\nHi Ana Lopez!\n\nSee you in Double from 19 Jun 2027. Manage: https://hotel.example/my-booking?",
		" {unknown}\n", "Booking: AB-2345", "Total: EUR 516.00", "Add to your calendar: https://hotel.example", "Free cancellation until", "Casa Azul"} {
		if !strings.Contains(m.Text, want) {
			t.Errorf("mail lacks %q:\n%s", want, m.Text)
		}
	}
	if strings.Contains(m.Text, "is confirmed.") {
		t.Errorf("the default lead is still there:\n%s", m.Text)
	}
	if !strings.Contains(m.HTML, "<p>Hi Ana Lopez!</p>") {
		t.Errorf("HTML:\n%s", m.HTML)
	}
}

func TestEmailTextsCancellationKeepsRefundLine(t *testing.T) {
	h := newTextHost(t)
	h.texts["cancellation"] = `{"subject":"Cancelled {code}","body":"We are sorry to see you go."}`
	m := h.send(t, mailCancel, `"status":"confirmed"`, `"status":"cancelled","refunded_cents":25800`)
	if m.Subject != "Cancelled AB-2345" || !strings.Contains(m.Text, "We are sorry to see you go.\n\nEUR 258.00 is refunded to the card you paid with.") {
		t.Errorf("custom cancellation:\n%s\n%s", m.Subject, m.Text)
	}
	if !strings.Contains(m.Text, "We hope to welcome you another time.") || !strings.Contains(m.Text, "Booking: AB-2345") {
		t.Errorf("the flow's rows and closing line changed:\n%s", m.Text)
	}
	// The confirmation text does not touch a cancellation mail.
	h2 := newTextHost(t)
	h2.texts["confirmation"] = `{"subject":"X","body":"Y"}`
	if m := h2.send(t, mailCancel, `"status":"confirmed"`, `"status":"cancelled"`); m.Subject != "Booking cancelled AB-2345" {
		t.Errorf("subject = %q", m.Subject)
	}
}

func TestEmailTextsNeverReExpandGuestValues(t *testing.T) {
	h := newTextHost(t)
	h.texts["confirmation"] = `{"subject":"For {guest}","body":"{guest} in {room}, {code}"}`
	h.put(4)
	h.bodies[4] = strings.Replace(h.bodies[4], `"guest_name":"Ana Lopez"`, `"guest_name":"{room} {code} <b>x</b>"`, 1)
	_ = enqueueMail(mailConfirm, 4, "")
	h.drain(t)
	m := h.sent[0]
	if m.Subject != "For {room} {code} <b>x</b>" {
		t.Errorf("subject = %q: a guest name that looks like a placeholder was expanded", m.Subject)
	}
	if !strings.Contains(m.Text, "{room} {code} <b>x</b> in Double, AB-2345") {
		t.Errorf("text:\n%s", m.Text)
	}
	if strings.Contains(m.HTML, "<b>x</b>") || !strings.Contains(m.HTML, "&lt;b&gt;x&lt;/b&gt;") {
		t.Errorf("the HTML part must escape the guest's text:\n%s", m.HTML)
	}
}

func TestEmailTextsReadErrorFallsBackToDefault(t *testing.T) {
	h := newTextHost(t)
	h.texts["confirmation"] = `{"subject":"Custom","body":"Custom"}`
	h.fail = true
	m := h.send(t, mailConfirm)
	if m.Subject != "Booking confirmed AB-2345" || !strings.Contains(m.Text, "Your booking AB-2345 is confirmed.") {
		t.Errorf("the mail must go with the default text:\n%s\n%s", m.Subject, m.Text)
	}
}

func TestEmailTextsRoutes(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) {
		return `[{"kind":"cancellation","subject":"Cancelled {code}","body":"Sorry."}]`, nil
	}
	status, body := adminGet(t, "/admin/emails", asOwner, nil)
	if status != http.StatusOK {
		t.Fatalf("%d %v", status, body)
	}
	emails := body["emails"].([]any)
	if len(emails) != 10 {
		t.Fatalf("emails = %v", emails)
	}
	if g := emails[3].(map[string]any); g["kind"] != "guide_ready" || g["custom"] != false || g["subject"] != "Your stay at {room} {code}" {
		t.Errorf("guide_ready = %v", g)
	}
	conf, canc, pre := emails[0].(map[string]any), emails[1].(map[string]any), emails[2].(map[string]any)
	if conf["kind"] != "confirmation" || conf["custom"] != false || conf["subject"] != "Booking confirmed {code}" {
		t.Errorf("confirmation = %v", conf)
	}
	if canc["custom"] != true || canc["subject"] != "Cancelled {code}" || len(canc["placeholders"].([]any)) != 6 {
		t.Errorf("cancellation = %v", canc)
	}
	if pre["kind"] != "pre_arrival" || pre["custom"] != false {
		t.Errorf("pre_arrival = %v", pre)
	}

	h.calls = nil
	status, _ = adminPost(t, "/admin/emails", nil, asOwner, `{"kind":"confirmation","op":"save","subject":" Hello {guest} ","body":"Line one\r\n\r\nLine two"}`)
	c := h.calls[0]
	if status != http.StatusOK || !strings.Contains(c.sql, "ON CONFLICT (kind) DO UPDATE") ||
		c.args[0] != "confirmation" || c.args[1] != "Hello {guest}" || c.args[2] != "Line one\n\nLine two" {
		t.Errorf("save: %d %.60q %v", status, c.sql, c.args)
	}
	h.calls = nil
	status, _ = adminPost(t, "/admin/emails", nil, asOwner, `{"kind":"pre_arrival","op":"reset"}`)
	if c := h.calls[0]; status != http.StatusOK || c.sql != `DELETE FROM stay_email_templates WHERE kind = $1` || c.args[0] != "pre_arrival" {
		t.Errorf("reset: %d %v", status, h.calls)
	}
	for name, in := range map[string]struct {
		body string
		want int
	}{
		"subject 201": {`{"kind":"confirmation","op":"save","subject":"` + strings.Repeat("a", 201) + `","body":"x"}`, 400},
		"no subject":  {`{"kind":"confirmation","op":"save","subject":" ","body":"x"}`, 400},
		"no body":     {`{"kind":"confirmation","op":"save","subject":"x","body":""}`, 400},
		"body 8001":   {`{"kind":"confirmation","op":"save","subject":"x","body":"` + strings.Repeat("a", 8001) + `"}`, 400},
		"unknown op":  {`{"kind":"confirmation","op":"drop"}`, 400},
		"no op":       {`{"kind":"confirmation"}`, 400},
		"unknown":     {`{"kind":"newsletter","op":"save","subject":"x","body":"y"}`, 404},
		"extra key":   {`{"kind":"confirmation","op":"reset","x":1}`, 400},
	} {
		h.calls = nil
		if status, _ := adminPost(t, "/admin/emails", nil, asOwner, in.body); status != in.want {
			t.Errorf("%s: %d, want %d", name, status, in.want)
		}
		if len(h.calls) != 0 {
			t.Errorf("%s reached the database", name)
		}
	}
	// 8000 characters is fine.
	if status, _ := adminPost(t, "/admin/emails", nil, asOwner, `{"kind":"confirmation","op":"save","subject":"x","body":"`+strings.Repeat("a", 8000)+`"}`); status != 200 {
		t.Errorf("8000 characters: %d", status)
	}
	// Editors and anonymous callers: 403, nothing read or written.
	h.calls = nil
	for _, u := range []*sdk.HTTPUser{asEditor, nil} {
		if status, _ := adminGet(t, "/admin/emails", u, nil); status != http.StatusForbidden {
			t.Errorf("GET as %v: %d", u, status)
		}
		if status, _ := adminPost(t, "/admin/emails", nil, u, `{"kind":"confirmation","op":"reset"}`); status != http.StatusForbidden {
			t.Errorf("POST as %v: %d", u, status)
		}
	}
	if len(h.calls) != 0 {
		t.Error("an editor reached the database")
	}
}

func TestEmailTextsPG(t *testing.T) {
	e := openPG(t)
	save := func(kind, subject, body string) int {
		status, _ := adminPost(t, "/admin/emails", nil, asOwner, `{"kind":"`+kind+`","op":"save","subject":"`+subject+`","body":"`+body+`"}`)
		return status
	}
	if save("confirmation", "First", "One") != 200 || save("confirmation", "Second {code}", "Two") != 200 {
		t.Fatal("save failed")
	}
	if n := count(t, e, `SELECT count(*) FROM stay_email_templates WHERE kind = 'confirmation' AND subject = 'Second {code}'`); n != 1 {
		t.Error("the second save did not replace the first")
	}
	subject, _, custom := emailText("confirmation", func() map[string]string { return map[string]string{"code": "AB-1"} })
	if !custom || subject != "Second AB-1" {
		t.Errorf("emailText = %q %v", subject, custom)
	}
	_, body := adminGet(t, "/admin/emails", asOwner, nil)
	if first := body["emails"].([]any)[0].(map[string]any); first["custom"] != true || first["body"] != "Two" {
		t.Errorf("list = %v", first)
	}
	adminPost(t, "/admin/emails", nil, asOwner, `{"kind":"confirmation","op":"reset"}`)
	if n := count(t, e, `SELECT count(*) FROM stay_email_templates`); n != 0 {
		t.Error("reset did not delete")
	}
	if status := save("confirmation", "", "x"); status != http.StatusBadRequest {
		t.Errorf("empty subject: %d", status)
	}
}

func TestEmailTextsBalanceKinds(t *testing.T) {
	h := newTextHost(t)
	h.texts["balance_due"] = `{"subject":"Pay up {code}","body":"Please settle {link}"}`
	m := h.send(t, mailBalanceDue, owedMods("2027-05-20")...)
	if m.Subject != "Pay up AB-2345" || !strings.Contains(m.Text, "Please settle https://hotel.example/my-booking?") ||
		!strings.Contains(m.Text, "Balance: EUR 423.50") || !strings.Contains(m.Text, "Due by: 20 May") {
		t.Errorf("custom balance_due:\n%s\n%s", m.Subject, m.Text)
	}
	// An owner text does not greet the owner as the guest.
	h2 := newTextHost(t)
	h2.texts["owner_balance_unpaid"] = `{"subject":"Open {code}","body":"{guest} still owes."}`
	m = h2.send(t, mailOwnerBalanceUnpaid, owedMods("2020-05-20")...)
	if m.To != "desk@hotel.example" || m.Subject != "Open AB-2345" || strings.Contains(m.Text, "Hello") || !strings.Contains(m.Text, "Ana Lopez still owes.") {
		t.Errorf("custom owner text:\n%s\n%s", m.Subject, m.Text)
	}
}
