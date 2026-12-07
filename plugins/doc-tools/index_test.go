package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// listHost serves docs from entities.list (one page) and kv from kv.
func listHost(t *testing.T, docs []entity, kv *kvStore) *fakeHost {
	t.Helper()
	return newFakeHost(t, func(c call, out any) error {
		if c.Fn == sdk.FnEntitiesList {
			b, _ := json.Marshal(map[string]any{"items": docs})
			return json.Unmarshal(b, out)
		}
		return kv.reply(c, out)
	})
}

func withBody(d entity, desc, content string) entity {
	d.Attributes = map[string]any{"description": desc, "content": content}
	return d
}

func manyDocs(n int) []entity {
	var docs []entity
	for i := range n {
		docs = append(docs, withBody(doc(fmt.Sprint("id", i), fmt.Sprint("s", i), ""), "d", "<p>body</p>"))
	}
	return docs
}

func TestBuildIndexVisibleOnly(t *testing.T) {
	draft, withheld, other := doc("3", "c", ""), doc("4", "d", ""), doc("5", "e", "")
	draft.Status = "draft"
	withheld.BodyWithheld = true
	other.SchemaSlug = "page"
	listHost(t, []entity{doc("1", "a", ""), doc("2", "b", ""), draft, withheld, other}, newKV())
	got, err := buildIndex("doc")
	if err != nil || len(got) != 2 || got[0].ID != "1" || got[1].ID != "2" {
		t.Fatalf("got %+v %v", got, err)
	}
}

func TestBuildIndexBodyText(t *testing.T) {
	long := "<p>" + strings.Repeat("filler ", 1000) + "</p>"
	listHost(t, []entity{
		withBody(doc("1", "a", ""), "About", "<p>Use the <b>zebrafish</b> option.</p><script>x()</script>"),
		withBody(doc("2", "b", ""), "Long", long),
	}, newKV())
	got, _ := buildIndex("doc")
	if !strings.Contains(got[0].Text, "zebrafish") || strings.Contains(got[0].Text, "<") || strings.Contains(got[0].Text, "x()") {
		t.Fatalf("text %q", got[0].Text)
	}
	if got[0].Desc != "About" || got[0].Title != "Name 1" || got[0].Path != "/a" {
		t.Fatalf("entry %+v", got[0])
	}
	if n := utf8.RuneCountInString(got[1].Text); n > 2000 {
		t.Fatalf("%d runes", n)
	}
}

func TestBuildIndexSectionAndGroup(t *testing.T) {
	root := doc("r", "ops", "")
	root.Name = "Operating it"
	listHost(t, []entity{root, doc("c", "backup", "r")}, newKV())
	got, _ := buildIndex("doc")
	if got[1].Section != "Operating it" || got[1].Group != "guide" || got[0].Section != "" || got[0].Group != "other" {
		t.Fatalf("got %+v", got)
	}
}

func TestStoreAndLoadIndex(t *testing.T) {
	kv := newKV()
	f := listHost(t, manyDocs(120), kv)
	fixedNow(t, "2026-12-07T10:00:00Z")
	first, err := loadIndex("doc")
	if err != nil || len(first) != 120 {
		t.Fatalf("got %d %v", len(first), err)
	}
	for _, k := range []string{"idx:0", "idx:1", "idx:2", "idx:meta"} {
		if kv.ttl[k] != 300 {
			t.Fatalf("%s ttl %d", k, kv.ttl[k])
		}
	}
	if _, ok := kv.data["idx:3"]; ok {
		t.Fatal("120 entries need exactly 3 shards")
	}
	var meta indexMeta
	_ = json.Unmarshal(kv.data["idx:meta"], &meta)
	if meta.Slug != "doc" || meta.Shards != 3 || meta.Built != "2026-12-07T10:00:00Z" {
		t.Fatalf("meta %+v", meta)
	}
	lists := f.count(sdk.FnEntitiesList)
	again, err := loadIndex("doc")
	if err != nil || len(again) != 120 || f.count(sdk.FnEntitiesList) != lists {
		t.Fatalf("second load: %d entries, %d list calls", len(again), f.count(sdk.FnEntitiesList)-lists)
	}
	// A different content type setting rebuilds.
	if _, err := loadIndex("guide"); err != nil || f.count(sdk.FnEntitiesList) != lists+1 {
		t.Fatalf("slug change: %v, %d list calls", err, f.count(sdk.FnEntitiesList)-lists)
	}
	// A missing shard rebuilds.
	if _, err := loadIndex("doc"); err != nil {
		t.Fatal(err)
	}
	lists = f.count(sdk.FnEntitiesList)
	delete(kv.data, "idx:1")
	if _, err := loadIndex("doc"); err != nil || f.count(sdk.FnEntitiesList) != lists+1 {
		t.Fatalf("missing shard: %v, %d list calls", err, f.count(sdk.FnEntitiesList)-lists)
	}
}

func TestIndexShardFitsKV(t *testing.T) {
	var shard []indexEntry
	for i := range shardSize {
		shard = append(shard, indexEntry{
			ID: fmt.Sprint("id", i), Title: strings.Repeat("T", 200), Section: strings.Repeat("S", 100), Group: "reference",
			Path: "/" + strings.Repeat("p", 200), Desc: strings.Repeat("d", 500),
			Text: strings.Repeat("\u00e9", textCap),
		})
	}
	b, _ := json.Marshal(shard)
	if len(b) >= 256<<10 {
		t.Fatalf("shard is %d bytes, kv limit is 262144", len(b))
	}
}

func TestStoreIndexKVErrorFailsOpen(t *testing.T) {
	newFakeHost(t, func(c call, out any) error {
		switch c.Fn {
		case sdk.FnEntitiesList:
			b, _ := json.Marshal(map[string]any{"items": manyDocs(3)})
			return json.Unmarshal(b, out)
		case "kv.get", "kv.set":
			return errors.New("kv down")
		}
		return nil
	})
	got, err := loadIndex("doc")
	if err != nil || len(got) != 3 {
		t.Fatalf("got %d %v", len(got), err)
	}
}

func TestLoadIndexListError(t *testing.T) {
	newFakeHost(t, func(c call, out any) error {
		if c.Fn == sdk.FnEntitiesList {
			return errors.New("down")
		}
		return newKV().reply(c, out)
	})
	if _, err := loadIndex("doc"); err == nil {
		t.Fatal("a list error must surface")
	}
}
