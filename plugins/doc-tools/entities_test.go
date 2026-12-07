package main

import (
	"encoding/json"
	"fmt"
	"testing"

	"hatamoto.dev/sdk"
)

func doc(id, slug, parent string) entity {
	return entity{ID: id, SchemaSlug: "doc", Slug: slug, Name: "Name " + id, Status: "published",
		ParentID: parent, Path: "/" + slug, Attributes: map[string]any{}}
}

func TestVisible(t *testing.T) {
	ok := doc("1", "a", "")
	if !visible(ok, "doc") {
		t.Fatal("published doc must be visible")
	}
	draft, withheld, other, nopath := ok, ok, ok, ok
	draft.Status = "draft"
	withheld.BodyWithheld = true
	other.SchemaSlug = "page"
	nopath.Path = ""
	for name, e := range map[string]entity{"draft": draft, "withheld": withheld, "other schema": other, "empty path": nopath} {
		if visible(e, "doc") {
			t.Fatalf("%s must not be visible", name)
		}
	}
}

func TestListPublishedPages(t *testing.T) {
	var cursors []any
	f := newFakeHost(t, func(c call, out any) error {
		cursors = append(cursors, c.Args["cursor"])
		next := "c2"
		items := []entity{doc("1", "a", ""), func() entity { d := doc("2", "b", ""); d.Status = "draft"; return d }()}
		if c.Args["cursor"] == "c2" {
			next = ""
			items = []entity{doc("3", "c", "")}
		}
		b, _ := json.Marshal(map[string]any{"items": items, "next_cursor": next})
		return json.Unmarshal(b, out)
	})
	got, err := listPublished("doc", func(e entity) entity { return e })
	if err != nil || len(got) != 2 || got[1].ID != "3" {
		t.Fatalf("got %v %v", got, err)
	}
	c := f.calls[0]
	if c.Fn != sdk.FnEntitiesList || c.Args["status"] != "published" || c.Args["limit"] != float64(50) || c.Args["schema_slug"] != "doc" {
		t.Fatalf("args %+v", c.Args)
	}
	if cursors[0] != nil || cursors[1] != "c2" {
		t.Fatalf("cursors %v", cursors)
	}
}

func TestListPublishedPageCap(t *testing.T) {
	f := newFakeHost(t, func(c call, out any) error {
		return json.Unmarshal([]byte(`{"items":[],"next_cursor":"more"}`), out)
	})
	if _, err := listPublished("doc", func(e entity) entity { return e }); err != nil {
		t.Fatal(err)
	}
	if n := f.count(sdk.FnEntitiesList); n != 20 {
		t.Fatalf("%d list calls, want 20", n)
	}
}

func TestListPublishedDocCap(t *testing.T) {
	page := 0
	newFakeHost(t, func(c call, out any) error {
		page++
		var items []entity
		for i := range 60 {
			items = append(items, doc(fmt.Sprint(page, "-", i), fmt.Sprint("s", page, "-", i), ""))
		}
		b, _ := json.Marshal(map[string]any{"items": items, "next_cursor": "more"})
		return json.Unmarshal(b, out)
	})
	got, _ := listPublished("doc", func(e entity) entity { return e })
	if len(got) != 1000 {
		t.Fatalf("%d docs, want 1000", len(got))
	}
}

func TestGetByPathNotFound(t *testing.T) {
	newFakeHost(t, func(call, any) error { return &sdk.HostError{Code: sdk.ErrNotFound} })
	if _, found, err := getByPath("/x"); found || err != nil {
		t.Fatalf("found %v err %v", found, err)
	}
	newFakeHost(t, func(call, any) error { return &sdk.HostError{Code: sdk.ErrUnavailable} })
	if _, _, err := getByPath("/x"); err == nil {
		t.Fatal("other host errors must surface")
	}
	f := newFakeHost(t, func(_ call, out any) error { return json.Unmarshal([]byte(`{"id":"7","path":"/x"}`), out) })
	if e, found, err := getByPath("/x"); !found || err != nil || e.ID != "7" || f.calls[0].Args["path"] != "/x" {
		t.Fatalf("got %+v %v %v", e, found, err)
	}
}

func byID(es ...entity) map[string]indexDoc {
	m := map[string]indexDoc{}
	for _, e := range es {
		m[e.ID] = toIndexDoc(e)
	}
	return m
}

func TestSectionAndGroup(t *testing.T) {
	ops := doc("r1", "ops", "")
	ops.Name = "Operating it"
	child := doc("c1", "backup", "r1")
	alone := doc("r2", "intro", "")
	ref := doc("r3", "reference", "")
	refChild := doc("c3", "flags", "r3")
	cli := doc("r4", "cli", "")
	nav := doc("r5", "x", "")
	nav.Name = "Plain"
	nav.Attributes = map[string]any{"nav_title": "Nav name"}
	navChild := doc("c5", "y", "r5")
	all := byID(ops, child, alone, ref, refChild, cli, nav, navChild)
	tests := []struct {
		name           string
		e              entity
		section, group string
	}{
		{"child of root", child, "Operating it", "guide"},
		{"root alone", alone, "", "other"},
		{"reference child", refChild, "Name r3", "reference"},
		{"cli alone", cli, "", "reference"},
		{"nav_title wins", navChild, "Nav name", "guide"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, g := sectionAndGroup(toIndexDoc(tc.e), all)
			if s != tc.section || g != tc.group {
				t.Fatalf("got %q %q, want %q %q", s, g, tc.section, tc.group)
			}
		})
	}
}

func TestSectionAndGroupCycle(t *testing.T) {
	a, b, c := doc("a", "a", "b"), doc("b", "b", "c"), doc("c", "c", "a")
	s, g := sectionAndGroup(toIndexDoc(a), byID(a, b, c))
	if s == "" || g != "guide" {
		t.Fatalf("cycle gave %q %q", s, g)
	}
}

func TestSchemaSlugListArg(t *testing.T) {
	f := newFakeHost(t, func(_ call, out any) error { return json.Unmarshal([]byte(`{"items":[]}`), out) })
	if _, err := listPublished("guide", func(e entity) entity { return e }); err != nil {
		t.Fatal(err)
	}
	if f.calls[0].Args["schema_slug"] != "guide" {
		t.Fatalf("args %+v", f.calls[0].Args)
	}
}
