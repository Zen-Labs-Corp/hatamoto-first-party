package main

import (
	"testing"
)

const roomsList = `{"items":[
{"id":"r1","slug":"double","name":"Double","status":"published","attributes":{"size_m2":18,"beds":"queen bed","view":"courtyard","max_adults":2,"max_children":1,"gallery":["https://img.example.com/a.jpg"]}},
{"id":"r2","slug":"suite","name":"Suite","status":"published","attributes":{"max_adults":3}},
{"id":"r3","slug":"draft","name":"Draft","status":"draft","attributes":{}},
{"id":"r9","slug":"other","name":"Other","status":"published","attributes":{}}],"next_cursor":null}`

func roomsHost(t *testing.T) *fakeHost {
	h := newFakeHost(t)
	h.settings = keysSettings
	h.entities = func(string, map[string]any) (string, error) { return roomsList, nil }
	return h
}

func TestRoomFactsPublishedAmongIDs(t *testing.T) {
	h := roomsHost(t)
	got, err := roomFacts([]string{"r1", "r2", "r3", "r404"})
	if err != nil || len(got) != 2 {
		t.Fatalf("%+v %v", got, err)
	}
	r1 := got["r1"]
	if r1.Name != "Double" || r1.Slug != "double" || r1.Facts != "18 m² · queen bed · courtyard" ||
		r1.Photo != "https://img.example.com/a.jpg" || r1.MaxAdults != 2 || r1.MaxChildren != 1 {
		t.Errorf("r1 = %+v", r1)
	}
	if r2 := got["r2"]; r2.Facts != "" || r2.Photo != "" || r2.MaxAdults != 3 {
		t.Errorf("r2 = %+v", r2)
	}
	if len(h.entityCalls) != 1 {
		t.Errorf("%d entity calls", len(h.entityCalls))
	}
}

func TestRoomFactsPhotoRules(t *testing.T) {
	cases := []struct {
		name    string
		gallery any
		want    string
	}{
		{"https", []any{"https://cdn.example.com/x.jpg"}, "https://cdn.example.com/x.jpg"},
		{"same-site path", []any{"/media/x.jpg"}, "/media/x.jpg"},
		{"first only", []any{"/a.jpg", "/b.jpg"}, "/a.jpg"},
		{"http", []any{"http://cdn.example.com/x.jpg"}, ""},
		{"protocol relative", []any{"//cdn.example.com/x.jpg"}, ""},
		{"javascript", []any{"javascript:alert(1)"}, ""},
		{"data", []any{"data:image/png;base64,AAAA"}, ""},
		{"media id", []any{"01H8XYZ"}, ""},
		{"quote", []any{`/a.jpg" onerror="x`}, ""},
		{"empty list", []any{}, ""},
		{"not a list", "https://cdn.example.com/x.jpg", ""},
		{"not a string", []any{42.0}, ""},
		{"nil", nil, ""},
	}
	for _, c := range cases {
		if got := roomPhoto(c.gallery); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
