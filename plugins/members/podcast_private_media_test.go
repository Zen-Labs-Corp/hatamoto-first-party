package main

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const (
	secretID  = "11111111-2222-3333-4444-555555555555"
	signedURL = "https://example.org/-/pm/tok-" + secretID
)

// privateAudioRig adds a private audio file (no public_url) and two episodes
// that use it, a paid one and a public one, to the private fixture.
func privateAudioRig(t *testing.T) (*fakeHost, *feedRig) {
	t.Helper()
	h := podcastFixture(t)
	h.media = append(h.media,
		map[string]any{"id": secretID, "filename": "secret.mp3", "mime_type": "audio/mpeg", "file_size": 777},
		map[string]any{"id": "99999999-2222-3333-4444-555555555555", "filename": "open.mp3", "mime_type": "audio/mpeg", "file_size": 5, "public_url": "/media/open.mp3"})
	paid := map[string]any{"audio": "/media/secret.mp3", "access": map[string]any{"level": "paid"}}
	byID := map[string]any{"audio": secretID}
	open := map[string]any{"audio": "/media/open.mp3", "access": map[string]any{"level": "paid"}}
	h.entities = append(h.entities, episodeEntry("p1", "Secret Paid Ep", paid),
		episodeEntry("p2", "Secret By Id Public Ep", byID), episodeEntry("p3", "Open Paid Ep", open))
	m := fakePodcastDB(h)
	fakePrivateDB(h, m)
	m2 := &mediaLookup{}
	for _, id := range []string{"e1", "p1", "p2", "p3"} {
		if err := saveItem(buildItem(fixtureEntry(t, h, id), podcastOrigin, m2, ""), now()); err != nil {
			t.Fatal(err)
		}
	}
	rig := newFeedRig(t, h)
	rig.plans[1] = goldPlan()
	return h, rig
}

func TestPrivateAudioFragmentCarriesMarkerNotURL(t *testing.T) {
	h := podcastFixture(t)
	h.media = append(h.media, map[string]any{"id": secretID, "filename": "secret.mp3", "mime_type": "audio/mpeg", "file_size": 777})
	e := episodeEntry("p1", "S", map[string]any{"audio": "/media/secret.mp3"})
	h.entities = append(h.entities, e)
	b := buildItem(fixtureEntry(t, h, "p1"), podcastOrigin, &mediaLookup{}, "")
	want := `<enclosure url="` + privateAudioPrefix + secretID + `" length="777" type="audio/mpeg"/>`
	if !strings.Contains(b.XML, want) {
		t.Fatalf("fragment lacks %s\n%s", want, b.XML)
	}
}

func TestPrivateFeedSignsPrivateAudioForMember(t *testing.T) {
	h, _ := privateAudioRig(t)
	useClock(t, t0)
	res, _ := serve(privateRequest(rigToken+".xml", nil))
	if res.Status != http.StatusOK {
		t.Fatalf("status %d", res.Status)
	}
	if n := strings.Count(res.Body, `<enclosure url="`+signedURL+`" length="777" type="audio/mpeg"/>`); n != 2 {
		t.Fatalf("%d signed enclosures, want 2 (path and id)\n%s", n, res.Body)
	}
	if strings.Contains(res.Body, privateAudioPrefix) {
		t.Fatal("marker left in the feed")
	}
	if !strings.Contains(res.Body, "https://example.org/media/open.mp3") {
		t.Error("public media lost its own address")
	}
	calls := h.callsOf(sdk.FnMediaSign)
	if len(calls) != 1 {
		t.Fatalf("%d sign calls, want 1 batch", len(calls))
	}
	raw := calls[0].raw
	if ids, _ := raw["ids"].([]any); len(ids) != 1 || raw["size"] != "original" || raw["ttl_s"] != 86400.0 {
		t.Fatalf("sign args %v", raw)
	}
}

func TestPrivateFeedSignFailureOmitsEnclosure(t *testing.T) {
	for _, code := range []string{sdk.ErrCapabilityDenied, sdk.ErrUnknownFunction, sdk.ErrPhaseDenied, sdk.ErrUnavailable} {
		h, _ := privateAudioRig(t)
		useClock(t, t0)
		h.signErr = &sdk.HostError{Code: code}
		res, _ := serve(privateRequest(rigToken+".xml", nil))
		if res.Status != http.StatusOK {
			t.Fatalf("%s: status %d", code, res.Status)
		}
		if strings.Contains(res.Body, "secret") || strings.Contains(res.Body, privateAudioPrefix) || strings.Contains(res.Body, "/-/pm/") {
			t.Fatalf("%s: private file leaked\n%s", code, res.Body)
		}
		if !strings.Contains(res.Body, "Secret Paid Ep") || !strings.Contains(res.Body, "https://example.org/media/open.mp3") {
			t.Fatalf("%s: feed lost items or public audio", code)
		}
		if !strings.HasSuffix(res.Headers["ETag"], `-f"`) {
			t.Errorf("%s: etag %q", code, res.Headers["ETag"])
		}
	}
	// A plain error too.
	h, _ := privateAudioRig(t)
	useClock(t, t0)
	h.signErr = errors.New("boom")
	if res, _ := serve(privateRequest(rigToken+".xml", nil)); res.Status != http.StatusOK || strings.Contains(res.Body, privateAudioPrefix) {
		t.Fatalf("status %d", res.Status)
	}
}

func TestPublicFeedNeverHoldsPrivateAudio(t *testing.T) {
	h, _ := privateAudioRig(t)
	body, _, _, err := assembleFeed()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "Secret By Id Public Ep") {
		t.Fatal("public episode missing")
	}
	for _, bad := range []string{privateAudioPrefix, "secret.mp3", secretID, "/-/pm/"} {
		if strings.Contains(body, bad) {
			t.Errorf("public feed holds %q", bad)
		}
	}
	if n := len(h.callsOf(sdk.FnMediaSign)); n != 0 {
		t.Errorf("%d sign calls for the public feed", n)
	}
}

func TestPrivateFeedNonMemberGetsNoSignedLink(t *testing.T) {
	h, rig := privateAudioRig(t)
	useClock(t, t0)
	rig.plans[1] = planState{}
	res, _ := serve(privateRequest(rigToken+".xml", nil))
	if strings.Contains(res.Body, "secret") || strings.Contains(res.Body, "/-/pm/") || strings.Contains(res.Body, secretID) {
		t.Fatalf("lapsed feed holds the file\n%s", res.Body)
	}
	unknown, _ := serve(privateRequest(strings.Repeat("Z", 43)+".xml", nil))
	if unknown.Status != http.StatusNotFound {
		t.Fatalf("status %d", unknown.Status)
	}
	if n := len(h.callsOf(sdk.FnMediaSign)); n != 0 {
		t.Fatalf("%d sign calls before the gate passed", n)
	}
}

func TestPrivateFeedSignedLinksAreNeverCachedAndETagFollowsTheDay(t *testing.T) {
	h, _ := privateAudioRig(t)
	clock := useClock(t, t0)
	first, _ := serve(privateRequest(rigToken+".xml", nil))
	etag := first.Headers["ETag"]
	if !strings.Contains(etag, "-d20270101") {
		t.Fatalf("etag %q", etag)
	}
	for _, b := range privateBodies.m {
		if strings.Contains(b, "/-/pm/") {
			t.Fatal("cache holds a signed link")
		}
	}
	// The same day: 304, no new link.
	signs := len(h.callsOf(sdk.FnMediaSign))
	again, _ := serve(privateRequest(rigToken+".xml", map[string]string{"if-none-match": etag}))
	if again.Status != http.StatusNotModified || len(h.callsOf(sdk.FnMediaSign)) != signs {
		t.Fatalf("status %d", again.Status)
	}
	// The next day: the validator changed, the feed is served with fresh links.
	*clock = t0.Add(24 * time.Hour)
	next, _ := serve(privateRequest(rigToken+".xml", map[string]string{"if-none-match": etag}))
	if next.Status != http.StatusOK || !strings.Contains(next.Headers["ETag"], "-d20270102") || len(h.callsOf(sdk.FnMediaSign)) != signs+1 {
		t.Fatalf("status %d etag %q", next.Status, next.Headers["ETag"])
	}
	// A partial answer's validator is never the day's, so the next poll rebuilds.
	h.signErr = &sdk.HostError{Code: sdk.ErrCapabilityDenied}
	resetPodcastCaches()
	failed, _ := serve(privateRequest(rigToken+".xml", nil))
	retry, _ := serve(privateRequest(rigToken+".xml", map[string]string{"if-none-match": failed.Headers["ETag"]}))
	if retry.Status != http.StatusOK {
		t.Fatalf("a partial feed answered %d to its own validator", retry.Status)
	}
}

func TestSignPrivateAudioBatchesAtTheHostLimit(t *testing.T) {
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	var body strings.Builder
	var sizes []int
	callHost = func(fn string, args, out any) error {
		a := args.(sdk.MediaSignArgs)
		sizes = append(sizes, len(a.IDs))
		links := []sdk.MediaLink{}
		for _, id := range a.IDs {
			links = append(links, sdk.MediaLink{ID: id, URL: "/-/pm/" + id})
		}
		return jsonInto(mustJSON(links), out)
	}
	for i := 0; i < 501; i++ {
		id := "00000000-0000-0000-0000-" + fmt.Sprintf("%012d", i)
		body.WriteString(`<enclosure url="` + privateAudioPrefix + id + `" length="1"/>`)
	}
	out, ok := signPrivateAudio(body.String(), podcastOrigin)
	if !ok || len(sizes) != 2 || sizes[0] != 500 || sizes[1] != 1 || hasPrivateAudio(out) {
		t.Fatalf("ok %v sizes %v", ok, sizes)
	}
}

func TestPrivateNameMatchNeverCrossesHosts(t *testing.T) {
	for _, audio := range []string{"https://cdn.podhost.com/show/secret.mp3", "//cdn.podhost.com/secret.mp3"} {
		h := podcastFixture(t)
		h.media = append(h.media, map[string]any{"id": secretID, "filename": "secret.mp3", "mime_type": "audio/mpeg", "file_size": 777})
		h.entities = append(h.entities, episodeEntry("p1", "S", map[string]any{"audio": audio}))
		b := buildItem(fixtureEntry(t, h, "p1"), podcastOrigin, &mediaLookup{}, "")
		if strings.Contains(b.XML, privateAudioPrefix) {
			t.Fatalf("%s became private\n%s", audio, b.XML)
		}
	}
	// The site's own host still matches.
	h := podcastFixture(t)
	h.media = append(h.media, map[string]any{"id": secretID, "filename": "secret.mp3", "mime_type": "audio/mpeg", "file_size": 777})
	h.entities = append(h.entities, episodeEntry("p1", "S", map[string]any{"audio": podcastOrigin + "/x/secret.mp3"}))
	if b := buildItem(fixtureEntry(t, h, "p1"), podcastOrigin, &mediaLookup{}, ""); !strings.Contains(b.XML, privateAudioPrefix+secretID) {
		t.Fatalf("own-host address not matched\n%s", b.XML)
	}
}

func TestPublicEpisodeWithPrivateAudioIsFlagged(t *testing.T) {
	h := podcastFixture(t)
	h.media = append(h.media, map[string]any{"id": secretID, "filename": "secret.mp3", "mime_type": "audio/mpeg", "file_size": 777})
	h.entities = append(h.entities, episodeEntry("p1", "S", map[string]any{"audio": secretID}))
	b := buildItem(fixtureEntry(t, h, "p1"), podcastOrigin, &mediaLookup{}, "")
	if !(checkItem{Problems: b.Problems}).has("private_audio") {
		t.Fatalf("problems %v", b.Problems)
	}
}

func TestBareFileNameNamesPrivateFile(t *testing.T) {
	h := podcastFixture(t)
	h.media = append(h.media, map[string]any{"id": secretID, "filename": "secret.mp3", "mime_type": "audio/mpeg", "file_size": 777})
	h.entities = append(h.entities, episodeEntry("p1", "S", map[string]any{"audio": "secret.mp3", "access": map[string]any{"level": "paid"}}),
		episodeEntry("p2", "T", map[string]any{"audio": "nothere.mp3"}))
	b := buildItem(fixtureEntry(t, h, "p1"), podcastOrigin, &mediaLookup{}, "")
	if !strings.Contains(b.XML, privateAudioPrefix+secretID) || len(b.Problems) != 0 {
		t.Fatalf("problems %v\n%s", b.Problems, b.XML)
	}
	if b := buildItem(fixtureEntry(t, h, "p2"), podcastOrigin, &mediaLookup{}, ""); !(checkItem{Problems: b.Problems}).has("bad_audio_url") {
		t.Fatalf("problems %v", b.Problems)
	}
}

func TestSignFallsBackPerIDOnInvalidArgument(t *testing.T) {
	h, _ := privateAudioRig(t)
	useClock(t, t0)
	stale := "aaaaaaaa-2222-3333-4444-555555555555"
	body := `<enclosure url="` + privateAudioPrefix + stale + `" length="1"/><enclosure url="` + privateAudioPrefix + secretID + `" length="1"/>`
	out, ok := signPrivateAudio(body, podcastOrigin)
	if ok || strings.Contains(out, stale) || !strings.Contains(out, "/-/pm/tok-"+secretID) {
		t.Fatalf("ok %v\n%s", ok, out)
	}
	_ = h
}

func TestPrivateFeedNotModifiedWithoutCache(t *testing.T) {
	h, _ := privateAudioRig(t)
	useClock(t, t0)
	first, _ := serve(privateRequest(rigToken+".xml", nil))
	resetPodcastCaches()
	signs := len(h.callsOf(sdk.FnMediaSign))
	again, _ := serve(privateRequest(rigToken+".xml", map[string]string{"if-none-match": first.Headers["ETag"]}))
	if again.Status != http.StatusNotModified || len(h.callsOf(sdk.FnMediaSign)) != signs {
		t.Fatalf("status %d, %d sign calls", again.Status, len(h.callsOf(sdk.FnMediaSign))-signs)
	}
}

func TestPrivateFeedValidatorChangesEveryTwelveHours(t *testing.T) {
	_, _ = privateAudioRig(t)
	clock := useClock(t, t0.Add(-2*time.Hour)) // 10:00 UTC
	first, _ := serve(privateRequest(rigToken+".xml", nil))
	*clock = t0.Add(time.Hour) // 13:00, the same UTC day
	next, _ := serve(privateRequest(rigToken+".xml", map[string]string{"if-none-match": first.Headers["ETag"]}))
	if next.Status != http.StatusOK || next.Headers["ETag"] == first.Headers["ETag"] {
		t.Fatalf("status %d etag %q", next.Status, next.Headers["ETag"])
	}
}
