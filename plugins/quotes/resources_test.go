package main

import (
	"reflect"
	"testing"
)

func resSet(slug string, exclusive bool) resource {
	return resource{Slug: slug, Name: slug, Exclusive: exclusive}
}

func TestResolveCovers(t *testing.T) {
	rs := []resource{resSet("a", false), resSet("b", false), resSet("x", true), resSet("y", true)}
	got := resolveCovers(rs, map[string][]string{"a": {"b", "a", "ghost", "b"}, "y": {}})
	want := map[string][]string{
		"a": {"b"},           // setting overrides, no self, no unknown, no repeat
		"b": {},              // single, nothing set
		"x": {"a", "b", "y"}, // exclusive tick covers every other
		"y": {},              // setting overrides the tick with nothing
	}
	for _, r := range got {
		if !reflect.DeepEqual(r.Covers, want[r.Slug]) {
			t.Errorf("covers of %s = %v, want %v", r.Slug, r.Covers, want[r.Slug])
		}
	}
}

func TestListResourceEntries(t *testing.T) {
	h := newFakeHost(t)
	h.list = func(args map[string]any) (string, error) {
		if args["cursor"] == "c2" {
			return `{"items":[{"id":"e3","slug":"lawn","name":"Lawn","status":"published","path":"/lawn","attributes":{"seated":"x","exclusive":"yes"}}],"next_cursor":""}`, nil
		}
		return `{"items":[
			{"id":"e1","slug":"hall","name":"Hall","status":"published","path":"/hall","attributes":{"seated":120,"exclusive":true}},
			{"id":"e2","slug":"Bad Slug","name":"Bad","status":"published","attributes":{}},
			{"id":"e4","slug":"draft","name":"Draft","status":"draft","attributes":{}}],"next_cursor":"c2"}`, nil
	}
	s := settings{Dates: cleanDates(rawDates{ResourceType: "room"})}
	rs, err := listResourceEntries(s)
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 2 || rs[0].Slug != "hall" || rs[0].Capacity != 120 || !rs[0].Exclusive || rs[0].URL != "/hall" ||
		rs[1].Slug != "lawn" || rs[1].Capacity != 0 || rs[1].Exclusive {
		t.Fatalf("resources = %+v", rs)
	}
	if h.lists[0]["schema_slug"] != "room" || h.lists[0]["status"] != "published" {
		t.Errorf("list args = %v", h.lists[0])
	}
}

func TestRefreshResourcesOffDoesNothing(t *testing.T) {
	h := newFakeHost(t)
	if err := refreshResources(settings{}); err != nil {
		t.Fatal(err)
	}
	if len(h.other) != 0 || len(h.dbCalls()) != 0 {
		t.Errorf("dates off made host calls: %v %v", h.other, h.dbCalls())
	}
}
