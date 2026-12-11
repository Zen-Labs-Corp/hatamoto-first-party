package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestPGVoucherSellAtTheDesk(t *testing.T) {
	e := openPG(t)
	withSiteOrigin(t)
	seed(t, e, `INSERT INTO sbk_services (service_id, name, duration_minutes) VALUES ('cut', 'Cut', 60)`)

	code, body := adminPost(t, "/admin/vouchers", nil, asEditor, sellBody(
		`{"amount":5000,"service_id":"cut","buyer_name":"Bea","buyer_email":"bea@example.test","to_name":"Cy","to_email":"cy@example.test","message":"Enjoy","send_on":"2027-01-03","method":"cash"}`))
	if code != http.StatusOK {
		t.Fatalf("sell = %d %v", code, body)
	}
	id := int64(body["id"].(float64))
	vcode, _ := body["code"].(string)
	if _, ok := normalizeVoucherCode(vcode); !ok {
		t.Errorf("code %q is not a voucher code", vcode)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_vouchers WHERE id = $1 AND status = 'active' AND balance_cents = 5000 AND amount_cents = 5000
      AND currency = 'EUR' AND service_id = 'cut' AND service_name = 'Cut' AND sold_by = 'editor' AND send_on = '2027-01-03'
      AND expires_on = '2032-01-01' AND activated_at IS NOT NULL`, id); n != 1 {
		t.Error("the voucher row is not as expected")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_voucher_ledger WHERE voucher_id = $1 AND reason = 'sale' AND delta_cents = 5000 AND by_role = 'editor'`, id); n != 1 {
		t.Error("no sale ledger row")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE voucher_id = $1 AND kind = 'desk' AND method = 'cash' AND status = 'paid'
      AND amount_cents = 5000 AND currency = 'EUR' AND booking_id IS NULL`, id); n != 1 {
		t.Error("no desk payment row")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_audit WHERE voucher_id = $1 AND action = 'voucher_sell' AND actor_role = 'editor'`, id); n != 1 {
		t.Error("no audit row")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'voucher_receipt' AND ref = ($1::bigint)::text AND to_email = 'bea@example.test'`, id); n != 1 {
		t.Error("no receipt mail row")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue WHERE kind = 'voucher_gift' AND ref = ($1::bigint)::text AND to_email = 'cy@example.test'
      AND send_after = '2027-01-03T08:00:00Z'`, id); n != 1 {
		t.Error("no gift mail row at 08:00 on the send date")
	}
	url, _ := body["view_url"].(string)
	key, _ := hmacSecret()
	secret, ok := verifyToken(key, kindVoucher, strings.TrimPrefix(url, testOrigin+pathVoucher+"?t="))
	if !strings.HasPrefix(url, testOrigin+pathVoucher+"?t=") || !ok || count(t, e, `SELECT count(*) FROM sbk_vouchers WHERE secret = $1`, secret) != 1 {
		t.Errorf("view_url = %q does not open the voucher", url)
	}
	if strings.Contains(strings.ReplaceAll(string(mustJSON(body)), url, ""), secret) {
		t.Error("the answer leaks the secret outside view_url")
	}

	// No addresses: no mail; no service: no name; card is fine.
	code, body = adminPost(t, "/admin/vouchers", nil, asOwner, sellBody(`{"amount":2500,"method":"card"}`))
	if code != http.StatusOK {
		t.Fatalf("plain sell = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_mail_queue`); n != 2 {
		t.Errorf("%d mail rows after one sale with addresses and one without, want 2", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_payments WHERE method = 'card' AND kind = 'desk'`); n != 1 {
		t.Error("no card desk payment")
	}
	// A refused sale leaves nothing behind.
	if code, _ := adminPost(t, "/admin/vouchers", nil, asOwner, sellBody(`{"amount":2500,"method":"cash","service_id":"ghost"}`)); code != http.StatusNotFound {
		t.Errorf("unknown service = %d, want 404", code)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_vouchers`); n != 2 {
		t.Errorf("%d vouchers, want 2", n)
	}
}

func TestPGVoucherListAndRedeem(t *testing.T) {
	e := openPG(t)
	code, body := adminPost(t, "/admin/vouchers", nil, asOwner, sellBody(`{"amount":5000,"to_name":"Dee Dee","method":"cash"}`))
	if code != http.StatusOK {
		t.Fatalf("sell = %d", code)
	}
	id := int64(body["id"].(float64))
	vcode := body["code"].(string)
	adminPost(t, "/admin/vouchers", nil, asOwner, sellBody(`{"amount":2500,"to_name":"Eve","method":"cash"}`))
	idPath := map[string]string{"id": itoa(id)}

	// Redeem 20 of 50.
	code, body = adminPost(t, "/admin/vouchers/{id}/redeem", idPath, asEditor, `{"op":"redeem","row":{"cents":2000}}`)
	if code != http.StatusOK || body["balance"] != float64(3000) {
		t.Fatalf("redeem 20 of 50 = %d %v", code, body)
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_voucher_ledger WHERE voucher_id = $1 AND reason = 'redeem' AND delta_cents = -2000 AND by_role = 'editor'`, id); n != 1 {
		t.Error("no redeem ledger row")
	}
	if n := count(t, e, `SELECT count(*) FROM sbk_audit WHERE voucher_id = $1 AND action = 'voucher_redeem' AND actor_role = 'editor'`, id); n != 1 {
		t.Error("no redeem audit row")
	}
	if code, _ := adminPost(t, "/admin/vouchers/{id}/redeem", idPath, asEditor, `{"op":"redeem","row":{"cents":3001}}`); code != http.StatusConflict {
		t.Errorf("redeem beyond the balance = %d, want 409", code)
	}
	if code, _ := adminPost(t, "/admin/vouchers/{id}/redeem", map[string]string{"id": "9999"}, asEditor, `{"op":"redeem","row":{"cents":1}}`); code != http.StatusNotFound {
		t.Errorf("redeem of an unknown voucher = %d, want 404", code)
	}
	if code, _ := adminPost(t, "/admin/vouchers/{id}/redeem", idPath, asEditor, `{"op":"redeem","row":{"cents":1,"booking_id":424242}}`); code != http.StatusBadRequest {
		t.Errorf("redeem against an unknown booking = %d, want 400", code)
	}
	if n := voucherBalance(t, e, id); n != 3000 {
		t.Errorf("balance = %d, want 3000 after the refusals", n)
	}

	// List: all, filtered by a name fragment and by the typed code, with a ledger.
	code, body = adminGet(t, "/admin/vouchers", asEditor, nil)
	if list, _ := body["vouchers"].([]any); code != http.StatusOK || len(list) != 2 {
		t.Fatalf("list = %d %v", code, body)
	}
	if first := body["vouchers"].([]any)[0].(map[string]any); first["to_name"] != "Eve" {
		t.Errorf("newest first: got %v", first["to_name"])
	}
	if strings.Contains(string(mustJSON(body)), "secret") {
		t.Error("the list names a secret")
	}
	_, body = adminGet(t, "/admin/vouchers", asEditor, map[string][]string{"q": {"dee d"}})
	if list, _ := body["vouchers"].([]any); len(list) != 1 {
		t.Errorf("q=dee d: %v", body["vouchers"])
	}
	_, body = adminGet(t, "/admin/vouchers", asEditor, map[string][]string{"q": {strings.ReplaceAll(strings.ToLower(vcode), "-", "")}})
	if list, _ := body["vouchers"].([]any); len(list) != 1 {
		t.Errorf("q=code without dashes: %v", body["vouchers"])
	}
	_, body = adminGet(t, "/admin/vouchers", asEditor, map[string][]string{"id": {itoa(id)}})
	if led, _ := body["ledger"].([]any); len(led) != 2 {
		t.Errorf("ledger = %v, want sale and redeem", body["ledger"])
	}
}
