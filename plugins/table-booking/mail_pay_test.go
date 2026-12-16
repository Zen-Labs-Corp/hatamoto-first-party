package main

import (
	"strings"
	"testing"
	"time"
)

// payMailHost answers the payment statements compose reads.
func payMailHost(t *testing.T, state, fee, refunded string) *fakeHost {
	h := newFakeHost(t)
	h.settings = `{"timezone":"Europe/Lisbon","venue_name":"Osteria Marea"}`
	setNow(t, time.Date(2027, 1, 10, 9, 0, 0, 0, time.UTC))
	h.answer = func(c call) (string, error) {
		switch {
		case strings.HasPrefix(c.sql, "SELECT jsonb_build_object(\n  'refund'"):
			return state, nil
		case strings.HasPrefix(c.sql, "SELECT COALESCE((SELECT jsonb_build_object('url'"):
			return fee, nil
		case strings.HasPrefix(c.sql, "SELECT to_jsonb(COALESCE(sum(refunded_cents)"):
			return refunded, nil
		}
		t.Errorf("unexpected statement %.60q", c.sql)
		return "null", nil
	}
	return h
}

func payMailBooking(status, kind string) *bookingView {
	return &bookingView{ID: 9, Status: status, Ref: "TB-1001", Name: "Ana Reis", Email: "ana@example.com", StartsUnix: 1799000000, EndsUnix: 1799005400, Party: 3,
		PayKind: kind, PayCents: 6000, NoShowFee: 6000, PerGuest: 2000, Currency: "EUR", CancelByUnix: cancelByUnix}
}

func mailSettings(t *testing.T) engineSettings {
	s, err := readEngineSettings()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestConfirmMailGuaranteeLines(t *testing.T) {
	payMailHost(t, "null", "null", "0")
	s := mailSettings(t)
	by := cancelByText(payMailBooking("confirmed", "guarantee"), s.Loc)
	_, text, body := compose(mailConfirm, payMailBooking("confirmed", "guarantee"), s, "https://example.com")
	for _, want := range []string{"Your card is saved, not charged.", "cancel before " + by + " and nothing is taken", "A no-show is charged €20 per guest."} {
		if !strings.Contains(text, want) || !strings.Contains(body, want) {
			t.Errorf("guarantee confirm lacks %q:\n%s", want, text)
		}
	}
	_, text, _ = compose(mailChange, payMailBooking("confirmed", "deposit"), s, "")
	if !strings.Contains(text, "Deposit €60 paid, taken off your bill. Free to cancel until "+by+".") {
		t.Errorf("deposit change:\n%s", text)
	}
	_, text, _ = compose(mailConfirm, payMailBooking("confirmed", "prepaid"), s, "")
	if !strings.Contains(text, "Paid in full €60. Free to cancel until "+by+" for a full refund.") {
		t.Errorf("prepaid confirm:\n%s", text)
	}
	// No payment, no payment line (the engine text is unchanged).
	_, text, _ = compose(mailConfirm, payMailBooking("confirmed", "none"), s, "")
	if strings.Contains(text, "Deposit") || strings.Contains(text, "card") {
		t.Errorf("payment words in a booking without payment:\n%s", text)
	}
	// The owner mail gets one payment line, without the guest wording.
	_, text, _ = compose(mailOwner, payMailBooking("confirmed", "deposit"), s, "")
	if !strings.Contains(text, "Payment: deposit €60 paid") || strings.Contains(text, "your bill") {
		t.Errorf("owner mail:\n%s", text)
	}
}

func TestCancelMailRefundLine(t *testing.T) {
	h := payMailHost(t, `{"refund":true,"kept":false,"late":false}`, "null", "0")
	s := mailSettings(t)
	_, text, _ := compose(mailCancel, payMailBooking("cancelled", "deposit"), s, "")
	if !strings.Contains(text, "Your deposit of €60 will be refunded to your card.") {
		t.Errorf("refund line:\n%s", text)
	}
	_, text, _ = compose(mailCancel, payMailBooking("cancelled", "prepaid"), s, "")
	if !strings.Contains(text, "Your payment of €60 will be refunded to your card.") {
		t.Errorf("prepaid refund line:\n%s", text)
	}
	by := cancelByText(payMailBooking("cancelled", "deposit"), s.Loc)
	h.answer = func(c call) (string, error) { return `{"refund":false,"kept":true,"late":true}`, nil }
	_, text, _ = compose(mailCancel, payMailBooking("cancelled", "deposit"), s, "")
	if !strings.Contains(text, "Your deposit is kept, as the cancellation was after "+by+".") || strings.Contains(text, "refunded") {
		t.Errorf("kept line:\n%s", text)
	}
	_, text, _ = compose(mailCancel, payMailBooking("cancelled", "guarantee"), s, "")
	if !strings.Contains(text, "The no-show fee may still be charged, as the cancellation was after "+by+".") {
		t.Errorf("late guarantee line:\n%s", text)
	}
	h.answer = func(c call) (string, error) { return `{"refund":false,"kept":false,"late":false}`, nil }
	_, text, _ = compose(mailCancel, payMailBooking("cancelled", "guarantee"), s, "")
	if strings.Contains(text, "no-show fee") {
		t.Errorf("a timely guarantee cancel mentions the fee:\n%s", text)
	}
	// A booking without payment never reads the payment rows.
	h.answer = func(c call) (string, error) { t.Errorf("unexpected statement %.60q", c.sql); return "null", nil }
	compose(mailCancel, payMailBooking("cancelled", "none"), s, "")
}

func TestPayLinkMailHasCheckoutURL(t *testing.T) {
	h := payMailHost(t, "null", `{"url":"https://checkout.stripe.com/c/pay/cs_test_fee1","cents":6000,"currency":"EUR"}`, "0")
	s := mailSettings(t)
	subject, text, body := compose(mailPayLink, payMailBooking("no_show", "guarantee"), s, "")
	if subject != "Payment needed for your booking TB-1001" || !strings.Contains(text, "€60") || !strings.Contains(text, "within 23 hours") ||
		!strings.Contains(text, "Pay now: https://checkout.stripe.com/c/pay/cs_test_fee1") ||
		!strings.Contains(body, `<a href="https://checkout.stripe.com/c/pay/cs_test_fee1">`) {
		t.Errorf("pay link mail %q:\n%s\n%s", subject, text, body)
	}
	// No open fee row, or a link that is not Stripe's: nothing to send.
	for _, row := range []string{"null", `{"url":"https://evil.example/x","cents":1,"currency":"EUR"}`} {
		h.answer = func(c call) (string, error) { return row, nil }
		if subject, _, _ := compose(mailPayLink, payMailBooking("no_show", "guarantee"), s, ""); subject != "" {
			t.Errorf("subject %q for row %s", subject, row)
		}
	}
}

func TestRefundMail(t *testing.T) {
	payMailHost(t, "null", "null", "4000")
	s := mailSettings(t)
	subject, text, _ := compose(mailRefund, payMailBooking("confirmed", "deposit"), s, "")
	if subject != "Your refund for booking TB-1001" || !strings.Contains(text, "We have refunded €40 to your card for booking TB-1001.") {
		t.Errorf("refund mail %q:\n%s", subject, text)
	}
	payMailHost(t, "null", "null", "0")
	if subject, _, _ := compose(mailRefund, payMailBooking("confirmed", "deposit"), mailSettings(t), ""); subject != "" {
		t.Error("a refund mail with nothing refunded")
	}
}

func TestLostMailWithoutRef(t *testing.T) {
	payMailHost(t, "null", "null", "0")
	s := mailSettings(t)
	b := payMailBooking("held", "deposit")
	b.Ref = ""
	subject, text, _ := compose(mailLost, b, s, "")
	when := strings.Replace(whenText(b, s), "[at]", "at", 1)
	if subject != "We could not keep your table at Osteria Marea" || !strings.Contains(text, "We could not keep your table for "+when+".") ||
		!strings.Contains(text, "Your payment of €60 is being refunded.") || strings.Contains(text, "Booking ") {
		t.Errorf("lost mail %q:\n%s", subject, text)
	}
	b.PayKind = "guarantee"
	if _, text, _ = compose(mailLost, b, s, ""); !strings.Contains(text, "Your card was saved but not charged.") || strings.Contains(text, "refunded") {
		t.Errorf("lost guarantee mail:\n%s", text)
	}
}

// No composed text carries a Stripe customer, method or intent id.
func TestPayMailHasNoStripeIDs(t *testing.T) {
	payMailHost(t, `{"refund":true,"kept":false,"late":false}`, `{"url":"https://checkout.stripe.com/c/pay/cs_test_fee1","cents":6000,"currency":"EUR"}`, "4000")
	s := mailSettings(t)
	for _, kind := range []string{mailConfirm, mailChange, mailCancel, mailReminder, mailOwner, mailPayLink, mailRefund, mailLost} {
		for _, pk := range []string{"none", "deposit", "guarantee", "prepaid"} {
			b := payMailBooking("confirmed", pk)
			subject, text, body := compose(kind, b, s, "https://example.com")
			for _, id := range []string{"cus_", "pm_", "pi_", "seti_", "evt_", "re_"} {
				if strings.Contains(subject+text+body, id) {
					t.Errorf("%s/%s carries %q", kind, pk, id)
				}
			}
		}
	}
}

func TestWantedNewKinds(t *testing.T) {
	want := map[string][]string{
		mailPayLink: {"no_show", "cancelled"},
		mailRefund:  {"confirmed", "cancelled", "no_show", "seated", "left"},
		mailLost:    {"expired", "held", "cancelled"},
	}
	for kind, ok := range want {
		for _, status := range []string{"held", "confirmed", "cancelled", "expired", "no_show", "seated", "left"} {
			got := wanted(kind, &bookingView{Status: status})
			wantIt := false
			for _, o := range ok {
				wantIt = wantIt || o == status
			}
			if got != wantIt {
				t.Errorf("wanted(%s, %s) = %v, want %v", kind, status, got, wantIt)
			}
		}
	}
	// The engine kinds are unchanged.
	if !wanted(mailConfirm, &bookingView{Status: "confirmed"}) || wanted(mailConfirm, &bookingView{Status: "no_show"}) || wanted(mailReminder, &bookingView{Status: "cancelled"}) {
		t.Error("an engine kind changed")
	}
}

func TestPaymentMailSQLGuardWords(t *testing.T) {
	for _, s := range []string{feeLinkMailSQL, cancelPayMailSQL, refundedMailSQL, bookingByIDSQL} {
		assertGuardWords(t, s)
	}
}

// A payment mail that has nothing to say is dropped, not sent and not retried.
func TestDeliverDropsEmptyPaymentMail(t *testing.T) {
	m := newMailFake(t, mailPayLink, false, 0, `{"id":9,"status":"no_show","ref":"TB-1001","starts":1799000000,"ends":1799005400,"party":2,"name":"Ana","email":"ana@example.com","pay_kind":"guarantee"}`)
	inner := m.answer
	m.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "SELECT COALESCE((SELECT jsonb_build_object('url'") {
			return "null", nil
		}
		return inner(c)
	}
	if err := drainMail(now().Add(time.Minute), 5); err != nil {
		t.Fatal(err)
	}
	if !m.deleted() || len(m.mails) != 0 {
		t.Errorf("deleted %v, mails %d", m.deleted(), len(m.mails))
	}
}
