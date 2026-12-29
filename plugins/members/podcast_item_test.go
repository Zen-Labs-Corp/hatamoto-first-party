package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func fixtureEntry(t *testing.T, h *fakeHost, id string) podcastEntry {
	t.Helper()
	var e podcastEntry
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"id": id}, &e); err != nil {
		t.Fatal(err)
	}
	return e
}

func hasProblem(b builtItem, p string) bool {
	for _, x := range b.Problems {
		if x == p {
			return true
		}
	}
	return false
}

func TestBuildItemImported(t *testing.T) {
	h := podcastFixture(t)
	b := buildItem(fixtureEntry(t, h, "e1"), podcastOrigin, &mediaLookup{}, "")
	if b.GUID != "a&b<c" || b.Level != "public" {
		t.Fatalf("guid %q level %q", b.GUID, b.Level)
	}
	for _, want := range []string{
		`<enclosure url="https://example.org/media/e1.mp3" length="1234" type="audio/mpeg"/>`,
		`<itunes:episode>1</itunes:episode>`, `<itunes:season>2</itunes:season>`,
		`<itunes:duration>600</itunes:duration>`, `>Ada Guest</podcast:person>`,
		`href="https://example.org/guests/ada"`, `img="https://example.org/media/ada.jpg"`,
	} {
		if !strings.Contains(b.XML, want) {
			t.Errorf("fragment lacks %s\n%s", want, b.XML)
		}
	}
	if len(b.Problems) != 0 {
		t.Fatalf("problems %v", b.Problems)
	}
	// One lookup tells a private file from a public one; the entry's size and type win.
	if n := len(h.callsOf(sdk.FnMediaList)); n > 1 {
		t.Fatalf("%d media lookups for one episode", n)
	}
}

func TestBuildItemAuthorFromField(t *testing.T) {
	h := podcastFixture(t)
	e := fixtureEntry(t, h, "e1")
	plain := buildItem(e, podcastOrigin, &mediaLookup{}, "").XML
	if strings.Contains(plain, "<itunes:author>") {
		t.Fatalf("author without a field: %s", plain)
	}
	if got := buildItem(e, podcastOrigin, &mediaLookup{}, "speaker").XML; got != plain {
		t.Fatalf("empty value changed the fragment:\n%s\n%s", got, plain)
	}
	e.Attributes["speaker"] = "Jo"
	if got := buildItem(e, podcastOrigin, &mediaLookup{}, "").XML; got != plain {
		t.Fatalf("empty field changed the fragment: %s", got)
	}
	got := buildItem(e, podcastOrigin, &mediaLookup{}, "speaker").XML
	want := "<itunes:explicit>false</itunes:explicit><itunes:author>Jo</itunes:author>"
	if !strings.Contains(got, want) {
		t.Fatalf("no author after explicit: %s", got)
	}
	e.Attributes["speaker"] = "A & B"
	if got := buildItem(e, podcastOrigin, &mediaLookup{}, "speaker").XML; !strings.Contains(got, "<itunes:author>A &amp; B</itunes:author>") {
		t.Fatalf("author not escaped: %s", got)
	}
}

func TestBuildItemSizeFromMedia(t *testing.T) {
	h := podcastFixture(t)
	b := buildItem(fixtureEntry(t, h, "e2"), podcastOrigin, &mediaLookup{}, "")
	if !strings.Contains(b.XML, `<enclosure url="https://example.org/media/e2.mp3" length="4567" type="audio/mpeg"/>`) {
		t.Fatalf("enclosure: %s", b.XML)
	}
	if !strings.Contains(b.XML, "<guid isPermaLink=\"false\">urn:uuid:e2</guid>") ||
		!strings.Contains(b.XML, "<itunes:duration>3723</itunes:duration>") ||
		!strings.Contains(b.XML, "<link>https://example.org/podcast/e2</link>") {
		t.Fatalf("mapping: %s", b.XML)
	}
	if len(b.Problems) != 0 {
		t.Fatalf("problems %v", b.Problems)
	}
}

func TestBuildItemMediaDenied(t *testing.T) {
	h := podcastFixture(t)
	h.hostErr[sdk.FnMediaList] = &sdk.HostError{Code: sdk.ErrCapabilityDenied}
	m := &mediaLookup{}
	b := buildItem(fixtureEntry(t, h, "e2"), podcastOrigin, m, "")
	if !hasProblem(b, "no_media_access") || !hasProblem(b, "no_size") || !hasProblem(b, "no_type") {
		t.Fatalf("problems %v", b.Problems)
	}
	if !strings.Contains(b.XML, `<enclosure url="https://example.org/media/e2.mp3" length="0"`) {
		t.Fatalf("enclosure missing: %s", b.XML)
	}
	buildItem(fixtureEntry(t, h, "e2"), podcastOrigin, m, "")
	if n := len(h.callsOf(sdk.FnMediaList)); n != 1 {
		t.Fatalf("%d media calls after a denial, want 1", n)
	}
}

func TestBuildItemMediaErrorFailsOpen(t *testing.T) {
	h := podcastFixture(t)
	h.hostErr[sdk.FnMediaList] = &sdk.HostError{Code: sdk.ErrUnavailable}
	b := buildItem(fixtureEntry(t, h, "e2"), podcastOrigin, &mediaLookup{}, "")
	if !hasProblem(b, "no_size") || hasProblem(b, "no_media_access") {
		t.Fatalf("problems %v", b.Problems)
	}
}

func TestBuildItemLevels(t *testing.T) {
	h := podcastFixture(t)
	want := map[string]string{"e1": "public", "e2": "public", "e3": "public", "e4": "paid", "e5": "members"}
	for id, level := range want {
		if got := buildItem(fixtureEntry(t, h, id), podcastOrigin, &mediaLookup{}, "").Level; got != level {
			t.Errorf("%s level %q, want %q", id, got, level)
		}
	}
	e := fixtureEntry(t, h, "e1")
	e.Attributes["access"] = []any{"odd"}
	if got := buildItem(e, podcastOrigin, &mediaLookup{}, "").Level; got == "public" {
		t.Fatalf("unparseable access read as public")
	}
}

func TestBuildItemNoOrigin(t *testing.T) {
	h := podcastFixture(t)
	b := buildItem(fixtureEntry(t, h, "e1"), "", &mediaLookup{}, "")
	if !hasProblem(b, "no_origin") {
		t.Fatalf("problems %v", b.Problems)
	}
}

func TestBuildItemGuestsSkipUnpublishedAndCap(t *testing.T) {
	h := podcastFixture(t)
	h.entities = append(h.entities, map[string]any{
		"id": "g2", "slug": "bob", "name": "Bob Draft", "schema_slug": "guest", "status": "draft", "attributes": map[string]any{},
	}, map[string]any{
		"id": "g3", "slug": "cy", "name": "Cy Slug", "schema_slug": "guest", "status": "published", "attributes": map[string]any{},
	})
	e := fixtureEntry(t, h, "e1")
	e.Attributes["guests"] = []any{"g1", "g2", "cy", map[string]any{"id": "gone"}}
	b := buildItem(e, podcastOrigin, &mediaLookup{}, "")
	if !strings.Contains(b.XML, "Ada Guest") || !strings.Contains(b.XML, "Cy Slug") || strings.Contains(b.XML, "Bob Draft") {
		t.Fatalf("guests: %s", b.XML)
	}
	many := make([]any, 20)
	for i := range many {
		many[i] = "g1"
	}
	if got := len(podcastGuests(many, podcastOrigin)); got != podcastGuestMax {
		t.Fatalf("%d guests, want %d", got, podcastGuestMax)
	}
}

func TestBuildItemAudioURLCheck(t *testing.T) {
	h := podcastFixture(t)
	for _, bad := range []string{"javascript:alert(1)", "data:audio/mpeg;base64,AA", "//evil.example/a.mp3", "ftp://x/a.mp3"} {
		e := fixtureEntry(t, h, "e1")
		e.Attributes["audio"] = bad
		b := buildItem(e, podcastOrigin, &mediaLookup{}, "")
		if strings.Contains(b.XML, "<enclosure") || !hasProblem(b, "no_audio") || !hasProblem(b, "bad_audio_url") {
			t.Errorf("%q: problems %v\n%s", bad, b.Problems, b.XML)
		}
	}
	for _, ok := range []string{"/media/e1.mp3", "http://cdn.example/a.mp3", "https://cdn.example/a.mp3"} {
		e := fixtureEntry(t, h, "e1")
		e.Attributes["audio"] = ok
		b := buildItem(e, podcastOrigin, &mediaLookup{}, "")
		if !strings.Contains(b.XML, "<enclosure") || hasProblem(b, "bad_audio_url") {
			t.Errorf("%q: problems %v\n%s", ok, b.Problems, b.XML)
		}
	}
}
