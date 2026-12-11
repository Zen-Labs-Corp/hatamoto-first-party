package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const refunds = "POST /v1/refunds"

// confirmedDeposit books and pays a deposit visit on Fri 15 Jan 2027, with the
// settings extra (a JSON object body without braces, or ""), and returns the
// manage token of the confirmed booking.
func confirmedDeposit(t *testing.T, extra string) (e *pgEnvT, fs *fakeStripe, tok string, id int64) {
	t.Helper()
	e, fs, hold, id := depositSalon(t)
	s := `{"contact_email":"` + ownerMail + `"`
	if extra != "" {
		s += "," + extra
	}
	e.settings = withKeys(s + "}")
	if code, _ := postPay(t, url.Values{"t": {hold}, "agree": {"1"}}); code != http.StatusSeeOther {
		t.Fatal(code)
	}
	if _, word := deliver(t, sessionEvent("evt_dep1", "checkout.session.completed", "cs_test_fake1", refOf(t, id), "deposit", "payment", 2000, "eur", "pi_fake1")); word != "confirmed" {
		t.Fatalf("payment = %q", word)
	}
	var s2 struct{ S string }
	if err := dbJSON(`SELECT jsonb_build_object('s', secret) FROM sbk_bookings WHERE id = $1`, &s2, id); err != nil {
		t.Fatal(err)
	}
	return e, fs, signCode(mustKey(t), kindBooking, s2.S), id
}

func cancelAt(t *testing.T, tok string) {
	t.Helper()
	if u := postManage(t, routeCancel, url.Values{"t": {tok}}); u.Query().Get("step") != stepCancelled {
		t.Fatalf("cancel = %s", u)
	}
}

func TestCancelOutsideWindowRefunds(t *testing.T) {
	e, fs, tok, id := confirmedDeposit(t, "")
	cancelAt(t, tok)
	calls := fs.calls(refunds)
	if len(calls) != 1 || calls[0].Form.Get("payment_intent") != "pi_fake1" || calls[0].Form.Get("amount") != "2000" ||
		calls[0].Idem != "sbk-refund-"+itoa(count(t, e, `SELECT id FROM sbk_payments WHERE booking_id = $1`, id))+"-0" {
		t.Fatalf("refund calls = %+v", calls)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND status = 'refunded' AND refunded_cents = 2000 AND stripe_refund_id LIKE 're_fake%'`, id); n != 1 {
		t.Error("the row is not refunded")
	}
}

func TestCancelInsideWindowKeepsDeposit(t *testing.T) {
	e, fs, tok, id := confirmedDeposit(t, `"cancel_window_hours":336`)
	cancelAt(t, tok)
	if n := len(fs.calls(refunds)); n != 0 {
		t.Errorf("%d refund calls inside the window", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND status = 'paid' AND refunded_cents = 0`, id); n != 1 {
		t.Error("the deposit is not kept")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'cancelled'`, id); n != 1 {
		t.Error("the booking is not cancelled")
	}
}

func TestRefundRetriedByMaintain(t *testing.T) {
	e, fs, tok, id := confirmedDeposit(t, "")
	fs.failPath(refunds, 503, `{}`)
	cancelAt(t, tok) // the cancel stands even when Stripe is down
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND status = 'refund_due'`, id); n != 1 {
		t.Fatal("the deposit is not waiting to be refunded")
	}
	maintain(8 * time.Second)
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND status = 'refund_due'`, id); n != 1 {
		t.Error("a failed refund left the waiting state")
	}
	fs.clearFail(refunds)
	maintain(8 * time.Second)
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND status = 'refunded' AND refunded_cents = 2000`, id); n != 1 {
		t.Error("the cron did not refund")
	}
	maintain(8 * time.Second)
	if n := len(fs.calls(refunds)); n != 3 {
		t.Errorf("%d refund calls, want 3 (cancel, failed run, retry) and none once done", n)
	}
}

func TestRefundRetrySameKey(t *testing.T) {
	_, fs, tok, _ := confirmedDeposit(t, "")
	fs.failPath(refunds, 503, `{}`)
	cancelAt(t, tok)
	maintain(8 * time.Second)
	calls := fs.calls(refunds)
	if len(calls) != 2 || calls[0].Idem == "" || calls[0].Idem != calls[1].Idem {
		t.Errorf("refund keys = %+v", calls)
	}
}

func TestCardBookingCancelNoRefund(t *testing.T) {
	e := holdSalon(t)
	fs := withFakeStripe(t, e)
	tok, id := payBooking(t, e, `payment_mode = 'card', noshow_fee_cents = 3000`)
	postPay(t, url.Values{"t": {tok}, "agree": {"1"}})
	fs.failPath("GET /v1/setup_intents/seti_fake1", 200, `{"status":"succeeded","customer":"cus_fake1","payment_method":"pm_fake1"}`)
	if _, word := deliver(t, sessionEvent("evt_s1", "checkout.session.completed", "cs_test_fake2", refOf(t, id), "card", "setup", 0, "", "")); word != "confirmed" {
		t.Fatalf("setup = %q", word)
	}
	var s struct{ S string }
	if err := dbJSON(`SELECT jsonb_build_object('s', secret) FROM sbk_bookings WHERE id = $1`, &s, id); err != nil {
		t.Fatal(err)
	}
	cancelAt(t, signCode(mustKey(t), kindBooking, s.S))
	if n := len(fs.calls(refunds)); n != 0 {
		t.Errorf("%d refund calls for a card booking", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE status IN ('refund_due', 'refunded')`); n != 0 {
		t.Error("a card row went to refund")
	}
}

func TestMaintainPrunesOldWebhookEvents(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO sbk_webhook_events (event_id, type, received_at) VALUES ('evt_old', 'x', now() - interval '31 days'), ('evt_new', 'x', now())`)
	if err := pruneWebhookEvents(); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_webhook_events`); n != 1 {
		t.Errorf("%d events left, want the new one", n)
	}
}

func postRefund(t *testing.T, id int64, user string) (int, map[string]any) {
	t.Helper()
	u := asOwner
	if user == "editor" {
		u = asEditor
	}
	return adminPost(t, "/admin/bookings/{id}/refund", map[string]string{"id": itoa(id)}, u, `{}`)
}

func TestAdminRefundOwnerOnly(t *testing.T) {
	e, fs, _, id := confirmedDeposit(t, "")
	if code, _ := postRefund(t, id, "editor"); code != http.StatusForbidden {
		t.Errorf("editor = %d, want 403", code)
	}
	if res, _ := serve(sdkRequestNoUser(id)); res.Status != http.StatusForbidden {
		t.Errorf("no user = %d, want 403", res.Status)
	}
	if n := len(fs.calls(refunds)); n != 0 {
		t.Error("a refused request reached Stripe")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND status = 'paid'`, id); n != 1 {
		t.Error("a refused request changed the row")
	}
	code, body := postRefund(t, id, "owner")
	if code != http.StatusOK || body["ok"] != true || body["refund_due"] != float64(1) || body["refunded"] != float64(1) {
		t.Errorf("owner = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND status = 'refunded' AND refunded_cents = 2000`, id); n != 1 {
		t.Error("the deposit is not refunded")
	}
}

func TestAdminRefundAudits(t *testing.T) {
	e, fs, _, id := confirmedDeposit(t, "")
	fs.failPath(refunds, 503, `{}`)
	code, body := postRefund(t, id, "owner")
	if code != http.StatusOK || body["refund_due"] != float64(1) || body["refunded"] != float64(0) {
		t.Errorf("stripe down = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_audit WHERE action = 'refund' AND actor_role = 'owner' AND booking_id = $1`, id); n != 1 {
		t.Error("no audit row")
	}
	// The retry goes on with the waiting row and writes no second audit row.
	fs.clearFail(refunds)
	if code, body := postRefund(t, id, "owner"); code != http.StatusOK || body["refunded"] != float64(1) {
		t.Errorf("retry = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_audit WHERE action = 'refund' AND booking_id = $1`, id); n != 1 {
		t.Errorf("%d audit rows after a retry, want 1", n)
	}
}

func TestAdminRefundNothing409(t *testing.T) {
	e, _, _, id := confirmedDeposit(t, "")
	postRefund(t, id, "owner")
	code, body := postRefund(t, id, "owner")
	if code != http.StatusConflict || body["error"] != "nothing to refund" {
		t.Errorf("second refund = %d %v", code, body)
	}
	if code, _ := postRefund(t, 9999, "owner"); code != http.StatusNotFound {
		t.Errorf("unknown booking = %d, want 404", code)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_audit WHERE action = 'refund'`); n != 1 {
		t.Errorf("%d audit rows, want 1", n)
	}
	if code, _ := adminPost(t, "/admin/bookings/{id}/refund", map[string]string{"id": itoa(id)}, asOwner, `{"amount":1}`); code != http.StatusBadRequest {
		t.Errorf("a body with an amount = %d, want 400", code)
	}
}

func sdkRequestNoUser(id int64) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: http.MethodPost, Path: "/admin/bookings/{id}/refund", Pattern: "/admin/bookings/{id}/refund",
		PathValues: map[string]string{"id": itoa(id)}, Body: `{}`}
}

// The manage page and the cancelled mail say what happens to the deposit.
func TestManagePageDepositWords(t *testing.T) {
	_, _, tok, _ := confirmedDeposit(t, "")
	page := renderPath(t, pathManage, map[string]string{"t": tok})
	if page.Content["free_until"] != "You can move or cancel free until Wed 13 Jan, 10:00. After that the deposit is kept." {
		t.Errorf("free_until = %v", page.Content["free_until"])
	}
	cancel := renderPath(t, pathManage, map[string]string{"t": tok, "step": stepCancel})
	if cancel.Content["deposit_note"] != "Your deposit of 20 EUR will be refunded to your card." {
		t.Errorf("cancel outside = %v", cancel.Content["deposit_note"])
	}
	if html := renderFlow(t, "sbk_manage", cancel.Content); !strings.Contains(html, "<p>Your deposit of 20 EUR will be refunded to your card.</p>") {
		t.Errorf("cancel html:\n%s", html)
	}
	cancelAt(t, tok)
	done := renderPath(t, pathManage, map[string]string{"t": tok, "step": stepCancelled})
	if done.Content["deposit_note"] != "Your deposit of 20 EUR is refunded to your card." {
		t.Errorf("after cancel = %v", done.Content["deposit_note"])
	}
}

func TestManagePageDepositKeptInsideWindow(t *testing.T) {
	_, _, tok, _ := confirmedDeposit(t, `"cancel_window_hours":336`)
	cancel := renderPath(t, pathManage, map[string]string{"t": tok, "step": stepCancel})
	if cancel.Content["deposit_note"] != "Your deposit of 20 EUR is kept." {
		t.Errorf("cancel inside = %v", cancel.Content["deposit_note"])
	}
	cancelAt(t, tok)
	done := renderPath(t, pathManage, map[string]string{"t": tok, "step": stepCancelled})
	if done.Content["deposit_note"] != "As agreed, your deposit of 20 EUR is kept." {
		t.Errorf("after cancel = %v", done.Content["deposit_note"])
	}
}

func TestManagePageNoShowNotice(t *testing.T) {
	e, _, tok, id := confirmedDeposit(t, "")
	seed(t, e, `UPDATE sbk_bookings SET status = 'no_show' WHERE id = $1`, id)
	page := renderPath(t, pathManage, map[string]string{"t": tok})
	if page.Type != "sbk_manage" || page.Content["message"] != noShowNotice || page.Content["cancel_href"] != nil || page.Content["move_href"] != nil {
		t.Errorf("no-show page = %s", contentJSON(page))
	}
}

// A refund Stripe refuses for good must not hold back the refunds behind it:
// the good row is refunded, the refused one waits with its attempts counted,
// and at the cap it becomes refund_failed and the Status tab warns.
func TestRefundRefusedRowDoesNotBlockOthers(t *testing.T) {
	e, _, _, id := confirmedDeposit(t, "")
	seed(t, e, `UPDATE sbk_payments SET status = 'refund_due', stripe_intent_id = 'pi_bad' WHERE booking_id = $1`, id)
	seed(t, e, `INSERT INTO sbk_payments (booking_id, kind, method, stripe_intent_id, amount_cents, currency, status)
      VALUES ($1, 'deposit', 'card', 'pi_good', 1500, 'EUR', 'refund_due')`, id)
	base := callHost
	t.Cleanup(func() { callHost = base })
	callHost = func(fn string, args, out any) error {
		if a, _ := args.(map[string]any); fn == sdk.FnHTTPFetch && strings.Contains(a["body"].(string), "payment_intent=pi_bad") {
			return jsonInto(`{"status":400,"body":"{}"}`, out)
		}
		return base(fn, args, out)
	}
	if err := runRefunds(newDeadline(6*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE stripe_intent_id = 'pi_good' AND status = 'refunded'`); n != 1 {
		t.Error("the row behind the refused one is not refunded")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE stripe_intent_id = 'pi_bad' AND status = 'refund_due'
      AND refund_attempts = 1 AND refund_error = 'provider_refused' AND refund_next_at > now()`); n != 1 {
		t.Error("the refused attempt is not recorded with a back-off")
	}
	seed(t, e, `UPDATE sbk_payments SET refund_next_at = now() - interval '1 minute' WHERE stripe_intent_id = 'pi_bad'`)
	for i := 0; i < refundMaxAttempts; i++ {
		seed(t, e, `UPDATE sbk_payments SET refund_next_at = now() - interval '1 minute' WHERE stripe_intent_id = 'pi_bad' AND status = 'refund_due'`)
		if err := runRefunds(newDeadline(6*time.Second), 0); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE stripe_intent_id = 'pi_bad' AND status = 'refund_failed' AND refund_attempts = $1`, int64(refundMaxAttempts)); n != 1 {
		t.Error("the row did not stop at the cap")
	}
	_, body := adminGet(t, "/admin/status", asOwner, nil)
	if w, _ := body["warnings"].([]any); len(w) != 1 || !strings.Contains(w[0].(string), "refused by Stripe") {
		t.Errorf("warnings = %v", body["warnings"])
	}
}

// A resent checkout.session.completed (a new event id, as after a dashboard
// resend) must not refund a deposit the salon keeps, nor revive an ended booking.
func TestResentCompletedEventChangesNothing(t *testing.T) {
	e, fs, tok, id := confirmedDeposit(t, `"cancel_window_hours":336`)
	cancelAt(t, tok) // inside the window: the deposit is kept
	_, word := deliver(t, sessionEvent("evt_resend1", "checkout.session.completed", "cs_test_fake1", refOf(t, id), "deposit", "payment", 2000, "eur", "pi_fake1"))
	if word != "ignored" {
		t.Errorf("resent deposit event = %q", word)
	}
	if n := len(fs.calls(refunds)); n != 0 {
		t.Errorf("%d refund calls for a kept deposit", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND status = 'paid'`, id); n != 1 {
		t.Error("the kept deposit changed")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'cancelled'`, id); n != 1 {
		t.Error("the booking changed")
	}
}

func TestResentSetupEventDoesNotReviveBooking(t *testing.T) {
	e, _, id := noShowSalon(t)
	seed(t, e, `UPDATE sbk_bookings SET status = 'expired' WHERE id = $1`, id)
	_, word := deliver(t, sessionEvent("evt_resend2", "checkout.session.completed", "cs_test_fake2", refOf(t, id), "card", "setup", 0, "", ""))
	if word != "ignored" {
		t.Errorf("resent setup event = %q", word)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'expired'`, id); n != 1 {
		t.Error("the ended booking was revived")
	}
}

// A client who pays in two open sessions keeps one deposit: the second is
// given back, and the booking stays confirmed.
func TestSecondPaidDepositIsRefunded(t *testing.T) {
	e, fs, _, id := confirmedDeposit(t, "")
	seed(t, e, `INSERT INTO sbk_payments (booking_id, kind, method, stripe_session_id, amount_cents, currency, status, session_expires_at)
      VALUES ($1, 'deposit', 'card', 'cs_test_dup', 2000, 'EUR', 'pending', now() + interval '2 minutes')`, id)
	_, word := deliver(t, sessionEvent("evt_dup2", "checkout.session.completed", "cs_test_dup", refOf(t, id), "deposit", "payment", 2000, "eur", "pi_dup"))
	if word != "refund_due" {
		t.Fatalf("second deposit = %q", word)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE stripe_session_id = 'cs_test_dup' AND status = 'refunded' AND refunded_cents = 2000`); n != 1 {
		t.Error("the second deposit is not refunded")
	}
	if n := len(fs.calls(refunds)); n != 1 || fs.calls(refunds)[0].Form.Get("payment_intent") != "pi_dup" {
		t.Errorf("refund calls = %+v", fs.calls(refunds))
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_bookings WHERE id = $1 AND status = 'confirmed' AND paid_cents = 2000`, id); n != 1 {
		t.Error("the booking changed")
	}
}

// Rejected keys (401/403) are a fault of every row, not of one: the run ends,
// no attempt is counted, and the rows refund once the key works again. A row
// that did reach refund_failed is queued again by the owner's refund.
func TestRefundBadKeysEndRunWithoutAttempts(t *testing.T) {
	e, fs, _, id := confirmedDeposit(t, "")
	seed(t, e, `UPDATE sbk_payments SET status = 'refund_due' WHERE booking_id = $1`, id)
	for _, status := range []int{401, 403} {
		fs.failPath(refunds, status, `{}`)
		if err := runRefunds(newDeadline(6*time.Second), 0); err == nil {
			t.Fatalf("%d: the run did not end with an error", status)
		}
		if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND status = 'refund_due' AND refund_attempts = 0 AND refund_next_at IS NULL`, id); n != 1 {
			t.Fatalf("%d: an attempt was counted", status)
		}
	}
	fs.clearFail(refunds)
	if err := runRefunds(newDeadline(6*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND status = 'refunded'`, id); n != 1 {
		t.Error("the row did not refund once the key worked")
	}
}

// A key rejection is recorded and shown on the Status tab with the number of
// refunds waiting; the next answer from Stripe clears it.
func TestRefundBadKeysWarnOnStatus(t *testing.T) {
	e, fs, _, id := confirmedDeposit(t, "")
	seed(t, e, `UPDATE sbk_payments SET status = 'refund_due' WHERE booking_id = $1`, id)
	warnings := func() []any {
		code, body := adminGet(t, "/admin/status", asOwner, nil)
		if code != http.StatusOK {
			t.Fatalf("status = %d %v", code, body)
		}
		w, _ := body["warnings"].([]any)
		return w
	}
	if w := warnings(); len(w) != 0 {
		t.Fatalf("warnings before = %v", w)
	}
	fs.failPath(refunds, 401, `{}`)
	_ = runRefunds(newDeadline(6*time.Second), 0)
	w := warnings()
	if len(w) != 1 || w[0] != "Stripe rejected the keys; 1 refunds waiting. Update the keys in Settings." {
		t.Fatalf("warnings = %v", w)
	}
	fs.clearFail(refunds)
	seed(t, e, `INSERT INTO sbk_payments (booking_id, kind, status, amount_cents, currency, stripe_intent_id)
 SELECT booking_id, kind, 'refund_due', amount_cents, currency, 'pi_other' FROM sbk_payments WHERE booking_id = $1 LIMIT 1`, id)
	if err := runRefunds(newDeadline(6*time.Second), 0); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_meta WHERE key = $1`, refundAuthKey); n != 0 {
		t.Error("the flag stayed after Stripe answered")
	}
	seed(t, e, `UPDATE sbk_payments SET status = 'refund_due' WHERE booking_id = $1`, id)
	if w := warnings(); len(w) != 0 {
		t.Errorf("warnings after = %v", w)
	}
}

func TestAdminRefundRequeuesRefundFailed(t *testing.T) {
	e, fs, _, id := confirmedDeposit(t, "")
	seed(t, e, `UPDATE sbk_payments SET status = 'refund_failed', refund_attempts = 5, refund_error = 'provider_refused', refund_next_at = now() + interval '8 hours' WHERE booking_id = $1`, id)
	if code, _ := postRefund(t, id, "editor"); code != http.StatusForbidden {
		t.Errorf("editor = %d, want 403", code)
	}
	code, body := postRefund(t, id, "owner")
	if code != http.StatusOK || body["refund_due"] != float64(1) || body["refunded"] != float64(1) {
		t.Fatalf("owner = %d %v", code, body)
	}
	if n := len(fs.calls(refunds)); n != 1 {
		t.Errorf("%d refund calls, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE booking_id = $1 AND status = 'refunded' AND refund_attempts = 0 AND refund_error IS NULL`, id); n != 1 {
		t.Error("the row is not refunded with a fresh start")
	}
}

// A duplicate deposit that was refunded must not hide the one the salon keeps:
// a cancel inside the window still says the deposit is kept, on the page and in
// the mail.
func TestRefundedDuplicateDoesNotHideKeptDeposit(t *testing.T) {
	e, _, tok, id := confirmedDeposit(t, `"cancel_window_hours":336`)
	seed(t, e, `INSERT INTO sbk_payments (booking_id, kind, method, stripe_session_id, amount_cents, currency, status, session_expires_at)
      VALUES ($1, 'deposit', 'card', 'cs_test_dup', 2000, 'EUR', 'pending', now() + interval '2 minutes')`, id)
	if _, word := deliver(t, sessionEvent("evt_dup2", "checkout.session.completed", "cs_test_dup", refOf(t, id), "deposit", "payment", 2000, "eur", "pi_dup")); word != "refund_due" {
		t.Fatalf("second deposit = %q", word)
	}
	cancelAt(t, tok)
	done := renderPath(t, pathManage, map[string]string{"t": tok, "step": stepCancelled})
	if done.Content["deposit_note"] != "As agreed, your deposit of 20 EUR is kept." {
		t.Errorf("after cancel = %v", done.Content["deposit_note"])
	}
	var b flowBooking
	if err := dbJSON(bookingByIDSQL, &b, id); err != nil || b.depositAfterCancel() != "As agreed, your deposit of 20 EUR is kept." {
		t.Errorf("mail line = %q, %v", b.depositAfterCancel(), err)
	}
}
