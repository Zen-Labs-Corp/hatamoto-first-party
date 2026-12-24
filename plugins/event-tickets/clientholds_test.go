package main

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
)

type hostCall struct {
	sql  string
	args []any
}

// hostLog fakes the host: claimRows answers the claim statements, holdRaw the
// hold, and every statement is recorded.
func hostLog(t *testing.T, claimRows []int64, holdRaw string) *[]hostCall {
	t.Helper()
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	var calls []hostCall
	claims := 0
	callHost = func(fn string, a, out any) error {
		m, _ := a.(map[string]any)
		sql, _ := m["sql"].(string)
		args, _ := m["args"].([]any)
		calls = append(calls, hostCall{sql, args})
		switch {
		case strings.Contains(sql, "INSERT INTO hold_clients"):
			n := claimRows[claims]
			claims++
			return jsonInto(`{"rows_affected":`+string(rune('0'+n))+`}`, out)
		case strings.HasPrefix(sql, "UPDATE hold_clients"):
			return jsonInto(`{"rows_affected":1}`, out)
		}
		return jsonInto(holdRaw, out)
	}
	return &calls
}

func count(calls []hostCall, prefix string) int {
	n := 0
	for _, c := range calls {
		if strings.Contains(c.sql, prefix) {
			n++
		}
	}
	return n
}

const heldRaw = `{"rows":[[{"order_id":7,"full":[],"changed":[]}]]}`
const noOrderRaw = `{"rows":[[{"order_id":null,"full":[7],"changed":[]}]]}`

func testHold() holdIn {
	return holdIn{PayCode: "pay-x", SlotID: 1, HoldMinutes: 5}
}

func TestClientLimitsWithoutKeysAreEmpty(t *testing.T) {
	g := guardedPost{Key: []byte("k")}
	if l := clientLimits(g, settings{}); len(l) != 0 {
		t.Fatalf("limits without keys: %+v", l)
	}
	calls := hostLog(t, nil, heldRaw)
	res, capped, err := holdSlotForClient(nil, testHold(), 2)
	if err != nil || capped || res.OrderID == nil {
		t.Fatalf("%+v %v %v", res, capped, err)
	}
	if n := count(*calls, "hold_clients"); n != 0 {
		t.Errorf("%d hold_clients statements without keys", n)
	}
}

func TestClientLimitsHashTheKeys(t *testing.T) {
	g := guardedPost{Key: []byte("k"), Addr: "raw-addr", Net: "raw-net"}
	limits := clientLimits(g, settings{})
	if len(limits) != 2 || limits[0].kind != "addr" || limits[1].kind != "net" {
		t.Fatalf("limits: %+v", limits)
	}
	hex32 := regexp.MustCompile(`^[0-9a-f]{32}$`)
	for _, l := range limits {
		if !hex32.MatchString(l.hash) || strings.Contains(l.hash, "raw") {
			t.Errorf("hash %q", l.hash)
		}
	}
	if limits[0].hash == limits[1].hash {
		t.Error("addr and net hash alike")
	}
	if limits[0].holds != 2 || limits[0].places != 8 || limits[1].holds != 6 || limits[1].places != 24 {
		t.Errorf("caps: %+v", limits)
	}
	calls := hostLog(t, []int64{1, 1}, heldRaw)
	if _, capped, err := holdSlotForClient(limits, testHold(), 3); err != nil || capped {
		t.Fatalf("%v %v", capped, err)
	}
	c := *calls
	if n := count(c, "INSERT INTO hold_clients"); n != 2 {
		t.Fatalf("%d claims", n)
	}
	for i, l := range limits {
		want := []any{l.kind, l.hash, "pay-x", 3, 5, l.holds, l.places}
		if a, _ := json.Marshal(c[i].args); string(a) != mustJSON(want) {
			t.Errorf("claim %d args %s, want %s", i, a, mustJSON(want))
		}
	}
	for _, call := range c {
		if b, _ := json.Marshal(call.args); strings.Contains(string(b), "raw-") {
			t.Errorf("raw key sent: %s", b)
		}
	}
}

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestClientLimitsAddrOnly(t *testing.T) {
	l := clientLimits(guardedPost{Key: []byte("k"), Addr: "a"}, settings{})
	if len(l) != 1 || l[0].kind != "addr" {
		t.Errorf("%+v", l)
	}
}

func TestClientNetRefusalGivesBackAddrAndSkipsHold(t *testing.T) {
	limits := clientLimits(guardedPost{Key: []byte("k"), Addr: "a", Net: "n"}, settings{})
	calls := hostLog(t, []int64{1, 0}, heldRaw)
	_, capped, err := holdSlotForClient(limits, testHold(), 2)
	if err != nil || !capped {
		t.Fatalf("capped %v err %v", capped, err)
	}
	if n := count(*calls, "UPDATE hold_clients"); n != 1 {
		t.Errorf("%d unclaims, want 1", n)
	}
	if a := (*calls)[len(*calls)-1].args; a[0] != "addr" {
		t.Errorf("gave back %v, want the addr lease", a)
	}
	if n := len(*calls); n != 3 {
		t.Errorf("%d host calls, want 2 claims and 1 give-back (holdSlot must not run)", n)
	}
}

func TestClientHoldWithoutOrderGivesBackBoth(t *testing.T) {
	limits := clientLimits(guardedPost{Key: []byte("k"), Addr: "a", Net: "n"}, settings{})
	calls := hostLog(t, []int64{1, 1}, noOrderRaw)
	res, capped, err := holdSlotForClient(limits, testHold(), 2)
	if err != nil || capped || res.OrderID != nil {
		t.Fatalf("%+v %v %v", res, capped, err)
	}
	if n := count(*calls, "UPDATE hold_clients"); n != 2 {
		t.Errorf("%d unclaims, want 2", n)
	}
}

func TestClientClaimErrorIsNotACap(t *testing.T) {
	limits := clientLimits(guardedPost{Key: []byte("k"), Addr: "a"}, settings{})
	orig := callHost
	defer func() { callHost = orig }()
	callHost = func(fn string, a, out any) error { return errors.New("host down") }
	if _, capped, err := holdSlotForClient(limits, testHold(), 2); err == nil || capped {
		t.Errorf("capped %v err %v", capped, err)
	}
}

func TestClientHoldsRefusalBody(t *testing.T) {
	r := tooManyClientHolds()
	var body struct {
		OK      bool   `json:"ok"`
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(r.Body), &body); err != nil {
		t.Fatal(err)
	}
	if r.Status != 429 || body.OK || body.Error != "client_holds" || body.Message != "Too many open bookings from your connection. Finish or wait a few minutes." {
		t.Errorf("%d %+v", r.Status, body)
	}
}

func TestHoldLimitsWithKeysAreTheConnectionLimits(t *testing.T) {
	g := guardedPost{Key: []byte("k"), Addr: "a", Net: "n"}
	limits, coarse := holdLimits(g, settings{}, 42)
	if coarse || !slices.Equal(limits, clientLimits(g, settings{})) || len(limits) != 2 {
		t.Errorf("coarse %v limits %v", coarse, limits)
	}
	g.Net = ""
	if limits, coarse := holdLimits(g, settings{}, 42); coarse || len(limits) != 1 || limits[0].kind != "addr" {
		t.Errorf("addr only: coarse %v limits %v", coarse, limits)
	}
}

func TestHoldLimitsWithoutKeysAreCoarse(t *testing.T) {
	key := []byte("k")
	limits, coarse := holdLimits(guardedPost{Key: key}, settings{}, 42)
	if !coarse || len(limits) != 2 {
		t.Fatalf("coarse %v limits %v", coarse, limits)
	}
	want := []clientLimit{
		{"net", codeMAC(key, "hold-slot", "42"), 2, coarsePlaces},
		{"net", codeMAC(key, "hold-site", "all"), 12, coarsePlaces},
	}
	if !slices.Equal(limits, want) {
		t.Errorf("limits %v, want %v", limits, want)
	}
	other := coarseLimits(key, 43, settings{})
	if len(limits[0].hash) != 32 || limits[0].hash == other[0].hash || limits[1].hash != other[1].hash {
		t.Errorf("hashes %v / %v", limits, other)
	}
}

func TestCoarseSiteRefusalGivesBackTheSlotLease(t *testing.T) {
	limits := coarseLimits([]byte("k"), 42, settings{})
	calls := hostLog(t, []int64{1, 0}, heldRaw)
	_, capped, err := holdSlotForClient(limits, testHold(), 2)
	if err != nil || !capped {
		t.Fatalf("capped %v err %v", capped, err)
	}
	if n := count(*calls, "UPDATE hold_clients"); n != 1 {
		t.Errorf("%d unclaims, want 1", n)
	}
	if n := len(*calls); n != 3 {
		t.Errorf("%d host calls, want 2 claims and 1 give-back (no hold)", n)
	}
}
