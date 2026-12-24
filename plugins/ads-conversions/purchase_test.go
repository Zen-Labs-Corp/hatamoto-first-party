package main

import (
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

const goodPurchase = `{"event_key":"ek","order_ref":"HL-1042","currency":"GBP","total":3295,"email":"Jane.Doe@Example.com"}`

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
