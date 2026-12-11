package main

import (
	"testing"
)

func TestPGCollectionsStore(t *testing.T) {
	e := openPG(t)
	ins := `INSERT INTO collections (slug, title, kind, created_at, updated_at) VALUES ($1, 'T', 'rules', now(), now())`
	seed(t, e, ins, "knit")

	c, ok, err := collectionBySlug("knit")
	if err != nil || !ok || c.Title != "T" || c.Match != matchAll || c.Sort != sortNew || c.Published || c.UpdatedAt == "" {
		t.Fatalf("read back: %+v %v %v", c, ok, err)
	}
	if _, ok, err := collectionBySlug("other"); err != nil || ok {
		t.Errorf("unknown slug: %v %v", ok, err)
	}
	all, err := readCollections(true)
	if err != nil || len(all) != 1 || all[0].Slug != slugAll {
		t.Errorf("published list = %+v %v", all, err)
	}
	if all, _ = readCollections(false); len(all) != 2 {
		t.Errorf("full list = %d", len(all))
	}

	if err := dbExec(sqlMembersUpsert, "knit", `[{"id":"p1","at":1,"price":5,"name":"a","opts":[null,null,null],"sale":false,"keys":[""],"cont":[]}]`, stamp(now())); err != nil {
		t.Fatal(err)
	}
	if err := dbExec(sqlMembersUpsert, "knit", `[]`, stamp(now())); err != nil {
		t.Fatalf("upsert twice: %v", err)
	}
	items, fresh, ok, err := readMembers("knit")
	if err != nil || !ok || len(items) != 0 {
		t.Fatalf("members: %v %v %v", items, ok, err)
	}
	_ = fresh
}

func TestPGCollectionsConstraints(t *testing.T) {
	e := openPG(t)
	ins := `INSERT INTO collections (slug, title, kind, created_at, updated_at) VALUES ($1, 'T', 'rules', now(), now())`
	seed(t, e, ins, "knit")
	for _, slug := range []string{"knit", "all", "Bad Slug"} {
		if err := dbExec(ins, slug); err == nil {
			t.Errorf("slug %q accepted", slug)
		}
	}
	if err := dbExec(`INSERT INTO collections (slug, title, kind, created_at, updated_at) VALUES ('x', 'T', 'odd', now(), now())`); err == nil {
		t.Error("kind odd accepted")
	}
}
