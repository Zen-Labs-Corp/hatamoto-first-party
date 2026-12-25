package main

import (
	"testing"
	"time"
)

func TestPGRefreshResources(t *testing.T) {
	e := openPG(t)
	items := `{"items":[
		{"id":"e1","slug":"hall","name":"Hall","status":"published","path":"/hall","attributes":{"seated":120,"exclusive":true}},
		{"id":"e2","slug":"lawn","name":"Lawn","status":"published","path":"/lawn","attributes":{"seated":40}}],"next_cursor":""}`
	base := e.host
	callHost = func(fn string, args, out any) error {
		if fn == "entities.list" {
			return jsonInto(items, out)
		}
		return base(fn, args, out)
	}
	s := settings{Dates: cleanDates(rawDates{ResourceType: "room"})}
	if !resourcesStale(now()) {
		t.Error("an empty cache is stale")
	}
	for i := 0; i < 2; i++ {
		if err := refreshResources(s); err != nil {
			t.Fatal(err)
		}
	}
	rs, err := loadResources()
	if err != nil || len(rs) != 2 || rs[0].Slug != "hall" || rs[0].Capacity != 120 || len(rs[0].Covers) != 1 || rs[0].Covers[0] != "lawn" {
		t.Fatalf("after two refreshes: %+v, %v", rs, err)
	}
	if resourcesStale(now()) || !resourcesStale(now().Add(2*time.Hour)) {
		t.Error("staleness window is one hour")
	}

	// A held date survives a refresh; a vanished entry leaves the cache.
	seed(t, e, `INSERT INTO dates (resource, date, state, expires_at) VALUES ('lawn', '2030-01-01', 'held', now() + interval '1 day')`)
	items = `{"items":[{"id":"e1","slug":"hall","name":"Hall","status":"published","path":"/hall","attributes":{"seated":120,"exclusive":true}}],"next_cursor":""}`
	if err := refreshResources(s); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM resources_cache`); n != 1 {
		t.Errorf("cache rows = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM dates`); n != 1 {
		t.Errorf("dates rows = %d, want 1 (refresh never deletes dates)", n)
	}
	// An empty list empties the cache and still leaves dates alone.
	items = `{"items":[],"next_cursor":""}`
	if err := refreshResources(s); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM dates`); n != 1 {
		t.Errorf("dates rows = %d after an empty list, want 1", n)
	}
}
