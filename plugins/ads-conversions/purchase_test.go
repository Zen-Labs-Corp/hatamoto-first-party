package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func purchaseDelivery(payload string) sdk.EventDelivery {
	return sdk.EventDelivery{ID: "d-1", Name: evPurchase, Emitter: "cart", Key: "k", EmittedAt: "2026-11-05T09:59:00Z", Payload: []byte(payload)}
}

func purchaseJSON(ref, cur string, total int64) string {
	return fmt.Sprintf(`{"event_key":"ek","order_ref":%q,"currency":%q,"total":%d,"email":%q,"newsletter_consent":true}`, ref, cur, total, sampleEmail)
}

const goodPurchase = `{"event_key":"ek","order_ref":"HL-1042","currency":"GBP","total":3295,"email":"Jane.Doe@Example.com","newsletter_consent":true}`

func writes(h *fakeHost) int {
	return len(h.callsOf("kv.set")) + len(h.callsOf("db.exec")) + len(h.callsOf("db.query")) + len(h.callsOf("http.fetch")) + len(h.callsOf("kv.get"))
}

func TestPurchaseSwitchOffDoesNothing(t *testing.T) {
	h := newHost(t)
	h.configure()
	if err := onPurchase(purchaseDelivery(goodPurchase)); err != nil {
		t.Fatal(err)
	}
	if n := writes(h); n != 0 {
		t.Fatalf("switch off made %d calls", n)
	}
}

func TestPurchaseQueuesJobsAndKV(t *testing.T) {
	h := newHost(t)
	h.configure(`"send_purchases":true`, `"linkedin_enabled":false`)
	if err := onPurchase(purchaseDelivery(goodPurchase)); err != nil {
		t.Fatal(err)
	}
	kv := h.callsOf("kv.set")
	if len(kv) != 1 {
		t.Fatalf("kv.set calls = %d", len(kv))
	}
	a := kv[0].raw.(map[string]any)
	if a["key"] != "purchase:HL-1042" || a["ttl_seconds"] != 172800 {
		t.Fatalf("kv.set = %v", a)
	}
	info := a["value"].(purchaseInfo)
	if info.Value != "32.95" || info.Currency != "GBP" || info.OrderRef != "HL-1042" {
		t.Fatalf("info = %+v", info)
	}
	ins := h.execs("INSERT INTO queue")
	if got := strings.Join(queuedPlatforms(h), ","); got != "google,tiktok" {
		t.Fatalf("queued = %q", got)
	}
	for _, c := range ins {
		m := c.raw.(map[string]any)
		args := m["args"].([]any)
		if args[0] != "order:HL-1042" || args[1] != "cart" {
			t.Fatalf("args = %v", args)
		}
		if args[3] != sha("jane.doe@example.com") || args[4] == nil {
			t.Fatalf("email hashes = %v %v", args[3], args[4])
		}
		if strings.Contains(m["sql"].(string), "ph_hash") {
			t.Fatal("a purchase carries no phone hash")
		}
		if !strings.Contains(m["sql"].(string), "WHERE NOT EXISTS (SELECT 1 FROM log WHERE submission_id = $1::text AND platform = $3::text AND status IN ('sent','failed','skipped'))") {
			t.Fatalf("no log guard: %s", m["sql"])
		}
		if !strings.Contains(m["sql"].(string), "ON CONFLICT (submission_id, platform) DO NOTHING") {
			t.Fatal("not idempotent")
		}
	}
}

func TestPurchaseRedeliveryQueuesNothingNew(t *testing.T) {
	h := newHost(t)
	h.configure(`"send_purchases":true`)
	h.affected = 0 // the row is in flight or already settled
	if err := onPurchase(purchaseDelivery(goodPurchase)); err != nil {
		t.Fatalf("redelivery: %v", err)
	}
	fresh, err := enqueuePurchase(job{SubmissionID: "order:HL-1042", Platform: "google"})
	if err != nil || fresh {
		t.Fatalf("fresh = %v, err = %v", fresh, err)
	}
	if n := len(h.callsOf("http.fetch")) + len(h.callsOf("mail.send")); n != 0 {
		t.Fatalf("%d platform calls", n)
	}
}

func TestPurchaseBadPayloadsAreAcknowledged(t *testing.T) {
	for name, payload := range map[string]string{
		"bad json":       `{`,
		"no order_ref":   `{"currency":"GBP","total":1}`,
		"long order_ref": purchaseJSON(strings.Repeat("A", 65), "GBP", 1),
		"control char":   purchaseJSON("A\u0001B", "GBP", 1),
		"bad currency":   purchaseJSON("HL-1", "gbp", 1),
		"negative total": purchaseJSON("HL-1", "GBP", -1),
		"no total":       `{"order_ref":"HL-1","currency":"GBP"}`,
	} {
		t.Run(name, func(t *testing.T) {
			h := newHost(t)
			h.configure(`"send_purchases":true`)
			if err := onPurchase(purchaseDelivery(payload)); err != nil {
				t.Fatalf("err = %v", err)
			}
			if n := len(h.callsOf("kv.set")) + len(h.callsOf("db.exec")); n != 0 {
				t.Fatalf("%d writes", n)
			}
		})
	}
}

func TestPurchaseStoreErrorsAreReturned(t *testing.T) {
	h := newHost(t)
	h.configure(`"send_purchases":true`)
	h.failExec = true
	if err := onPurchase(purchaseDelivery(goodPurchase)); err == nil {
		t.Fatal("db error must be returned")
	}
	h.failExec = false
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == "kv.set" {
			return errors.New("kv down")
		}
		return inner(fn, args, out)
	}
	if err := onPurchase(purchaseDelivery(goodPurchase)); err == nil {
		t.Fatal("kv error must be returned")
	}
	callHost = func(string, any, any) error { return errors.New("host down") }
	if err := onPurchase(purchaseDelivery(goodPurchase)); err == nil {
		t.Fatal("settings error must be returned")
	}
}

func TestPurchasePanicIsAcknowledged(t *testing.T) {
	h := newHost(t)
	h.configure(`"send_purchases":true`)
	h.panicOn = "kv.set"
	if err := onPurchase(purchaseDelivery(goodPurchase)); err != nil {
		t.Fatalf("panic: %v", err)
	}
}

func TestMajorUnits(t *testing.T) {
	for _, c := range []struct {
		minor int64
		cur   string
		want  string
	}{{3295, "GBP", "32.95"}, {5, "GBP", "0.05"}, {0, "GBP", "0.00"}, {3295, "JPY", "3295"}, {3295, "KWD", "3.295"}, {7, "KWD", "0.007"}} {
		if got := majorUnits(c.minor, c.cur); got != c.want {
			t.Errorf("majorUnits(%d, %s) = %q, want %q", c.minor, c.cur, got, c.want)
		}
	}
}

func TestPurchaseLeaksNothingToLogs(t *testing.T) {
	h := newHost(t)
	h.configure(`"send_purchases":true`)
	h.failExec = true
	_ = onPurchase(purchaseDelivery(goodPurchase))
	h.failExec = false
	_ = onPurchase(purchaseDelivery(`{`))
	_ = onPurchase(purchaseDelivery(goodPurchase))
	secrets := []string{sampleEmail, strings.ToLower(sampleEmail), sha("jane.doe@example.com"), "32.95", "3295", "tok-secret", "gsecret", "lsecret"}
	scanned := 0
	for _, c := range h.calls {
		if c.fn != "log" && !(c.fn == "db.exec" && strings.Contains(c.args, "INSERT INTO log")) {
			continue
		}
		scanned++
		for _, s := range secrets {
			if strings.Contains(c.args, s) {
				t.Fatalf("%s call leaks %q: %s", c.fn, s, c.args)
			}
		}
	}
	if scanned == 0 {
		t.Fatal("no log calls were scanned")
	}
}

// --- send path ----------------------------------------------------------------

func purchaseSettings(t *testing.T, extra ...string) settings {
	t.Helper()
	h := newHost(t)
	h.configure(extra...)
	s, err := loadSettings()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

var testPurchase = &purchaseInfo{OrderRef: "HL-1042", Value: "32.95", Currency: "GBP"}

func purchaseJob(platform string) job {
	return job{SubmissionID: "order:HL-1042", Form: purchaseForm, Platform: platform, EmHash: sha("jane.doe@example.com"),
		EmGoogleHash: sha("janedoe@example.com"), Purchase: testPurchase}
}

func decode(t *testing.T, r request) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(r.Body, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestBuildGooglePurchase(t *testing.T) {
	s := purchaseSettings(t, `"value":5`, `"currency":"EUR"`)
	for _, purchaseAction := range []string{"", "555"} {
		s.Google.PurchaseActionID = purchaseAction
		req := buildGoogle(s, purchaseJob(platGoogle), "tok", false)
		if !strings.Contains(string(req.Body), `"conversionValue":32.95`) {
			t.Fatalf("value is not the JSON number 32.95: %s", req.Body)
		}
		body := decode(t, req)
		ev := body["events"].([]any)[0].(map[string]any)
		if ev["transactionId"] != "HL-1042" || ev["currency"] != "GBP" {
			t.Fatalf("event = %v", ev)
		}
		want := "987"
		if purchaseAction != "" {
			want = purchaseAction
		}
		if got := body["destinations"].([]any)[0].(map[string]any)["productDestinationId"]; got != want {
			t.Fatalf("productDestinationId = %v, want %s", got, want)
		}
		if _, ok := body["consent"]; ok {
			t.Fatal("a purchase carries no consent block")
		}
	}
}

func TestBuildTikTokPurchase(t *testing.T) {
	s := purchaseSettings(t, `"tiktok_event":"Lead"`, `"value":5`)
	req := buildTikTok(s, purchaseJob(platTikTok), false)
	if !strings.Contains(string(req.Body), `"value":32.95`) {
		t.Fatalf("value is not the JSON number 32.95: %s", req.Body)
	}
	ev := decode(t, req)["data"].([]any)[0].(map[string]any)
	props := ev["properties"].(map[string]any)
	if ev["event"] != "CompletePayment" || ev["event_id"] != "HL-1042" || props["currency"] != "GBP" {
		t.Fatalf("event = %v", ev)
	}
}

func TestBuildLinkedInPurchase(t *testing.T) {
	s := purchaseSettings(t, `"value":5`, `"currency":"EUR"`)
	body := decode(t, buildLinkedIn(s, purchaseJob(platLinkedIn), "tok"))
	if body["eventId"] != "HL-1042" || body["conversion"] != "urn:lla:llaPartnerConversion:5" {
		t.Fatalf("body = %v", body)
	}
	if v := body["conversionValue"].(map[string]any); v["amount"] != "32.95" || v["currencyCode"] != "GBP" {
		t.Fatalf("conversionValue = %v", v)
	}
	s.LinkedIn.PurchaseRuleID = "77"
	body = decode(t, buildLinkedIn(s, purchaseJob(platLinkedIn), "tok"))
	if body["conversion"] != "urn:lla:llaPartnerConversion:77" {
		t.Fatalf("conversion = %v", body["conversion"])
	}
}

const purchaseRow = `{"id":%d,"submission_id":"order:HL-1042","form_slug":"cart","platform":%q,"em_hash":%q,"em_google_hash":%q,"page_path":"","attempts":0,"submitted_at":"2026-11-05T09:59:00Z","created_at":"2026-11-05T09:58:00Z"}`

func purchaseRowJSON(id int, platform string) string {
	return fmt.Sprintf(purchaseRow, id, platform, sha("jane.doe@example.com"), sha("janedoe@example.com"))
}

func TestDeliverPurchaseSendsOrderData(t *testing.T) {
	h := deliveryHost(t, purchaseRowJSON(1, "tiktok"))
	h.kv["purchase:HL-1042"] = testPurchase
	seen := platformHTTP(t, map[string]fetched{"business-api.tiktok.com": {Status: 200, Body: `{"code":0}`}})
	runDeliver(t)
	if len(*seen) != 1 || !strings.Contains(string((*seen)[0].Body), `"event_id":"HL-1042"`) {
		t.Fatalf("requests = %+v", *seen)
	}
	if n := len(logRows(h, "sent")); n != 1 || len(deletes(h)) != 1 {
		t.Fatalf("sent rows %d", n)
	}
	for _, c := range h.execs("INSERT INTO log") {
		if strings.Contains(c.args, "32.95") || strings.Contains(c.args, sha("jane.doe@example.com")) {
			t.Fatalf("log row leaks: %s", c.args)
		}
	}
}

func TestDeliverPurchaseWithoutEmailIsSkipped(t *testing.T) {
	h := deliveryHost(t, `{"id":1,"submission_id":"order:HL-1042","form_slug":"cart","platform":"google","em_hash":null,"em_google_hash":null,"page_path":"","attempts":0}`)
	h.kv["purchase:HL-1042"] = testPurchase
	seen := platformHTTP(t, map[string]fetched{})
	runDeliver(t)
	skipped := logRows(h, "skipped")
	if len(*seen) != 0 || len(skipped) != 1 || argsOf(skipped[0])[5] != "no_identifier" {
		t.Fatalf("skipped %+v", skipped)
	}
}

func TestDeliverPurchaseWithoutKVEntryFails(t *testing.T) {
	h := deliveryHost(t, purchaseRowJSON(1, "tiktok"))
	seen := platformHTTP(t, map[string]fetched{})
	runDeliver(t)
	failed := logRows(h, "failed")
	if len(*seen) != 0 || len(failed) != 1 || argsOf(failed[0])[5] != "purchase_data" || len(deletes(h)) != 1 {
		t.Fatalf("failed %+v", failed)
	}
}

func TestDeliverPurchaseKVErrorReleasesRow(t *testing.T) {
	h := deliveryHost(t, purchaseRowJSON(1, "tiktok"))
	seen := platformHTTP(t, map[string]fetched{})
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == "kv.get" && args.(map[string]string)["key"] == "purchase:HL-1042" {
			return errors.New("kv down")
		}
		return inner(fn, args, out)
	}
	runDeliver(t)
	if len(*seen) != 0 || len(h.execs("UPDATE queue SET lease_until = NULL")) != 1 || len(deletes(h)) != 0 {
		t.Fatalf("row not released: %+v", h.calls)
	}
}

func TestPurchaseWithoutConsentDoesNothing(t *testing.T) {
	for name, raw := range map[string]string{
		"false":  strings.Replace(goodPurchase, `"newsletter_consent":true`, `"newsletter_consent":false`, 1),
		"absent": strings.Replace(goodPurchase, `,"newsletter_consent":true`, "", 1),
	} {
		t.Run(name, func(t *testing.T) {
			h := newHost(t)
			h.configure(`"send_purchases":true`)
			if err := onPurchase(purchaseDelivery(raw)); err != nil {
				t.Fatal(err)
			}
			if n := writes(h); n != 0 {
				t.Fatalf("purchase without the tick made %d calls", n)
			}
		})
	}
}

func TestPurchaseWithConsentQueuesOne(t *testing.T) {
	h := newHost(t)
	h.configure(`"send_purchases":true`, `"linkedin_enabled":false`, `"tiktok_enabled":false`)
	if err := onPurchase(purchaseDelivery(goodPurchase)); err != nil {
		t.Fatal(err)
	}
	if n := len(h.execs("INSERT INTO queue")); n != 1 {
		t.Fatalf("queue inserts = %d", n)
	}
	if got := strings.Join(queuedPlatforms(h), ","); got != "google" {
		t.Fatalf("queued = %q", got)
	}
	if n := len(h.callsOf("kv.set")); n != 1 {
		t.Fatalf("kv.set calls = %d", n)
	}
}
