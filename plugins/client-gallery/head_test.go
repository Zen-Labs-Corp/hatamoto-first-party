package main

import (
	"encoding/json"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// headTags runs the registered render.head filter for a path.
func headTags(t *testing.T, path string) []sdk.HeadTag {
	t.Helper()
	h := newFakeHost(t)
	in, _ := json.Marshal(sdk.HeadContext{Path: path})
	out, err := guest.Handle(sdk.RenderHead.Export(), in)
	if err != nil {
		t.Fatal(err)
	}
	h.noCalls()
	var c sdk.HeadContext
	if err := json.Unmarshal(out, &c); err != nil {
		t.Fatal(err)
	}
	return c.Tags
}

// TestRobotsHead checks one noindex robots tag on /galleries and /g/*, none elsewhere.
func TestRobotsHead(t *testing.T) {
	for path, want := range map[string]int{"/galleries": 1, "/g/abc1234567": 1, "/": 0, "/gallery": 0, "/g": 0, "/galleries/x": 0} {
		tags := headTags(t, path)
		if len(tags) != want {
			t.Errorf("%s: %d tags, want %d", path, len(tags), want)
			continue
		}
		if want == 1 && (tags[0].Kind != "meta" || tags[0].Attrs["name"] != "robots" || tags[0].Attrs["content"] != "noindex, nofollow") {
			t.Errorf("%s: %+v", path, tags[0])
		}
	}
}
