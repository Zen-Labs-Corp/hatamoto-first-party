package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

type fakeLooker struct {
	res   map[string]lookupResult
	calls []string
}

func (f *fakeLooker) lookup(code, email string, b *budget) lookupResult {
	f.calls = append(f.calls, code)
	return f.res[code]
}

func TestDecideCheck(t *testing.T) {
	t0 := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		row  dueCheck
		res  lookupResult
		want checkUpdate
	}{
		{"found", dueCheck{ID: 1, Reason: "lease_expired"}, lookupResult{Found: true, MessageID: "m1"},
			checkUpdate{ID: 1, State: "sent", Why: "recovered", Msg: "m1", Checks: 1}},
		{"found after a miss", dueCheck{ID: 1, Reason: "not_found", Checks: 1}, lookupResult{Found: true, MessageID: "m1"},
			checkUpdate{ID: 1, State: "sent", Why: "recovered", Msg: "m1", Checks: 1}},
		{"first miss", dueCheck{ID: 2, Reason: "timeout"}, lookupResult{},
			checkUpdate{ID: 2, State: "unknown", Why: "not_found", Checks: 1, After: timeArg(t0.Add(recheckDelay))}},
		{"second miss requeues", dueCheck{ID: 3, Reason: "not_found", Attempts: 1, Checks: 1}, lookupResult{},
			checkUpdate{ID: 3, State: "queued", Why: "requeued", Tries: 1, Checks: 1}},
		{"second miss at the attempt cap fails", dueCheck{ID: 4, Reason: "not_found", Attempts: maxAttempts - 1}, lookupResult{},
			checkUpdate{ID: 4, State: "failed", Why: "gave_up_unknown", Tries: 1, Checks: 1}},
		{"second miss just under the cap requeues", dueCheck{ID: 4, Reason: "not_found", Attempts: maxAttempts - 2}, lookupResult{},
			checkUpdate{ID: 4, State: "queued", Why: "requeued", Tries: 1, Checks: 1}},
		{"error keeps the reason", dueCheck{ID: 5, Reason: "unreadable"}, lookupResult{Err: "http_503"},
			checkUpdate{ID: 5, State: "unknown", Why: "unreadable", Checks: 1, After: timeArg(t0.Add(checkErrDelay))}},
		{"error after a miss keeps not_found", dueCheck{ID: 6, Reason: "not_found", Checks: 1}, lookupResult{Err: "timeout"},
			checkUpdate{ID: 6, State: "unknown", Why: "not_found", Checks: 1, After: timeArg(t0.Add(checkErrDelay))}},
		{"error on the last check gives up", dueCheck{ID: 7, Reason: "timeout", Checks: maxChecks - 1}, lookupResult{Err: "http_503"},
			checkUpdate{ID: 7, State: "unknown", Why: "unchecked", Checks: 1}},
		{"error one before the last still retries", dueCheck{ID: 8, Reason: "timeout", Checks: maxChecks - 2}, lookupResult{Err: "http_503"},
			checkUpdate{ID: 8, State: "unknown", Why: "timeout", Checks: 1, After: timeArg(t0.Add(checkErrDelay))}},
		{"inconclusive never requeues", dueCheck{ID: 9, Reason: "not_found", Attempts: 1, Checks: 1}, lookupResult{Err: "no_metadata"},
			checkUpdate{ID: 9, State: "unknown", Why: "not_found", Checks: 1, After: timeArg(t0.Add(checkErrDelay))}},
	}
	for _, c := range cases {
		if got := decideCheck(c.row, c.res, t0); got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func recoverSetup(t *testing.T, due string) (*[]seenSQL, *budget) {
	t.Helper()
	useNLHost(t)
	useClock(t, clock0)
	seen := interceptDB(t,
		sqlRule{contains: "jsonb_build_object('id', s.id, 'code'", fn: okCell(due)},
		sqlRule{contains: "UPDATE sends s SET state = x.st", fn: okCell("null")},
	)
	return seen, testBudget(t)
}

func TestRecoverUnknownResolvesInOneStatement(t *testing.T) {
	due := `[{"id":1,"code":"a","email":"a@example.com","reason":"lease_expired","attempts":0,"checks":0},
		{"id":2,"code":"b","email":"b@example.com","reason":"timeout","attempts":0,"checks":0},
		{"id":3,"code":"c","email":"c@example.com","reason":"timeout","attempts":0,"checks":0}]`
	seen, b := recoverSetup(t, due)
	l := &fakeLooker{res: map[string]lookupResult{
		"a": {Found: true, MessageID: "m-a"}, "b": {}, "c": {Err: "http_503"},
	}}
	if n := recoverUnknown(l, b); n != 3 {
		t.Fatalf("resolved %d", n)
	}
	var resolves []seenSQL
	for _, s := range *seen {
		if strings.Contains(s.sql, "UPDATE sends s SET state = x.st") {
			resolves = append(resolves, s)
		}
	}
	if len(resolves) != 1 {
		t.Fatalf("%d resolve statements", len(resolves))
	}
	var ups []checkUpdate
	if err := json.Unmarshal([]byte(resolves[0].args[0].(string)), &ups); err != nil || len(ups) != 3 {
		t.Fatalf("updates %v %v", ups, err)
	}
	if ups[0].State != "sent" || ups[0].Msg != "m-a" || ups[0].Why != "recovered" ||
		ups[1].State != "unknown" || ups[1].Why != "not_found" || ups[1].After == "" ||
		ups[2].State != "unknown" || ups[2].Why != "timeout" || ups[2].After == "" {
		t.Fatalf("updates %+v", ups)
	}
}

func TestRecoverUnknownStopsOnRateLimit(t *testing.T) {
	due := `[{"id":1,"code":"a","email":"a@example.com","reason":"timeout"},{"id":2,"code":"b","email":"b@example.com","reason":"timeout"}]`
	seen, b := recoverSetup(t, due)
	l := &fakeLooker{res: map[string]lookupResult{"a": {Err: "rate_limited"}}}
	if n := recoverUnknown(l, b); n != 0 || len(l.calls) != 1 {
		t.Fatalf("resolved %d, calls %v", n, l.calls)
	}
	for _, s := range *seen {
		if strings.Contains(s.sql, "UPDATE sends s SET state = x.st") {
			t.Fatal("resolved after a rate limit")
		}
	}
}

func TestRecoverUnknownBudgetSpent(t *testing.T) {
	seen, b := recoverSetup(t, `[{"id":1,"code":"a","email":"a@example.com","reason":"timeout"}]`)
	b.end = now()
	l := &fakeLooker{}
	if n := recoverUnknown(l, b); n != 0 || len(l.calls) != 0 || len(*seen) != 0 {
		t.Fatalf("resolved %d, calls %v, sql %d", n, l.calls, len(*seen))
	}
}
