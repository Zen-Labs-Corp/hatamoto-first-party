package main

import (
	"errors"
	"testing"

	"hatamoto.dev/sdk"
)

func sitemapSetup(t *testing.T, settings string) (*fakeHost, *[]any) {
	h, _ := site(t)
	h.settings = settings
	h.entities = append(h.entities, map[string]any{"path": "/directory", "url": "https://club.example/directory"})
	var args []any
	h.db[sqlDirectorySitemap] = func(a []any) (string, int64, error) {
		args = a
		return `[{"slug":"oak-co","lastmod":"2026-01-02"},{"slug":"a b","lastmod":"2026-02-03"}]`, 0, nil
	}
	return h, &args
}

var miscFile = sdk.SitemapURLs{Group: "misc", Add: []sdk.SitemapURL{{Loc: "https://club.example/x"}}}

func TestSitemapListsProfiles(t *testing.T) {
	_, args := sitemapSetup(t, `{"directory_enabled":true}`)
	out, err := sitemapFilter(miscFile)
	if err != nil || len(out.Add) != 4 || out.Add[0].Loc != "https://club.example/x" || out.Add[1].Loc != "https://club.example/directory" ||
		out.Add[2].Loc != "https://club.example/directory?member=oak-co" || out.Add[2].LastMod != "2026-01-02" ||
		out.Add[3].Loc != "https://club.example/directory?member=a+b" {
		t.Fatalf("%v %+v", err, out.Add)
	}
	if len(*args) != 2 {
		t.Errorf("the query reads the plan: %v", *args)
	}
}

func TestSitemapAddsNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		settings string
		in       sdk.SitemapURLs
	}{
		"off":          {`{}`, miscFile},
		"members mode": {`{"directory_enabled":true,"directory_mode":"members"}`, miscFile},
		"other group":  {`{"directory_enabled":true}`, sdk.SitemapURLs{Group: "blog"}},
		"locale file":  {`{"directory_enabled":true}`, sdk.SitemapURLs{Group: "misc", Segment: "fr"}},
	} {
		sitemapSetup(t, tc.settings)
		out, err := sitemapFilter(tc.in)
		if err != nil || len(out.Add) != len(tc.in.Add) {
			t.Errorf("%s: %v %+v", name, err, out.Add)
		}
	}
}

func TestSitemapFailsOpen(t *testing.T) {
	h, _ := sitemapSetup(t, `{"directory_enabled":true}`)
	h.db[sqlDirectorySitemap] = func([]any) (string, int64, error) { return "", 0, errors.New("down") }
	if out, err := sitemapFilter(miscFile); err != nil || len(out.Add) != 1 {
		t.Errorf("db down: %v %+v", err, out.Add)
	}
	h, _ = sitemapSetup(t, `{"directory_enabled":true}`)
	h.entities = nil
	if out, err := sitemapFilter(miscFile); err != nil || len(out.Add) != 1 {
		t.Errorf("no entry: %v %+v", err, out.Add)
	}
}
