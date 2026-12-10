package main

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

// call is one recorded host call.
type call struct {
	Fn   string
	Args map[string]any
}

func (c call) sql() string { s, _ := c.Args["sql"].(string); return s }

func (c call) params() []any { a, _ := c.Args["args"].([]any); return a }

// fakeHost records every host call and answers through reply (nil answers
// nothing). It is installed as callHost for the test.
type fakeHost struct {
	calls []call
	reply func(c call, out any) error
}

func newFakeHost(t *testing.T, reply func(c call, out any) error) *fakeHost {
	t.Helper()
	f := &fakeHost{reply: reply}
	oldHost, oldNow := callHost, now
	resetIndexCache()
	t.Cleanup(func() { callHost, now = oldHost, oldNow; resetIndexCache() })
	callHost = func(fn string, args, out any) error {
		raw, _ := json.Marshal(args)
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		c := call{Fn: fn, Args: m}
		f.calls = append(f.calls, c)
		if fn == "log" || f.reply == nil {
			return nil
		}
		return f.reply(c, out)
	}
	return f
}

func (f *fakeHost) count(fn string) int {
	n := 0
	for _, c := range f.calls {
		if c.Fn == fn {
			n++
		}
	}
	return n
}

// sqls returns the SQL of every db call, in order.
func (f *fakeHost) sqls() []string {
	var out []string
	for _, c := range f.calls {
		if c.Fn == "db.exec" || c.Fn == "db.query" {
			out = append(out, c.sql())
		}
	}
	return out
}

// cell answers a db.query with one jsonb cell.
func cell(out any, v string) error {
	if out == nil {
		return nil
	}
	return json.Unmarshal([]byte(`{"rows":[[`+v+`]]}`), out)
}

func fixedNow(t *testing.T, s string) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	now = func() time.Time { return at }
	return at
}

// kvStore answers the kv host calls from a map and records the ttl of each
// write. Use it inside a fakeHost reply: handle reports whether it answered.
type kvStore struct {
	data map[string]json.RawMessage
	ttl  map[string]int
}

func newKV() *kvStore {
	return &kvStore{data: map[string]json.RawMessage{}, ttl: map[string]int{}}
}

func (s *kvStore) handle(c call, out any) (bool, error) {
	key, _ := c.Args["key"].(string)
	switch c.Fn {
	case "kv.set":
		s.data[key], _ = json.Marshal(c.Args["value"])
		if ttl, ok := c.Args["ttl_seconds"].(float64); ok {
			s.ttl[key] = int(ttl)
		}
		return true, nil
	case "kv.delete":
		delete(s.data, key)
		return true, nil
	case "kv.get":
		v, ok := s.data[key]
		if !ok {
			return true, json.Unmarshal([]byte(`{"found":false}`), out)
		}
		b, _ := json.Marshal(map[string]any{"found": true, "value": v})
		return true, json.Unmarshal(b, out)
	}
	return false, nil
}

func (s *kvStore) reply(c call, out any) error {
	_, err := s.handle(c, out)
	return err
}

func TestDBJSONUnwrapsValueAndString(t *testing.T) {
	for name, v := range map[string]string{
		"jsonb value": `[{"n":1}]`,
		"json string": `"[{\"n\":1}]"`,
	} {
		newFakeHost(t, func(c call, out any) error { return cell(out, v) })
		var got []struct{ N int }
		if err := dbJSON("SELECT 1", &got); err != nil || len(got) != 1 || got[0].N != 1 {
			t.Fatalf("%s: %v %+v", name, err, got)
		}
	}
}

func TestDBExecNAndError(t *testing.T) {
	f := newFakeHost(t, func(_ call, out any) error { return json.Unmarshal([]byte(`{"rows_affected":4}`), out) })
	if n, err := dbExecN("DELETE FROM t WHERE a = $1", 1); err != nil || n != 4 {
		t.Fatalf("got %d %v", n, err)
	}
	if c := f.calls[0]; c.Fn != "db.exec" || len(c.params()) != 1 {
		t.Fatalf("got %+v", c)
	}
	newFakeHost(t, func(call, any) error { return errors.New("boom") })
	if err := dbExec("DELETE FROM t"); err == nil {
		t.Fatal("host error must surface")
	}
}

func TestKVStoreAndTTL(t *testing.T) {
	kv := newKV()
	newFakeHost(t, kv.reply)
	var v struct{ A int }
	if ok, err := kvGet("k", &v); ok || err != nil {
		t.Fatalf("missing key: %v %v", ok, err)
	}
	if err := kvSetTTL("k", map[string]int{"A": 3}, 300); err != nil {
		t.Fatal(err)
	}
	if ok, err := kvGet("k", &v); !ok || err != nil || v.A != 3 || kv.ttl["k"] != 300 {
		t.Fatalf("got %v %v %+v ttl %d", ok, err, v, kv.ttl["k"])
	}
	_ = kvDelete("k")
	if ok, _ := kvGet("k", &v); ok {
		t.Fatal("deleted key still found")
	}
}
