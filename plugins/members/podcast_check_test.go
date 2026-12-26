package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"sort"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

var podcastCheckView = map[string][]string{"view": {"podcast_check"}}

func podcastCheckHost(t *testing.T) (*fakeHost, *podcastModel) {
	t.Helper()
	h := podcastFixture(t)
	m := fakePodcastDB(h)
	h.db[sqlPodcastCheckItems] = func(a []any) (string, int64, error) {
		var rows []*podcastItemRow
		for _, r := range m.items {
			if r.Level == argStr(a, 0) {
				rows = append(rows, r)
			}
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
		out := []map[string]any{}
		for _, r := range rows {
			var problems []string
			_ = json.Unmarshal([]byte(r.Problems), &problems)
			out = append(out, map[string]any{"title": r.Title, "guid": r.GUID, "problems": problems})
		}
		return mustJSON(out), 0, nil
	}
	storeFixtureItems(t, h)
	return h, m
}

// checkLines runs the check as the editor and returns the raw body and the
// lines keyed by code (several lines of one code are joined).
func checkLines(t *testing.T) (string, map[string]string, map[string]string) {
	t.Helper()
	res, err := serve(sdk.HTTPRequest{Method: "GET", Pattern: "/admin/members", User: asEditor, Query: podcastCheckView})
	if err != nil || res.Status != http.StatusOK {
		t.Fatalf("check: %v %d %s", err, res.Status, res.Body)
	}
	var body struct {
		Lines []podcastLine `json:"lines"`
	}
	if err := json.Unmarshal([]byte(res.Body), &body); err != nil {
		t.Fatal(err)
	}
	text, level := map[string]string{}, map[string]string{}
	for _, l := range body.Lines {
		text[l.Code] += l.Text + "\n"
		level[l.Code] += l.Level
	}
	return res.Body, text, level
}

func TestPodcastCheckFixture(t *testing.T) {
	_, m := podcastCheckHost(t)
	m.show.OwnerEmail = "show@example.org"
	body, text, level := checkLines(t)
	for _, gated := range []string{"Gated Paid Ep", "Gated Members Ep"} {
		if strings.Contains(body, gated) {
			t.Errorf("gated title %q in the check", gated)
		}
	}
	want := map[string]string{"artwork": "ok", "episodes": "ok", "guid": "ok", "channel": "ok"}
	for code, lv := range want {
		if level[code] != lv {
			t.Errorf("%s: level %q text %q", code, level[code], text[code])
		}
	}
	if !strings.Contains(text["artwork"], "3000 × 3000, square") || !strings.Contains(text["episodes"], "3 episodes") ||
		!strings.Contains(text["guid"], "1 kept from your old host") {
		t.Errorf("texts: %v", text)
	}
}

func TestPodcastCheckArtwork(t *testing.T) {
	for name, tc := range map[string]struct {
		w, h  int
		level string
	}{
		"small":  {1200, 1200, "fail"},
		"wide":   {3000, 2000, "fail"},
		"square": {1400, 1400, "ok"},
	} {
		h, _ := podcastCheckHost(t)
		for _, it := range h.media {
			if it["filename"] == "art.jpg" {
				it["width"], it["height"] = tc.w, tc.h
			}
		}
		if _, _, level := checkLines(t); level["artwork"] != tc.level {
			t.Errorf("%s: %q", name, level["artwork"])
		}
	}
	h, _ := podcastCheckHost(t)
	h.hostErr[sdk.FnMediaList] = &sdk.HostError{Code: sdk.ErrCapabilityDenied}
	if _, text, level := checkLines(t); level["artwork"] != "warn" || !strings.Contains(text["artwork"], "allow media access") {
		t.Errorf("denied: %q %q", level["artwork"], text["artwork"])
	}
}

func TestPodcastCheckDuplicateGUIDAndNotes(t *testing.T) {
	_, m := podcastCheckHost(t)
	m.items["e2"].GUID = "a&b<c"
	m.items["e3"].Problems = `["notes_cut:5210","no_size"]`
	_, text, level := checkLines(t)
	if level["guid"] != "fail" || !strings.Contains(text["guid"], "a&b<c is used by 2 episodes") {
		t.Errorf("guid: %q %q", level["guid"], text["guid"])
	}
	if !strings.Contains(text["notes"], "Plain Ep notes are 5,210 characters; apps cut at 4,000") {
		t.Errorf("notes: %q", text["notes"])
	}
	if level["episodes"] != "warn" || !strings.Contains(text["episodes"], "Plain Ep") {
		t.Errorf("episodes: %q %q", level["episodes"], text["episodes"])
	}
}

func TestPodcastCheckChannelAndEmptyShow(t *testing.T) {
	_, m := podcastCheckHost(t)
	m.show.Category, m.show.OwnerEmail, m.show.Language = "Arts", "", ""
	m.show.ReconcileCursor = "c1"
	clear(m.items)
	_, text, level := checkLines(t)
	if level["episodes"] != "fail" || level["owner_email"] != "fail" || level["reconcile"] != "warn" || level["channel"] != "" {
		t.Errorf("levels %v texts %v", level, text)
	}
	m.show.Category = "Arts - Cooking"
	if _, _, level := checkLines(t); level["category"] != "fail" {
		t.Errorf("category: %v", level)
	}
}

func TestAppleCategories(t *testing.T) {
	if len(appleCategories) != 19 {
		t.Errorf("%d top-level categories", len(appleCategories))
	}
	for _, c := range []struct {
		cat, sub string
		ok       bool
	}{
		{"Arts", "", true}, {"Arts", "Food", true}, {"Arts", "Cooking", false},
		{"True Crime", "", true}, {"True Crime", "Food", false}, {"Nope", "", false}, {"", "", true}, {"", "Food", false},
	} {
		if validCategory(c.cat, c.sub) != c.ok {
			t.Errorf("%q/%q: want %v", c.cat, c.sub, c.ok)
		}
	}
	names := []string{}
	for _, c := range appleCategories {
		names = append(names, c.Name)
	}
	if len(slices.Compact(slices.Clone(names))) != len(names) {
		t.Error("duplicate category")
	}
}
