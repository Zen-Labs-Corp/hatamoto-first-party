package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const (
	hashA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	hashB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	idA   = "0a1b2c3d-0000-4000-8000-000000000001"
	idB   = "0a1b2c3d-0000-4000-8000-0000000000ab"
)

func delivery(payload string) sdk.EventDelivery {
	return sdk.EventDelivery{ID: "delivery-1", Key: "delivery-key", Emitter: "cart", Payload: []byte(payload)}
}

func reviewPayload(key, exp string, items ...string) string {
	return fmt.Sprintf(`{"event_key":%q,"order_ref":"ORD-1","expires_at":%q,"items":[%s]}`, key, exp, strings.Join(items, ","))
}

func item(id, hash string) string {
	return fmt.Sprintf(`{"product_id":%q,"token_hash":%q}`, id, hash)
}

const futureExp = "2031-03-01T10:00:00+02:00"

func TestReviewRequestedStoresHashesOnly(t *testing.T) {
	f := &fakeHost{}
	f.install(t)
	upper := strings.ToUpper(idB)
	err := onReviewRequested(delivery(reviewPayload("cart.review_requested-42-1", futureExp, item(idA, hashA), item(upper, hashB))))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 3 || !strings.Contains(f.calls[0].sql, "purchase_tokens") || !strings.Contains(f.calls[1].sql, "review_events") {
		t.Fatalf("calls %+v", f.calls)
	}
	c := f.calls[2]
	if c.fn != "db.exec" || c.sql != sqlReviewTokens || len(c.args) != 3 {
		t.Fatalf("call %+v", c)
	}
	if c.args[0] != "cart.review_requested-42-1" || c.args[1] != "2031-03-01T08:00:00Z" {
		t.Fatalf("args %v", c.args)
	}
	var got []map[string]string
	if err := json.Unmarshal([]byte(c.args[2].(string)), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0]["product_id"] != idA || got[1]["product_id"] != idB || got[1]["token_hash"] != hashB || len(got[0]) != 2 {
		t.Fatalf("items %v", got)
	}
	for _, call := range f.calls {
		if strings.Contains(fmt.Sprint(call.args), "ORD-1") || strings.Contains(fmt.Sprint(call.args), "delivery") {
			t.Fatalf("stored more than asked: %+v", call)
		}
	}
	if strings.Contains(c.args[2].(string), "event_key") || strings.Contains(c.args[2].(string), "order_ref") {
		t.Fatalf("items doc %v", c.args[2])
	}
}

func TestReviewRequestedIgnoresPayloadsNoRetryCanFix(t *testing.T) {
	long := strings.Repeat("k", 121)
	for name, p := range map[string]string{
		"bad json":       `{`,
		"no key":         reviewPayload("", futureExp, item(idA, hashA)),
		"long key":       reviewPayload(long, futureExp, item(idA, hashA)),
		"nul key":        `{"event_key":"a\u0000b","expires_at":"` + futureExp + `","items":[` + item(idA, hashA) + `]}`,
		"bad expiry":     reviewPayload("k", "tomorrow", item(idA, hashA)),
		"no items":       reviewPayload("k", futureExp),
		"bad uuid":       reviewPayload("k", futureExp, item("nope", hashA)),
		"short hash":     reviewPayload("k", futureExp, item(idA, hashA[:63])),
		"uppercase hash": reviewPayload("k", futureExp, item(idA, strings.ToUpper(hashA[:62])+"aa")),
	} {
		f := &fakeHost{}
		f.install(t)
		if err := onReviewRequested(delivery(p)); err != nil || len(f.calls) != 0 {
			t.Errorf("%s: err %v, calls %+v", name, err, f.calls)
		}
	}
}

func TestReviewRequestedUsesAtMost300Items(t *testing.T) {
	f := &fakeHost{}
	f.install(t)
	var items []string
	for i := 0; i < 305; i++ {
		items = append(items, item(idA, hashA))
	}
	if err := onReviewRequested(delivery(reviewPayload("k", futureExp, items...))); err != nil {
		t.Fatal(err)
	}
	var got []map[string]string
	if err := json.Unmarshal([]byte(f.calls[len(f.calls)-1].args[2].(string)), &got); err != nil || len(got) != 300 {
		t.Fatalf("items %d, err %v", len(got), err)
	}
}

func TestReviewRequestedReturnsTheDatabaseError(t *testing.T) {
	f := &fakeHost{db: func(c hostCall, out any) error {
		if c.sql == sqlReviewTokens {
			return errors.New("unavailable")
		}
		return nil
	}}
	f.install(t)
	if err := onReviewRequested(delivery(reviewPayload("k", futureExp, item(idA, hashA)))); err == nil {
		t.Fatal("want the error so the host retries")
	}
}

func TestReviewTokensSQL(t *testing.T) {
	for _, want := range []string{
		"ON CONFLICT (event_key) DO NOTHING",
		"WHERE $2::timestamptz > now()",
		"ON CONFLICT (token_hash) DO NOTHING",
	} {
		if !strings.Contains(sqlReviewTokens, want) {
			t.Errorf("sql lacks %q", want)
		}
	}
}
