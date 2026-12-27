package main

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func sqlCalls(calls []hostCall, fn, prefix string) int {
	n := 0
	for _, c := range calls {
		if s, _ := c.args["sql"].(string); c.fn == fn && strings.HasPrefix(s, prefix) {
			n++
		}
	}
	return n
}

func TestStandingsCacheHitIsOneQuery(t *testing.T) {
	calls := fakeHost(func(fn, sql string, out any) error {
		if strings.HasPrefix(sql, "SELECT c.body FROM fx_standings_cache") {
			return queryCells(`{"tables":[{"title":"T"}],"empty":"No tables yet."}`)(fn, sql, out)
		}
		return nil
	})
	got := standingsContent(map[string]string{"season": "3"})
	if tables, _ := got["tables"].([]any); len(tables) != 1 {
		t.Fatalf("content %v", got)
	}
	if n := len(dbCalls(*calls)); n != 3 { // cache get, settings, site info
		t.Fatalf("%d host calls", n)
	}
	if sqlCalls(*calls, sdk.FnDBQuery, "") != 1 || sqlCalls(*calls, sdk.FnDBExec, "") != 0 {
		t.Fatalf("a hit must be one db query and no write: %+v", *calls)
	}
}

func TestStandingsCacheMissBuildsAndStores(t *testing.T) {
	calls := fakeHost(func(fn, sql string, out any) error {
		if strings.HasPrefix(sql, "WITH l AS") {
			return queryCells(tablesJSON(1, 1))(fn, sql, out)
		}
		return nil // cache get: no row
	})
	got := standingsContent(nil)
	if tables, _ := got["tables"].([]map[string]any); len(tables) != 1 {
		t.Fatalf("content %v", got)
	}
	if sqlCalls(*calls, sdk.FnDBQuery, "") != 2 || sqlCalls(*calls, sdk.FnDBExec, "INSERT INTO fx_standings_cache") != 1 {
		t.Fatalf("want 2 reads and 1 put: %+v", *calls)
	}
	for _, c := range *calls {
		if c.fn == sdk.FnDBExec {
			a := c.args["args"].([]any)
			if a[0] != "0|0|1|UTC" || a[1] != float64(1) || !strings.Contains(a[2].(string), `"tables"`) {
				t.Errorf("put args %v", a)
			}
		}
	}
}

func TestStandingsCacheSkipsEmptyAndFailsOpen(t *testing.T) {
	calls := fakeHost(func(fn, sql string, out any) error {
		if strings.HasPrefix(sql, "WITH l AS") {
			return queryCells(`{"gen":1,"total":0,"divisions":[]}`)(fn, sql, out)
		}
		return nil
	})
	if got := standingsContent(nil); got["empty"] != "No tables yet." {
		t.Fatalf("content %v", got)
	}
	if sqlCalls(*calls, sdk.FnDBExec, "") != 0 {
		t.Error("an empty result was cached")
	}
	calls = fakeHost(func(fn, sql string, out any) error {
		switch {
		case strings.HasPrefix(sql, "WITH l AS"):
			return queryCells(tablesJSON(1, 1))(fn, sql, out)
		case fn == sdk.FnDBQuery, fn == sdk.FnDBExec:
			return errors.New("secret detail")
		}
		return nil
	})
	got := standingsContent(nil)
	if tables, _ := got["tables"].([]map[string]any); len(tables) != 1 {
		t.Fatalf("a cache error must fall back to a fresh build: %v", got)
	}
	for _, c := range *calls {
		if c.fn == sdk.FnLog && strings.Contains(c.args["message"].(string), "secret") {
			t.Error("a log line carries the error text")
		}
	}
}

func TestServeBumpsTheGenerationOnWrites(t *testing.T) {
	status := 200
	routeTable["POST /test/write"] = route{false, func(sdk.HTTPRequest) sdk.HTTPResponse { return sdk.HTTPResponse{Status: status} }}
	routeTable["GET /test/read"] = route{false, func(sdk.HTTPRequest) sdk.HTTPResponse { return sdk.HTTPResponse{Status: 200} }}
	t.Cleanup(func() { delete(routeTable, "POST /test/write"); delete(routeTable, "GET /test/read") })
	bumps := func(method, pattern string) int {
		calls := fakeHost(func(string, string, any) error { return nil })
		if _, err := serve(adminReq(method, pattern, "editor")); err != nil {
			t.Fatal(err)
		}
		return sqlCalls(*calls, sdk.FnDBExec, sqlCacheBump)
	}
	if n := bumps(http.MethodPost, "/test/write"); n != 1 {
		t.Errorf("a successful write bumps %d times", n)
	}
	if n := bumps(http.MethodGet, "/test/read"); n != 0 {
		t.Errorf("a GET bumps %d times", n)
	}
	status = 422
	if n := bumps(http.MethodPost, "/test/write"); n != 0 {
		t.Errorf("a refused write bumps %d times", n)
	}
	status = 200
	fakeHost(func(string, string, any) error { return errors.New("down") })
	if resp, err := serve(adminReq(http.MethodPost, "/test/write", "editor")); err != nil || resp.Status != 200 {
		t.Errorf("a failed bump must not fail the write: %d, %v", resp.Status, err)
	}
}

func TestLinkResultBumpsTheGenerationInOneStatement(t *testing.T) {
	if !strings.Contains(sqlLinkResult, "g AS (UPDATE fx_cache_gen SET gen = gen + 1 WHERE EXISTS (SELECT 1 FROM m))") {
		t.Error("sqlLinkResult lacks the generation bump")
	}
	assertGuard(t, sqlLinkResult)
}

func TestMaintainBumpsAndPrunesTheCache(t *testing.T) {
	calls := fakeHost(func(string, string, any) error { return nil })
	_ = maintain(sdk.CronEvent{})
	if sqlCalls(*calls, sdk.FnDBExec, sqlCacheBump) != 1 || sqlCalls(*calls, sdk.FnDBExec, sqlCachePrune) != 1 {
		t.Errorf("maintain must bump once and prune once: %+v", *calls)
	}
}

func TestCacheKeyIsBounded(t *testing.T) {
	if k := tablesKey(1, 2, 3, strings.Repeat("z", 200)); len(k) > 120 || !strings.HasPrefix(k, "1|2|3|zzz") {
		t.Errorf("key %q", k)
	}
	for _, sql := range []string{sqlCacheGet, sqlCachePut, sqlCacheBump, sqlCachePrune} {
		assertGuard(t, sql)
	}
}
