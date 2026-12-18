package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func i64(v int64) *int64 { return &v }

func TestPriceMinor(t *testing.T) {
	cases := []struct {
		name string
		in   any
		want *int64
	}{
		{"int", float64(425000), i64(42500000)},
		{"fraction", 1150.5, i64(115050)},
		{"zero", float64(0), i64(0)},
		{"comma text", "425,000", i64(42500000)},
		{"space and decimals", " 1150.50", i64(115050)},
		{"one decimal", "1150.5", i64(115050)},
		{"currency sign", "£425000", i64(42500000)},
		{"euro sign", "€ 1,250", i64(125000)},
		{"json number", json.Number("99"), i64(9900)},
		{"float text exact", "0.29", i64(29)},
		{"three decimals", "1150.505", nil},
		{"negative text", "-5", nil},
		{"negative number", float64(-1), nil},
		{"letters", "abc", nil},
		{"two signs", "£$5", nil},
		{"empty", "", nil},
		{"too big number", 1e13, nil},
		{"too big text", "1000000000000", nil},
		{"largest text", "999999999999.99", i64(99999999999999)},
		{"nil", nil, nil},
		{"bool", true, nil},
		{"list", []any{1.0}, nil},
	}
	for _, c := range cases {
		got := priceMinor(c.in)
		if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
			t.Errorf("%s: priceMinor(%v) = %v, want %v", c.name, c.in, deref(got), deref(c.want))
		}
	}
}

func deref(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func TestRowForUsesConfiguredAttributes(t *testing.T) {
	s := defaultSettings()
	s.Attr["price_attr"] = "cost"
	s.Attr["status_attr"] = "state"
	s.Currency = "EUR"
	e := entityDTO{ID: "e1", SchemaSlug: "listing", Name: " Orchard Row ", Status: "published",
		PublishedAt: "2026-03-04T05:06:07+01:00",
		Attributes: map[string]any{
			"cost": "425,000", "state": "for_sale", "price": 1.0, "status": "ignored",
			"market": "sale", "featured": "true", "area": []any{"a1", "a2"}, "contact": "c1",
			"latitude": 51.5, "longitude": "-0.12", "location_precision": "exact", "extra": "kept",
		}}
	r := rowFor(e, s)
	if r.EntityID != "e1" || r.SchemaSlug != "listing" || r.Name != "Orchard Row" || r.Status != "for_sale" ||
		r.Market != "sale" || r.Currency != "EUR" || !r.Featured || r.LocationPrecision != "exact" {
		t.Fatalf("row = %+v", r)
	}
	if r.PriceMinor == nil || *r.PriceMinor != 42500000 {
		t.Errorf("price = %v", deref(r.PriceMinor))
	}
	if r.AreaID == nil || *r.AreaID != "a1" || r.ContactID == nil || *r.ContactID != "c1" {
		t.Errorf("refs = %v %v", r.AreaID, r.ContactID)
	}
	if r.Latitude == nil || *r.Latitude != 51.5 || r.Longitude == nil || *r.Longitude != -0.12 {
		t.Errorf("coords = %v %v", r.Latitude, r.Longitude)
	}
	if r.ListedAt == nil || *r.ListedAt != "2026-03-04T04:06:07Z" {
		t.Errorf("listed_at = %v", r.ListedAt)
	}
	if r.Facets["extra"] != "kept" || len(r.Facets) != len(e.Attributes)-2 {
		t.Errorf("facets = %v", r.Facets)
	}
	if _, ok := r.Facets["latitude"]; ok {
		t.Error("facets hold the latitude")
	}
	if _, ok := r.Facets["longitude"]; ok {
		t.Error("facets hold the longitude")
	}
}

func TestRowForFacetsDropRenamedCoordinates(t *testing.T) {
	s := defaultSettings()
	s.Attr["latitude_attr"] = "lat"
	s.Attr["longitude_attr"] = "lon"
	r := rowFor(entityDTO{ID: "e1", Attributes: map[string]any{"lat": 51.5, "lon": -0.12, "latitude": 1.0, "town": "Oxford"}}, s)
	if _, ok := r.Facets["lat"]; ok {
		t.Error("facets hold the renamed latitude")
	}
	if _, ok := r.Facets["lon"]; ok {
		t.Error("facets hold the renamed longitude")
	}
	if r.Facets["latitude"] != 1.0 || r.Facets["town"] != "Oxford" {
		t.Errorf("facets = %v", r.Facets)
	}
	if r.Latitude == nil || *r.Latitude != 51.5 {
		t.Errorf("latitude column = %v", r.Latitude)
	}
}

func TestRowForPrecisionDefault(t *testing.T) {
	s := defaultSettings()
	cases := []struct {
		def, attr, want string
	}{
		{"area", "", "area"}, {"exact", "", "exact"}, {"exact", "area", "area"},
		{"area", "exact", "exact"}, {"exact", "junk", "exact"}, {"", "", "area"},
	}
	for _, c := range cases {
		s.DefaultPrecision = c.def
		r := rowFor(entityDTO{ID: "e1", Attributes: map[string]any{"location_precision": c.attr}}, s)
		if r.LocationPrecision != c.want {
			t.Errorf("default %q attr %q: precision %q, want %q", c.def, c.attr, r.LocationPrecision, c.want)
		}
	}
}

func TestRowForAddressHash(t *testing.T) {
	s := defaultSettings()
	e := entityDTO{ID: "e1", Attributes: map[string]any{"address_line": "1 High St", "town": "Oxford"}}
	r := rowFor(e, s)
	if r.AddressHash != addressHash("1 high st, oxford") || r.AddressHash == "" {
		t.Errorf("address hash = %q", r.AddressHash)
	}
	if rowFor(entityDTO{ID: "e2"}, s).AddressHash != "" {
		t.Error("an entry without an address must have an empty hash")
	}
}

func TestRowForDefaultsAndOddValues(t *testing.T) {
	s := defaultSettings()
	r := rowFor(entityDTO{ID: "e2", SchemaSlug: "listing"}, s)
	if r.Status != "" || r.Market != "" || r.PriceMinor != nil || r.Featured || r.AreaID != nil || r.ContactID != nil ||
		r.Latitude != nil || r.Longitude != nil || r.LocationPrecision != "area" || r.ListedAt != nil ||
		r.Facets == nil || len(r.Facets) != 0 {
		t.Fatalf("row = %+v", r)
	}
	odd := rowFor(entityDTO{ID: "e3", PublishedAt: "yesterday", Attributes: map[string]any{
		"featured": "yes", "area": []any{}, "contact": 5.0, "latitude": 91.0, "longitude": "x",
		"location_precision": "Exact", "status": 3.0, "market": true,
	}}, s)
	if odd.Featured || odd.AreaID != nil || odd.ContactID != nil || odd.Latitude != nil || odd.Longitude != nil ||
		odd.LocationPrecision != "area" || odd.Status != "3" || odd.Market != "" || odd.ListedAt != nil {
		t.Fatalf("row = %+v", odd)
	}
	for _, f := range []any{true, "TRUE", " true "} {
		if !isTrue(f) {
			t.Errorf("isTrue(%v) = false", f)
		}
	}
}

func TestRowJSONUsesColumnNames(t *testing.T) {
	raw, err := json.Marshal(rowFor(entityDTO{ID: "e1"}, defaultSettings()))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	for _, col := range []string{"entity_id", "schema_slug", "status", "market", "price_minor", "currency", "featured",
		"area_id", "contact_id", "latitude", "longitude", "location_precision", "facets", "name", "listed_at", "path", "photo", "address_hash"} {
		if _, ok := m[col]; !ok {
			t.Errorf("row JSON lacks %q", col)
		}
	}
}

func TestUpsertAndDeleteUseOneCall(t *testing.T) {
	h := newFakeHost(t)
	assertGuardWords(t, upsertSQL)
	if err := upsertRows(nil); err != nil || len(h.calls) != 0 {
		t.Fatalf("empty upsert: err %v calls %d", err, len(h.calls))
	}
	rows := []entryRow{rowFor(entityDTO{ID: "e1"}, defaultSettings()), rowFor(entityDTO{ID: "e2"}, defaultSettings())}
	if err := upsertRows(rows); err != nil {
		t.Fatal(err)
	}
	if err := deleteRow("e1"); err != nil {
		t.Fatal(err)
	}
	if len(h.calls) != 2 || h.calls[0].sql != upsertSQL || len(h.calls[0].args) != 1 {
		t.Fatalf("calls = %+v", h.calls)
	}
	assertGuardWords(t, h.calls[1].sql)
	if h.calls[1].args[0] != "e1" {
		t.Errorf("delete args = %v", h.calls[1].args)
	}
}

func TestSitePathAndRowPhoto(t *testing.T) {
	long := "/" + strings.Repeat("a", 600)
	for in, want := range map[string]string{
		"/entries/orchard-row": "/entries/orchard-row", "//x": "", "javascript:x": "", "": "", "/a b": "", "/a\\b": "", "/a\nb": "", long: "",
	} {
		if got := sitePath(in); got != want {
			t.Errorf("sitePath(%q) = %q, want %q", in, got, want)
		}
	}
	g := func(v any) map[string]any { return map[string]any{"gallery": v} }
	for name, c := range map[string]struct {
		attrs map[string]any
		want  string
	}{
		"site path":   {g([]any{"/media/a.jpg"}), "/media/a.jpg"},
		"https":       {g([]any{"https://cdn.example.com/a.jpg"}), "https://cdn.example.com/a.jpg"},
		"scheme-rel":  {g([]any{"//x"}), ""},
		"javascript":  {g([]any{"javascript:x"}), ""},
		"http":        {g([]any{"http://x"}), ""},
		"media id":    {g([]any{"media-id"}), ""},
		"empty":       {g([]any{""}), ""},
		"long":        {g([]any{long}), ""},
		"not array":   {g("/media/a.jpg"), ""},
		"number":      {g([]any{1.0}), ""},
		"no hostname": {g([]any{"https:///a.jpg"}), ""},
		"none":        {map[string]any{}, ""},
	} {
		if got := rowPhoto(c.attrs); got != c.want {
			t.Errorf("%s: rowPhoto = %q, want %q", name, got, c.want)
		}
	}
	r := rowFor(entityDTO{ID: "e1", Path: "/entries/orchard-row", Attributes: g([]any{"/media/a.jpg"})}, defaultSettings())
	if r.Path != "/entries/orchard-row" || r.Photo != "/media/a.jpg" {
		t.Errorf("rowFor path/photo = %q %q", r.Path, r.Photo)
	}
}

func TestFacetsForKeepsShortPlainBodyLabel(t *testing.T) {
	got := facetsFor(map[string]any{"body": "Compact", "excerpt": "Tall", "content": "Wide"})
	if got["body"] != "Compact" || got["excerpt"] != "Tall" || got["content"] != "Wide" {
		t.Errorf("short labels dropped: %v", got)
	}
	for name, v := range map[string]any{
		"html":    "<p>Long rich text</p>",
		"long":    strings.Repeat("a", 65),
		"newline": "a\nb",
		"number":  12,
		"object":  map[string]any{"a": "b"},
		"empty":   "",
	} {
		if _, ok := facetsFor(map[string]any{"body": v})["body"]; ok {
			t.Errorf("%s: body kept", name)
		}
	}
	got = facetsFor(map[string]any{"page_doc": "Compact", "page_sections": "Compact"})
	if len(got) != 0 {
		t.Errorf("page keys kept: %v", got)
	}
}

func TestRowForJobCarriesCardAndRolePrice(t *testing.T) {
	e := entityDTO{ID: "j1", SchemaSlug: "listing", Name: "Tinsmith", Status: "published", Attributes: jobAttrs()}
	r := rowFor(e, defaultSettings())
	if r.PriceMinor == nil || *r.PriceMinor != 4500000 || r.Currency != "GBP" {
		t.Errorf("price %v %q", deref(r.PriceMinor), r.Currency)
	}
	if r.LD == nil || r.LD.Card == nil || r.LD.Card.Company != "Tinsmith Labs" || r.LD.Card.Period != "year" {
		t.Errorf("ld = %+v", r.LD)
	}
	e.Attributes = map[string]any{"price": 425000.0, "town": "Bath"}
	r = rowFor(e, defaultSettings())
	if r.PriceMinor == nil || *r.PriceMinor != 42500000 || r.Currency != defaultSettings().Currency {
		t.Errorf("realty price %v %q", deref(r.PriceMinor), r.Currency)
	}
}
