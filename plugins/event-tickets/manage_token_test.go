package main

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
	"time"
)

func TestManageToken(t *testing.T) {
	tok, hash, err := newManageToken()
	if err != nil {
		t.Fatal(err)
	}
	if !manageTokRe.MatchString(tok) {
		t.Errorf("token %q is not 64 lowercase hex", tok)
	}
	sum := sha256.Sum256([]byte(tok))
	if hash != hex.EncodeToString(sum[:]) || hash != manageHash(tok) {
		t.Errorf("hash %q is not the sha256 of the token", hash)
	}
	if tok2, hash2, _ := newManageToken(); tok2 == tok || hash2 == hash {
		t.Error("two tokens are equal")
	}
	if got := manageURL("https://example.org", tok); got != "https://example.org/p/event-tickets/manage/"+tok {
		t.Errorf("url %q", got)
	}
}

func TestManageSig(t *testing.T) {
	orig := now
	defer func() { now = orig }()
	base := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	key := []byte("0123456789abcdef0123456789abcdef")
	sig := manageSig(key, "cancel", "h1", "", base)

	for name, c := range map[string]struct {
		age  time.Duration
		want string
	}{
		"fresh":    {10 * time.Second, "ok"},
		"too new":  {time.Second, "stale"},
		"too old":  {61 * time.Minute, "stale"},
		"30 min":   {30 * time.Minute, "ok"},
		"an hour":  {time.Hour, "ok"},
		"3 second": {3 * time.Second, "ok"},
	} {
		now = func() time.Time { return base.Add(c.age) }
		if ms, state := manageSigCheck(key, "cancel", "h1", "", sig); state != c.want || (state != "bad" && ms == "") {
			t.Errorf("%s: %q %q, want %q", name, ms, state, c.want)
		}
	}

	now = func() time.Time { return base.Add(10 * time.Second) }
	flipped := sig[:len(sig)-1] + map[bool]string{true: "1", false: "0"}[strings.HasSuffix(sig, "0")]
	for name, c := range map[string]struct{ action, hash, arg, sig string }{
		"action": {"move", "h1", "", sig},
		"hash":   {"cancel", "h2", "", sig},
		"arg":    {"cancel", "h1", "7", sig},
		"hex":    {"cancel", "h1", "", flipped},
		"empty":  {"cancel", "h1", "", ""},
		"no mac": {"cancel", "h1", "", "123"},
	} {
		if _, state := manageSigCheck(key, c.action, c.hash, c.arg, c.sig); state != "bad" {
			t.Errorf("%s: state %q, want bad", name, state)
		}
	}
	if _, state := manageSigCheck([]byte("another key another key another!"), "cancel", "h1", "", sig); state != "bad" {
		t.Errorf("other key: state %q, want bad", state)
	}
}

func TestReadManagedFilters(t *testing.T) {
	orig := callHost
	defer func() { callHost = orig }()
	var sql string
	var args []any
	callHost = func(fn string, a, out any) error {
		m, _ := a.(map[string]any)
		sql, _ = m["sql"].(string)
		args, _ = m["args"].([]any)
		return jsonInto(`{"rows":[[null]]}`, out)
	}
	m, err := readManaged("abc")
	if err != nil || m != nil {
		t.Fatalf("%v %v, want nil booking", m, err)
	}
	for _, want := range []string{"manage_hash = $1", "anonymised_at IS NULL", "status IN (", "a.status = 'active'"} {
		if !strings.Contains(sql, want) {
			t.Errorf("SQL lacks %q", want)
		}
	}
	if len(args) != 1 || args[0] != "abc" {
		t.Errorf("args %v", args)
	}
}

func TestReadManagedDecodes(t *testing.T) {
	orig := callHost
	defer func() { callHost = orig }()
	callHost = func(fn string, a, out any) error {
		return jsonInto(`{"rows":[[{"id":7,"slot_id":3,"event_id":"walk","status":"paid","provider":"stripe","pay_code":"pc","payment_ref":"pi_1",
"currency":"EUR","total_cents":2000,"refunded_cents":0,"starts_at":"2027-03-05T10:00:00Z",
"tickets":[{"code":"c1","type_name":"Adult","type_id":4,"places":2}],"places":2,"count":1,"whole":false}]]}`, out)
	}
	m, err := readManaged("abc")
	if err != nil || m == nil {
		t.Fatalf("%v %v", m, err)
	}
	if m.ID != 7 || m.SlotID != 3 || m.Total != 2000 || m.Places != 2 || len(m.Tickets) != 1 || m.Tickets[0].TypeID != 4 || !m.Starts.Equal(time.Date(2027, 3, 5, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("%+v", m)
	}
}
