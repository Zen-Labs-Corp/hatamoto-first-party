package main

import (
	"errors"
	"testing"

	"hatamoto.dev/sdk"
)

func episodeDoc(id, schema string) sdk.JSONLDDoc {
	return sdk.JSONLDDoc{
		Entity: sdk.EntityRef{ID: id, SchemaSlug: schema}, BaseURL: podcastOrigin,
		Doc: map[string]any{"@type": "PodcastEpisode", "name": "Ep", "associatedMedia": map[string]any{"contentUrl": "/media/a.mp3"}},
	}
}

func levelRow(h *fakeHost, cell string) {
	h.db[sqlPodcastItemLevel] = func([]any) (string, int64, error) { return cell, 0, nil }
}

func TestPodcastJSONLDStoredLevel(t *testing.T) {
	h := podcastFixture(t)
	for level, keep := range map[string]bool{"paid": false, "members": false, "tiers": false, "public": true} {
		levelRow(h, `["`+level+`"]`)
		in := episodeDoc("e3", "episode")
		out, err := podcastJSONLD(in)
		_, has := out.Doc["associatedMedia"]
		if err != nil || has != keep || out.Doc["name"] != "Ep" {
			t.Errorf("%s: err %v, associatedMedia %v, doc %v", level, err, has, out.Doc)
		}
		if _, still := in.Doc["associatedMedia"]; !still {
			t.Errorf("%s: the input document was changed", level)
		}
	}
}

func TestPodcastJSONLDNoRowReadsEntry(t *testing.T) {
	h := podcastFixture(t)
	levelRow(h, `[]`)
	for id, keep := range map[string]bool{"e3": true, "e4": false, "e5": false, "e1": true} {
		out, _ := podcastJSONLD(episodeDoc(id, "episode"))
		if _, has := out.Doc["associatedMedia"]; has != keep {
			t.Errorf("%s: associatedMedia %v, want %v", id, has, keep)
		}
	}
	out, _ := podcastJSONLD(episodeDoc("missing", "episode"))
	if _, has := out.Doc["associatedMedia"]; has {
		t.Error("an unknown entry kept its audio")
	}
}

func TestPodcastJSONLDFailsClosed(t *testing.T) {
	h := podcastFixture(t)
	h.db[sqlPodcastItemLevel] = func([]any) (string, int64, error) { return "", 0, errors.New("db down") }
	out, err := podcastJSONLD(episodeDoc("e3", "episode"))
	if _, has := out.Doc["associatedMedia"]; err != nil || has {
		t.Fatalf("%v %v", err, out.Doc)
	}
	levelRow(h, `["public"]`)
	h.db[sqlPodcastShow] = func([]any) (string, int64, error) { return "", 0, errors.New("db down") }
	out, _ = podcastJSONLD(episodeDoc("e3", "episode"))
	if _, has := out.Doc["associatedMedia"]; has {
		t.Fatal("a failed show lookup kept the audio")
	}
}

func TestPodcastJSONLDLeavesOthersAlone(t *testing.T) {
	h := podcastFixture(t)
	levelRow(h, `["paid"]`)
	h.calls = nil
	out, _ := podcastJSONLD(episodeDoc("p1", "post"))
	if _, has := out.Doc["associatedMedia"]; !has {
		t.Fatal("another schema lost its media")
	}
	plain := episodeDoc("e4", "episode")
	delete(plain.Doc, "associatedMedia")
	h.calls = nil
	out, _ = podcastJSONLD(plain)
	if len(out.Doc) != 2 {
		t.Fatalf("doc %v", out.Doc)
	}
	for _, c := range h.calls {
		if c.sql == sqlPodcastItemLevel {
			t.Fatal("a page without associatedMedia queried the items")
		}
	}
}

func TestEnrichJSONLDKeepsCourseOffers(t *testing.T) {
	jsonldFixture(t, `{"id":1,"kind":"course","courses":[4],"amount":8950,"currency":"eur","open":true}`, true)
	out, err := enrichJSONLD(courseDoc())
	if err != nil || out.Doc["offers"] == nil {
		t.Fatalf("%v %v", err, out.Doc)
	}
}
