package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

var (
	podcastView  = map[string][]string{"view": {"podcast"}}
	podcastValid = `{"content_type":"episode","title":"Example Show","description":"A show","author":"Ada","owner_name":"Ada",` +
		`"owner_email":"show@example.org","category":"Arts","subcategory":"","language":"en","explicit":false,` +
		`"show_type":"episodic","artwork_url":"/media/art.jpg","funding_url":"/subscribe","funding_label":"Support","locked":true,"new_feed_url":""}`
)

func podcastSave(t *testing.T, user *sdk.HTTPUser, body string) (int, map[string]any) {
	t.Helper()
	return adminCall(t, "POST", "/admin/members", nil, user, podcastView, body)
}

func podcastAdminHost(t *testing.T) (*fakeHost, *podcastModel) {
	t.Helper()
	h := podcastFixture(t)
	m := fakePodcastSync(h)
	h.db[sqlPodcastShowSave] = func(a []any) (string, int64, error) {
		m.show.ContentType, m.show.Title, m.show.OwnerEmail = argStr(a, 0), argStr(a, 1), argStr(a, 5)
		m.show.ShowType, m.show.Locked = argStr(a, 10), a[14] == true
		return "", 1, nil
	}
	h.db[sqlPodcastItemsClear] = func([]any) (string, int64, error) {
		n := int64(len(m.items))
		clear(m.items)
		return "", n, nil
	}
	return h, m
}

func TestPodcastShowEditorReadsOnly(t *testing.T) {
	podcastAdminHost(t)
	code, body := adminGet(t, "/admin/members", asEditor, podcastView)
	if code != 200 || body["editable"] != false || body["feed_url"] != podcastOrigin+"/p/members/podcast.xml" {
		t.Fatalf("editor GET: %d %v", code, body)
	}
	if code, _ := podcastSave(t, asEditor, podcastValid); code != 403 {
		t.Errorf("editor POST: %d", code)
	}
	if code, _ := adminGet(t, "/admin/members", asViewer, podcastView); code != 403 {
		t.Errorf("viewer GET: %d", code)
	}
	if _, body := adminGet(t, "/admin/members", asOwner, podcastView); body["editable"] != true {
		t.Errorf("owner not editable: %v", body)
	}
}

func TestPodcastShowOwnerSaves(t *testing.T) {
	_, m := podcastAdminHost(t)
	code, body := podcastSave(t, asOwner, strings.Replace(podcastValid, "Example Show", "New Name", 1))
	if code != 200 || m.show.Title != "New Name" || body["editable"] != true {
		t.Fatalf("save: %d %v title %q", code, body, m.show.Title)
	}
}

func TestPodcastShowRefusesBadInput(t *testing.T) {
	_, m := podcastAdminHost(t)
	for name, bad := range map[string]string{
		"email":    strings.Replace(podcastValid, "show@example.org", "not-an-email", 1),
		"type":     strings.Replace(podcastValid, `"episode"`, `"Bad Type"`, 1),
		"order":    strings.Replace(podcastValid, "episodic", "random", 1),
		"url":      strings.Replace(podcastValid, "/media/art.jpg", "http://example.org/a.jpg", 1),
		"protocol": strings.Replace(podcastValid, "/subscribe", "//evil.example/x", 1),
		"unknown":  strings.Replace(podcastValid, `"locked":true`, `"locked":true,"extra":1`, 1),
		"long":     strings.Replace(podcastValid, "Example Show", strings.Repeat("x", 256), 1),
	} {
		if code, _ := podcastSave(t, asOwner, bad); code != 400 {
			t.Errorf("%s: %d", name, code)
		}
	}
	if m.show.Title != "Example Show" {
		t.Errorf("a refused save changed the show: %q", m.show.Title)
	}
	res, _ := serve(sdk.HTTPRequest{Method: "POST", Pattern: "/admin/members", User: asOwner, Query: podcastView,
		Body: podcastValid, Headers: map[string]string{"content-type": "text/plain"}})
	if res.Status != 415 {
		t.Errorf("text/plain: %d", res.Status)
	}
}

func TestPodcastShowNewTypeStartsOver(t *testing.T) {
	h, m := podcastAdminHost(t)
	storeFixtureItems(t, h)
	if len(m.items) != 5 {
		t.Fatalf("%d items", len(m.items))
	}
	code, _ := podcastSave(t, asOwner, strings.Replace(podcastValid, `"episode"`, `"talk"`, 1))
	if code != 200 || m.show.ContentType != "talk" || len(m.items) != 0 {
		t.Fatalf("save: %d type %q items %d", code, m.show.ContentType, len(m.items))
	}
}

func TestPodcastShowReportsMissingSiteAddress(t *testing.T) {
	h, _ := podcastAdminHost(t)
	_, body := adminGet(t, "/admin/members", asOwner, podcastView)
	if body["site_address_missing"] != false || body["feed_url"] == "" {
		t.Fatalf("with an address: %v", body)
	}
	withoutAddress(h)
	_, body = adminGet(t, "/admin/members", asOwner, podcastView)
	if body["site_address_missing"] != true || body["feed_url"] != "" {
		t.Fatalf("without an address: %v", body)
	}
}
