package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const reminderRow = `{"id":4,"order_id":9,"email":"sam@example.test","items":[{"name":"Tee","variant_label":"Moss","qty":2},{"name":"Mug","variant_label":"","qty":1}]}`

// reminderHost answers the recovery counts, the origin and the claim: rows are
// handed out one per claim, then null.
func reminderHost(t *testing.T, origin string, rows ...string) *fakeHost {
	h := newFakeHost(t)
	h.settings = `{"shop_name":"Moss & Co"}`
	h.entities = func(map[string]any) (string, error) { return `{"url":"` + origin + `/checkout"}`, nil }
	h.answer = func(c call) (string, error) {
		switch c.sql {
		case sqlRecoveryCounts:
			return `{"mails":0,"confirms":0}`, nil
		case sqlClaimReminder:
			if len(rows) == 0 {
				return "null", nil
			}
			r := rows[0]
			rows = rows[1:]
			return r, nil
		}
		return "null", nil
	}
	return h
}

func (h *fakeHost) execArgs(sql string) [][]any {
	var out [][]any
	for _, c := range h.calls {
		if c.sql == sql {
			out = append(out, c.args)
		}
	}
	return out
}

func TestReminderSendsOneMailWithLinksAndHeaders(t *testing.T) {
	h := reminderHost(t, "https://shop.example.test", reminderRow)
	recoverMail(never)
	if len(h.mails) != 1 {
		t.Fatalf("%d mails", len(h.mails))
	}
	m := h.mails[0]
	claim := h.execArgs(sqlClaimReminder)
	hash, _ := claim[0][2].(string)
	hdr, _ := m["headers"].(map[string]string)
	unsub := hdr[sdk.HeaderListUnsubscribe]
	token := strings.TrimSuffix(strings.TrimPrefix(unsub, "<https://shop.example.test/p/cart/remind/unsubscribe?t="), ">")
	if tokenHash(token) != hash || len(token) != 32 {
		t.Fatalf("header %q does not carry the token of the claim (%s)", unsub, hash)
	}
	if hdr[sdk.HeaderListUnsubscribePost] != sdk.ListUnsubscribeOneClick {
		t.Errorf("headers = %v", hdr)
	}
	text, _ := m["text"].(string)
	for _, want := range []string{"Tee (Moss): × 2", "Mug: × 1", "https://shop.example.test/cart?t=" + token, "https://shop.example.test/unsubscribe?t=" + token, "Moss & Co"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	if to, _ := m["to"].([]string); len(to) != 1 || to[0] != "sam@example.test" {
		t.Errorf("to = %v", m["to"])
	}
	// The mail goes on the order timeline by kind, never by address.
	ev := h.execArgs(sqlMailEvent)
	if len(ev) != 1 || ev[0][0] != int64(9) || ev[0][2] != mailCheckoutReminder {
		t.Errorf("timeline = %v", ev)
	}
	for _, l := range h.logs {
		if strings.Contains(l, "@") || strings.Contains(l, token) {
			t.Errorf("log %q", l)
		}
	}
}

func TestReminderWithoutHTTPSOriginHasNoHeaders(t *testing.T) {
	h := reminderHost(t, "http://shop.example.test", reminderRow)
	recoverMail(never)
	if len(h.mails) != 1 {
		t.Fatalf("%d mails", len(h.mails))
	}
	if _, ok := h.mails[0]["headers"]; ok {
		t.Errorf("headers over http: %v", h.mails[0]["headers"])
	}
	if text, _ := h.mails[0]["text"].(string); !strings.Contains(text, "http://shop.example.test/unsubscribe?t=") {
		t.Errorf("the body link is missing:\n%s", text)
	}
}

func TestReminderWithoutSiteOriginSendsNothingAndUnclaims(t *testing.T) {
	h := reminderHost(t, "", reminderRow, reminderRow)
	h.entities = nil
	recoverMail(never)
	if len(h.mails) != 0 || len(h.execArgs(sqlUnclaimReminder)) != 1 || len(h.execArgs(sqlClaimReminder)) != 1 {
		t.Errorf("mails %d, unclaims %d, claims %d", len(h.mails), len(h.execArgs(sqlUnclaimReminder)), len(h.execArgs(sqlClaimReminder)))
	}
}

func TestReminderStopsAndUnclaimsWhenTheHostLimits(t *testing.T) {
	for _, code := range []string{sdk.ErrRateLimited, sdk.ErrUnavailable} {
		h := reminderHost(t, "https://shop.example.test", reminderRow, reminderRow)
		orig := callHost
		callHost = func(fn string, args, out any) error {
			if fn == sdk.FnMailSend {
				return &sdk.HostError{Code: code}
			}
			return orig(fn, args, out)
		}
		recoverMail(never)
		callHost = orig
		if un := h.execArgs(sqlUnclaimReminder); len(un) != 1 || un[0][0] != int64(4) || len(h.execArgs(sqlClaimReminder)) != 1 {
			t.Errorf("%s: unclaims %v, claims %d", code, un, len(h.execArgs(sqlClaimReminder)))
		}
	}
}

// Any other failure leaves the row marked: a marketing mail is never sent twice.
func TestReminderOtherFailureStaysMarked(t *testing.T) {
	h := reminderHost(t, "https://shop.example.test", reminderRow, reminderRow)
	orig := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnMailSend {
			return &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "sam@example.test"}
		}
		return orig(fn, args, out)
	}
	recoverMail(never)
	callHost = orig
	if len(h.execArgs(sqlUnclaimReminder)) != 0 || len(h.execArgs(sqlClaimReminder)) != 3 {
		t.Errorf("unclaims %d, claims %d", len(h.execArgs(sqlUnclaimReminder)), len(h.execArgs(sqlClaimReminder)))
	}
	for _, l := range h.logs {
		if strings.Contains(l, "@") {
			t.Errorf("log %q", l)
		}
	}
}

func TestReminderStaysWithinTheBudget(t *testing.T) {
	h := reminderHost(t, "https://shop.example.test", reminderRow, reminderRow, reminderRow)
	base := h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlRecoveryCounts {
			return fmt.Sprintf(`{"mails":%d,"confirms":0}`, maxRecoveryMailsHour-2), nil
		}
		return base(c)
	}
	recoverMail(never)
	if len(h.mails) != 2 {
		t.Errorf("%d mails, want 2 (the hour had room for 2)", len(h.mails))
	}
	h = reminderHost(t, "https://shop.example.test", reminderRow)
	base = h.answer
	h.answer = func(c call) (string, error) {
		if c.sql == sqlRecoveryCounts {
			return fmt.Sprintf(`{"mails":%d,"confirms":0}`, maxRecoveryMailsHour), nil
		}
		return base(c)
	}
	recoverMail(never)
	if len(h.mails) != 0 || len(h.execArgs(sqlClaimReminder)) != 0 {
		t.Errorf("a spent hour sent %d mails", len(h.mails))
	}
}

func TestReminderSkipsAnInvalidAddress(t *testing.T) {
	bad := strings.Replace(reminderRow, "sam@example.test", "not an address", 1)
	h := reminderHost(t, "https://shop.example.test", bad, reminderRow)
	recoverMail(never)
	if len(h.mails) != 1 {
		t.Errorf("%d mails, want 1", len(h.mails))
	}
}

func TestReminderStatements(t *testing.T) {
	for _, s := range []string{sqlQueueReminders, sqlDropStaleReminders, sqlClaimReminder, sqlUnclaimReminder} {
		assertGuardWords(t, s)
	}
	for _, want := range []string{"FOR UPDATE OF r SKIP LOCKED", "sent_at = $1::timestamptz", "token_hash = $3"} {
		if !strings.Contains(sqlClaimReminder, want) {
			t.Errorf("claim lacks %q", want)
		}
	}
	if !strings.Contains(sqlQueueReminders, "ON CONFLICT (cart_id) DO NOTHING") {
		t.Error("the queue is not one row per cart")
	}
	for _, want := range []string{"remind_consent_at IS NOT NULL", "o.status = 'expired'", "n.id > o.id", "p.paid_at IS NOT NULL", "u.unsubscribed_at IS NOT NULL"} {
		if !strings.Contains(reminderQualifies, want) {
			t.Errorf("conditions lack %q", want)
		}
	}
}

func TestReminderDocHasNoAddress(t *testing.T) {
	var c claimedReminder
	if err := json.Unmarshal([]byte(reminderRow), &c); err != nil {
		t.Fatal(err)
	}
	d := reminderDoc(flow{}, c.Items, "https://x.example.test/cart?t=a", "https://x.example.test/unsubscribe?t=a")
	if strings.Contains(d.text(), "sam@") || d.Subject == "" || len(d.Rows) != 2 {
		t.Errorf("doc = %+v", d)
	}
}
