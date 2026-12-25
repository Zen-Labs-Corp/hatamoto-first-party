package main

import (
	"reflect"
	"strings"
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

func TestRoomFactsKindAndHomeFields(t *testing.T) {
	h := newFakeHost(t)
	h.settings = keysSettings
	long := strings.Repeat("x", 65)
	h.entities = func(string, map[string]any) (string, error) {
		return `{"items":[
{"id":"h1","slug":"larch-cabin","name":"Larch Cabin","status":"published","attributes":{"stay_kind":"entire_place","registration_number":" ESFCTU00001234567 ","location":"Near the lake","beds":"2 doubles","bedrooms":2,"bathrooms":1.5,"check_in_from":"16:00","check_out_by":"10:30","max_adults":4}},
{"id":"h2","slug":"bad","name":"Bad","status":"published","attributes":{"stay_kind":"entire_place","registration_number":"AB\u0000C\nD","check_in_from":"25:00","check_out_by":"9:00","bathrooms":"2.74","bedrooms":"3"}},
{"id":"h3","slug":"long","name":"Long","status":"published","attributes":{"stay_kind":"entire_place","registration_number":"` + long + `"}},
{"id":"r1","slug":"double","name":"Double","status":"published","attributes":{"size_m2":18,"beds":"queen bed"}}],"next_cursor":null}`, nil
	}
	got, err := roomFacts([]string{"h1", "h2", "h3", "r1"})
	if err != nil {
		t.Fatal(err)
	}
	h1 := got["h1"]
	if !h1.home() || h1.Registration != "ESFCTU00001234567" || h1.Location != "Near the lake" || h1.Beds != "2 doubles" ||
		h1.Bedrooms != 2 || h1.Bathrooms != 1.5 || h1.CheckInFrom != "16:00" || h1.CheckOutBy != "10:30" {
		t.Errorf("h1 = %+v", h1)
	}
	h2 := got["h2"]
	if h2.Registration != "ABCD" || h2.CheckInFrom != "" || h2.CheckOutBy != "" || h2.Bathrooms != 2.5 || h2.Bedrooms != 3 {
		t.Errorf("h2 = %+v", h2)
	}
	if n := len([]rune(got["h3"].Registration)); n != 64 {
		t.Errorf("long registration has %d runes, want it capped at 64", n)
	}
	r1 := got["r1"]
	want := roomFact{ID: "r1", Name: "Double", Slug: "double", Facts: "18 m² · queen bed", Kind: kindRoom}
	if !reflect.DeepEqual(r1, want) || r1.home() {
		t.Errorf("r1 = %+v, want %+v", r1, want)
	}
}

func TestRoomFactsHouseGuideHomeOnly(t *testing.T) {
	h := newFakeHost(t)
	h.settings = keysSettings
	h.entities = func(string, map[string]any) (string, error) {
		return `{"items":[
{"id":"h1","slug":"larch","name":"Larch Cabin","status":"published","attributes":{"stay_kind":"entire_place","house_guide":"<h3>Hot tub</h3><p>Cover it.</p>"}},
{"id":"r1","slug":"double","name":"Double","status":"published","attributes":{"house_guide":"<h3>Hot tub</h3><p>Cover it.</p>"}}],"next_cursor":null}`, nil
	}
	got, err := roomFacts([]string{"h1", "r1"})
	if err != nil {
		t.Fatal(err)
	}
	if g := got["h1"].Guide; len(g) != 1 || g[0].Title != "Hot tub" || g[0].Lines[0] != "Cover it." {
		t.Errorf("home guide = %+v", g)
	}
	if got["r1"].Guide != nil {
		t.Errorf("room guide = %+v", got["r1"].Guide)
	}
}
