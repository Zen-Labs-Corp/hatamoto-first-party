package main

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// nlHost is the newsletter test host: the scaffold fake for everything except
// http.fetch (answered from a script and recorded) and kv (an in-memory map).
type nlHost struct {
	*fakeHost
	reqs   []fetchReq
	resp   []fetchResp                // scripted answers, one per request
	answer func(r fetchReq) fetchResp // when set, answers instead of resp
	kv     map[string]string
}

// useNLHost installs the newsletter host over the scaffold fake (D40).
func useNLHost(t *testing.T) *nlHost {
	t.Helper()
	h := &nlHost{fakeHost: newFakeHost(t), kv: map[string]string{}}
	pmDefault = newPMFake(nil)
	base := callHost
	callHost = func(fn string, args, out any) error {
		switch fn {
		case sdk.FnHTTPFetch:
			return h.fetch(args, out)
		case sdk.FnKVGet:
			k := h.key(args)
			v, ok := h.kv[k]
			return jsonInto(mustJSON(map[string]any{"found": ok, "value": v}), out)
		case sdk.FnKVSet:
			var a struct{ Key, Value string }
			b, _ := json.Marshal(args)
			_ = json.Unmarshal(b, &a)
			h.kv[a.Key] = a.Value
			return nil
		case sdk.FnKVList:
			var a struct {
				Prefix string
				Limit  int
			}
			b, _ := json.Marshal(args)
			_ = json.Unmarshal(b, &a)
			var keys []string
			for k := range h.kv {
				if strings.HasPrefix(k, a.Prefix) {
					keys = append(keys, k)
				}
			}
			sort.Strings(keys)
			if a.Limit > 0 && len(keys) > a.Limit {
				keys = keys[:a.Limit]
			}
			return jsonInto(mustJSON(map[string]any{"keys": keys}), out)
		case sdk.FnKVDelete:
			delete(h.kv, h.key(args))
			return nil
		}
		return base(fn, args, out)
	}
	return h
}

func (h *nlHost) key(args any) string {
	var a struct{ Key string }
	b, _ := json.Marshal(args)
	_ = json.Unmarshal(b, &a)
	return a.Key
}

func (h *nlHost) fetch(args, out any) error {
	var r fetchReq
	b, _ := json.Marshal(args)
	_ = json.Unmarshal(b, &r)
	h.reqs = append(h.reqs, r)
	var resp fetchResp
	if h.answer != nil {
		resp = h.answer(r)
	} else {
		if len(h.reqs) > len(h.resp) {
			h.t.Fatalf("unexpected extra request %s %s", r.Method, r.URL)
		}
		resp = h.resp[len(h.reqs)-1]
	}
	if resp.Code != "" {
		return &sdk.HostError{Code: resp.Code, Message: "scripted"}
	}
	return jsonInto(mustJSON(map[string]any{"status": resp.Status, "body": resp.Body}), out)
}

// testBudget is a full tick budget on the (fixed) test clock.
func testBudget(t *testing.T) *budget {
	t.Helper()
	return &budget{end: now().Add(cronBudget)}
}

var clock0 = time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)

// TestNLHostDelegates: db and settings calls reach the scaffold fake; fetch and
// kv never do.
func TestNLHostDelegates(t *testing.T) {
	h := useNLHost(t)
	h.settings = `{"sender_email":"a@example.com"}`
	h.resp = []fetchResp{{Status: 200, Body: "ok"}}
	s, err := loadNL()
	if err != nil || s.SenderEmail != "a@example.com" {
		t.Fatalf("settings: %v %+v", err, s)
	}
	h.db["SELECT 1"] = func([]any) (string, int64, error) { return `1`, 0, nil }
	if err := callHost(sdk.FnDBQuery, map[string]any{"sql": "SELECT 1"}, &struct{}{}); err != nil {
		t.Fatal(err)
	}
	var res struct {
		Status int `json:"status"`
	}
	if err := callHost(sdk.FnHTTPFetch, fetchReq{Method: "GET", URL: "https://x.example"}, &res); err != nil || res.Status != 200 {
		t.Fatalf("fetch: %v %d", err, res.Status)
	}
	_ = callHost(sdk.FnKVSet, map[string]any{"key": "k", "value": "v"}, nil)
	var kv struct {
		Found bool   `json:"found"`
		Value string `json:"value"`
	}
	_ = callHost(sdk.FnKVGet, map[string]any{"key": "k"}, &kv)
	if !kv.Found || kv.Value != "v" {
		t.Fatalf("kv: %+v", kv)
	}
	for _, c := range h.calls {
		switch c.fn {
		case sdk.FnHTTPFetch, sdk.FnKVGet, sdk.FnKVSet, sdk.FnKVDelete:
			t.Errorf("%s reached the scaffold fake", c.fn)
		}
	}
	if len(h.callsOf(sdk.FnSettingsGet)) != 1 || len(h.dbCalls()) != 1 || len(h.reqs) != 1 {
		t.Errorf("calls %d settings, %d db, %d reqs", len(h.callsOf(sdk.FnSettingsGet)), len(h.dbCalls()), len(h.reqs))
	}
}
