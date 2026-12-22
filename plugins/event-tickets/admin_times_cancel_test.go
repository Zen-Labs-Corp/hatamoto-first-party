package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// cancelHost fakes the cancel statement and the reads of the mail composer.
type cancelHost struct {
	answer string // answer of the cancel statement
	slot   string // answer of readSlotFacts
	order  string // answer of readOrderMail
	calls  []call
}

func newCancelHost(t *testing.T) *cancelHost {
	h := &cancelHost{
		answer: `{"done":true,"mails":2,"status":"cancelled","left":3}`,
		slot:   `{"starts_at":"2037-06-09T13:00:00Z","ends_at":"2037-06-09T14:00:00Z","status":"cancelled","reason":"storm warning","tz":"UTC"}`,
		order:  `{"event_id":"e1","name":"Ana","email":"ana@example.com","total_cents":2000,"currency":"EUR","status":"paid"}`,
	}
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		sql, _ := a["sql"].(string)
		ar, _ := a["args"].([]any)
		h.calls = append(h.calls, call{fn, sql, ar})
		cell := func(v string) error { return jsonInto(`{"rows":[[`+v+`]]}`, out) }
		switch {
		case fn == sdk.FnSettingsGet:
			return jsonInto(`{"sender_name":"Harbour Co","site_url":"https://example.org"}`, out)
		case fn == sdk.FnEntitiesGet:
			return jsonInto(`{"id":"e1","schema_slug":"page","name":"Harbour walk","status":"published","url":"/harbour"}`, out)
		case strings.HasPrefix(sql, "WITH s AS (UPDATE slots SET status = 'cancelled'"):
			return cell(h.answer)
		case strings.Contains(sql, "FROM schedules WHERE entity_id"):
			return cell(`true`)
		case strings.Contains(sql, "'reason'"):
			return cell(h.slot)
		case strings.Contains(sql, "jsonb_build_object('event_id'"):
			return cell(h.order)
		case strings.HasPrefix(sql, "DELETE FROM email_sends"):
			return nil
		}
		t.Errorf("unexpected host call %q %q", fn, sql)
		return nil
	}
	return h
}

func TestCancelTimeIsOwnerOnly(t *testing.T) {
	h := newCancelHost(t)
	if code, _ := post(t, "/admin/times/{id}/cancel", "4", editor, `{"reason":"storm"}`); code != 403 {
		t.Errorf("editor: %d", code)
	}
	if len(h.calls) != 0 {
		t.Errorf("editor reached the database: %+v", h.calls)
	}
}

func TestCancelTime(t *testing.T) {
	h := newCancelHost(t)
	code, body := post(t, "/admin/times/{id}/cancel", "4", owner, `{"reason":" storm warning "}`)
	if code != 200 || body["ok"] != true || body["status"] != "cancelled" || !same(body["mails"], 2) || !same(body["left"], 3) {
		t.Fatalf("%d %v", code, body)
	}
	var st *call
	for i := range h.calls {
		if strings.Contains(h.calls[i].sql, "'slot_cancelled'") {
			st = &h.calls[i]
		}
	}
	if st == nil || !strings.Contains(st.sql, "status <> 'cancelled'") || len(st.args) != 2 || !same(st.args[0], 4) || !same(st.args[1], "storm warning") {
		t.Fatalf("statement %+v", st)
	}
	if !strings.Contains(st.sql, "o.status IN ('paid', 'confirmed')") {
		t.Errorf("mail audience: %s", st.sql)
	}
}

func TestCancelTimeTwiceAndEdges(t *testing.T) {
	h := newCancelHost(t)
	h.answer = `{"done":false,"mails":0,"status":"cancelled","left":1}`
	code, body := post(t, "/admin/times/{id}/cancel", "4", owner, `{"reason":"storm"}`)
	if code != 200 || body["already"] != true || !same(body["left"], 1) || body["mails"] != nil {
		t.Errorf("repeat: %d %v", code, body)
	}
	h.answer = `{"done":false,"mails":0,"status":null,"left":0}`
	if code, _ := post(t, "/admin/times/{id}/cancel", "4", owner, `{"reason":"storm"}`); code != 404 {
		t.Errorf("gone: %d", code)
	}
	h.answer = `{"done":false,"mails":0,"status":"open","left":0}`
	if code, _ := post(t, "/admin/times/{id}/cancel", "4", owner, `{"reason":"storm"}`); code != 409 {
		t.Errorf("over: %d", code)
	}
	for _, b := range []string{`{"reason":""}`, `{"reason":"   "}`, `{"reason":"` + strings.Repeat("x", 501) + `"}`} {
		if code, _ := post(t, "/admin/times/{id}/cancel", "4", owner, b); code != 422 {
			t.Errorf("reason %.20s: %d", b, code)
		}
	}
	if code, _ := post(t, "/admin/times/{id}/cancel", "4", owner, `{"reason":"x","extra":1}`); code != 400 {
		t.Errorf("unknown key: %d", code)
	}
	if code, _ := post(t, "/admin/times/{id}/cancel", "x", owner, `{"reason":"x"}`); code != 400 {
		t.Errorf("bad id: %d", code)
	}
}

func TestComposeSlotCancelled(t *testing.T) {
	h := newCancelHost(t)
	m, ok, err := composeSlotCancelled(sendRow{ID: 9, Kind: "slot_cancelled", RefID: 4, OrderID: 7, EventID: "e1", Code: "c"})
	if err != nil || !ok {
		t.Fatalf("ok %v err %v", ok, err)
	}
	if m.To != "ana@example.com" || !strings.HasPrefix(m.Subject, "Cancelled: Harbour walk, ") {
		t.Errorf("mail %q %q", m.To, m.Subject)
	}
	for _, want := range []string{"Reason: storm warning", "https://example.org/harbour", "refunded in full", "Hello Ana,"} {
		if !strings.Contains(m.Text, want) || !strings.Contains(m.HTML, want) {
			t.Errorf("mail lacks %q:\n%s\n%s", want, m.Text, m.HTML)
		}
	}
	for _, bad := range []string{"/u/", "nsubscribe", "20.00", "€"} {
		if strings.Contains(m.Text, bad) || strings.Contains(m.HTML, bad) {
			t.Errorf("mail has %q", bad)
		}
	}

	h.order = `{"event_id":"e1","name":"Ana","email":"ana@example.com","total_cents":0}`
	m, _, _ = composeSlotCancelled(sendRow{ID: 9, RefID: 4, OrderID: 7, EventID: "e1"})
	if strings.Contains(m.Text, "refunded") {
		t.Errorf("a free booking mentions a refund: %s", m.Text)
	}

	h.slot = `{"starts_at":"2037-06-09T13:00:00Z","ends_at":"2037-06-09T14:00:00Z","status":"open"}`
	h.calls = nil
	if _, ok, err := composeSlotCancelled(sendRow{ID: 9, RefID: 4, OrderID: 7, EventID: "e1"}); ok || err != nil {
		t.Errorf("open time: ok %v err %v", ok, err)
	}
	last := h.calls[len(h.calls)-1]
	if !strings.HasPrefix(last.sql, "DELETE FROM email_sends") || !same(last.args[0], 9) {
		t.Errorf("queued row not deleted: %+v", last)
	}
}
