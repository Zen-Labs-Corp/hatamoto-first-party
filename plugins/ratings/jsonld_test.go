package main

import (
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"

	"hatamoto.dev/sdk"
)

const aggJSON = `{"@type":"AggregateRating","ratingValue":"4.6","ratingCount":31,"bestRating":5,"worstRating":1}`

func ratedDoc(id, schema, status string, doc map[string]any) sdk.JSONLDDoc {
	return sdk.JSONLDDoc{
		Entity: sdk.EntityRef{ID: id, SchemaSlug: schema, Status: status},
		Doc:    doc,
	}
}

func pageDoc() map[string]any {
	return map[string]any{"@context": "https://schema.org", "@type": "WebPage", "name": "Page", "url": "https://example.test/p"}
}

func countCalls(f *fakeHost, fn string) int {
	n := 0
	for _, c := range f.calls {
		if c.fn == fn {
			n++
		}
	}
	return n
}

func TestEnrich(t *testing.T) {
	const settings = `{"schemas":["post"],"min_count":3}`
	for _, tc := range []struct {
		name     string
		d        sdk.JSONLDDoc
		settings string
		setErr   error
		db       func(hostCall, any) error
		wantAgg  string // "" = unchanged
		queries  int
	}{
		{"listed, above min", ratedDoc(testID, "post", "published", pageDoc()), settings, nil, rowsDB(`[[31,"4.6"]]`), aggJSON, 1},
		{"count equals min", ratedDoc(testID, "post", "published", pageDoc()), settings, nil, rowsDB(`[[3,"4.6"]]`), `{"@type":"AggregateRating","ratingValue":"4.6","ratingCount":3,"bestRating":5,"worstRating":1}`, 1},
		{"count below min", ratedDoc(testID, "post", "published", pageDoc()), settings, nil, rowsDB(`[[2,"4.6"]]`), "", 1},
		{"string cells", ratedDoc(testID, "post", "published", pageDoc()), settings, nil, rowsDB(`[["31","4.6"]]`), aggJSON, 1},
		{"unlisted type", ratedDoc(testID, "page", "published", pageDoc()), settings, nil, rowsDB(`[[31,"4.6"]]`), "", 0},
		{"non-uuid id", ratedDoc("p1", "post", "published", pageDoc()), settings, nil, rowsDB(`[[31,"4.6"]]`), "", 0},
		{"unpublished", ratedDoc(testID, "post", "draft", pageDoc()), settings, nil, rowsDB(`[[31,"4.6"]]`), "", 0},
		{"settings error uses defaults", ratedDoc(testID, "post", "published", pageDoc()), "", errors.New("boom"), rowsDB(`[[31,"4.6"]]`), aggJSON, 1},
		{"settings error, default min", ratedDoc(testID, "post", "published", pageDoc()), "", errors.New("boom"), rowsDB(`[[2,"4.6"]]`), "", 1},
		{"db error", ratedDoc(testID, "post", "published", pageDoc()), settings, nil, func(hostCall, any) error { return errors.New("down") }, "", 1},
		{"no rows", ratedDoc(testID, "post", "published", pageDoc()), settings, nil, rowsDB(`[]`), "", 1},
		{"short row", ratedDoc(testID, "post", "published", pageDoc()), settings, nil, rowsDB(`[[31]]`), "", 1},
		{"empty average", ratedDoc(testID, "post", "published", pageDoc()), settings, nil, rowsDB(`[[31,""]]`), "", 1},
		{"non-numeric average", ratedDoc(testID, "post", "published", pageDoc()), settings, nil, rowsDB(`[[31,"abc"]]`), "", 1},
		{"average out of range", ratedDoc(testID, "post", "published", pageDoc()), settings, nil, rowsDB(`[[31,"6.2"]]`), "", 1},
		{"zero votes", ratedDoc(testID, "post", "published", pageDoc()), `{"schemas":["post"]}`, nil, rowsDB(`[[0,"0"]]`), "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeHost{settings: tc.settings, settingsErr: tc.setErr, db: tc.db}
			f.install(t)
			before := map[string]any{}
			for k, v := range tc.d.Doc {
				before[k] = v
			}
			out, err := enrich(tc.d)
			if err != nil {
				t.Fatal(err)
			}
			if got := countCalls(f, "db.query"); got != tc.queries {
				t.Fatalf("db.query calls = %d, want %d", got, tc.queries)
			}
			if !reflect.DeepEqual(tc.d.Doc, before) {
				t.Fatalf("input doc mutated: %v", tc.d.Doc)
			}
			if tc.wantAgg == "" {
				if !reflect.DeepEqual(out.Doc, before) {
					t.Fatalf("doc changed: %v", out.Doc)
				}
				return
			}
			raw, err := json.Marshal(out.Doc[keyAggregate])
			if err != nil {
				t.Fatal(err)
			}
			if string(raw) != tc.wantAgg && !jsonEqual(t, string(raw), tc.wantAgg) {
				t.Fatalf("aggregateRating = %s", raw)
			}
			if len(out.Doc) != len(before)+1 || out.Doc["@type"] != "WebPage" {
				t.Fatalf("unexpected doc %v", out.Doc)
			}
		})
	}
}

func jsonEqual(t *testing.T, a, b string) bool {
	t.Helper()
	var x, y any
	if json.Unmarshal([]byte(a), &x) != nil || json.Unmarshal([]byte(b), &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

func TestEnrichKeepsExistingAggregateRating(t *testing.T) {
	for name, v := range map[string]any{"map": map[string]any{"ratingValue": "1"}, "nil": nil, "string": "x"} {
		t.Run(name, func(t *testing.T) {
			f := &fakeHost{settings: `{"schemas":["post"]}`, db: rowsDB(`[[31,"4.6"]]`)}
			f.install(t)
			doc := pageDoc()
			doc[keyAggregate] = v
			out, err := enrich(ratedDoc(testID, "post", "published", doc))
			if err != nil {
				t.Fatal(err)
			}
			got, has := out.Doc[keyAggregate]
			if !has || !reflect.DeepEqual(got, v) {
				t.Fatalf("aggregateRating = %v, present %v", got, has)
			}
			if len(f.calls) != 0 && countCalls(f, "db.query") != 0 {
				t.Fatalf("unexpected db calls %v", f.calls)
			}
		})
	}
}

func TestEnrichNilDoc(t *testing.T) {
	f := &fakeHost{settings: `{"schemas":["post"]}`, db: rowsDB(`[[31,"4.6"]]`)}
	f.install(t)
	out, err := enrich(ratedDoc(testID, "post", "published", nil))
	if err != nil || out.Doc != nil || len(f.calls) != 0 {
		t.Fatalf("out %v err %v calls %v", out.Doc, err, f.calls)
	}
}

func TestEnrichRecoversFromPanic(t *testing.T) {
	f := &fakeHost{settings: `{"schemas":["post"]}`, db: func(hostCall, any) error { panic("bad") }}
	f.install(t)
	d := ratedDoc(testID, "post", "published", pageDoc())
	out, err := enrich(d)
	if err != nil || len(out.Doc) != len(d.Doc) {
		t.Fatalf("out %v err %v", out.Doc, err)
	}
}

func TestLoadConfigMinCount(t *testing.T) {
	for _, tc := range []struct {
		name, settings string
		want           int
	}{
		{"five", `{"min_count":5}`, 5},
		{"whole float", `{"min_count":2.0}`, 2},
		{"zero", `{"min_count":0}`, 3},
		{"negative", `{"min_count":-1}`, 3},
		{"huge is clamped", `{"min_count":100000000}`, 1000000},
		{"fraction", `{"min_count":2.5}`, 3},
		{"string", `{"min_count":"4"}`, 3},
		{"missing", `{}`, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			(&fakeHost{settings: tc.settings}).install(t)
			if got := loadConfig().MinCount; got != tc.want {
				t.Fatalf("MinCount = %d, want %d", got, tc.want)
			}
		})
	}
	t.Run("other fields survive a bad value", func(t *testing.T) {
		(&fakeHost{settings: `{"schemas":["page"],"allow_change":true,"min_count":"x"}`}).install(t)
		c := loadConfig()
		if c.MinCount != 3 || !c.AllowChange || !reflect.DeepEqual(c.Schemas, []string{"page"}) {
			t.Fatalf("config %+v", c)
		}
	})
}

// The fixture is a point-in-time copy of a merged Product document produced
// by another plugin; ratings only has to leave its members alone.
func loadFixture(t *testing.T) map[string]any {
	t.Helper()
	raw, err := os.ReadFile("testdata/cart_jsonld_offer.json")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func productFake(t *testing.T) {
	t.Helper()
	(&fakeHost{settings: `{"schemas":["product"]}`, db: rowsDB(`[[31,"4.6"]]`)}).install(t)
}

func TestEnrichAfterMergedProductDoc(t *testing.T) {
	productFake(t)
	fixture := loadFixture(t)
	out, err := enrich(ratedDoc(testID, "product", "published", fixture))
	if err != nil {
		t.Fatal(err)
	}
	if _, has := fixture[keyAggregate]; has {
		t.Fatal("fixture mutated")
	}
	if len(out.Doc) != len(fixture)+1 {
		t.Fatalf("members %d, want %d", len(out.Doc), len(fixture)+1)
	}
	for k, v := range fixture {
		if !reflect.DeepEqual(out.Doc[k], v) {
			t.Errorf("member %q changed", k)
		}
	}
	raw, _ := json.Marshal(out.Doc[keyAggregate])
	if !jsonEqual(t, string(raw), aggJSON) {
		t.Fatalf("aggregateRating = %s", raw)
	}
}

// cartMerge mirrors how the cart plugin merges its Product members: it keeps
// every key it does not own and replaces offers and @type.
func cartMerge(doc, product map[string]any) map[string]any {
	out := make(map[string]any, len(doc)+len(product))
	for k, v := range doc {
		out[k] = v
	}
	delete(out, "offers")
	out["@type"] = product["@type"]
	out["offers"] = product["offers"]
	for k, v := range product {
		if _, has := out[k]; !has {
			out[k] = v
		}
	}
	return out
}

func TestEnrichBeforeProductMerge(t *testing.T) {
	productFake(t)
	fixture := loadFixture(t)
	out, err := enrich(ratedDoc(testID, "product", "published", pageDoc()))
	if err != nil {
		t.Fatal(err)
	}
	merged := cartMerge(out.Doc, fixture)
	if !reflect.DeepEqual(merged["offers"], fixture["offers"]) {
		t.Error("offers lost or changed")
	}
	if _, has := merged[keyAggregate]; !has {
		t.Fatal("aggregateRating lost")
	}
	raw, _ := json.Marshal(merged[keyAggregate])
	if !jsonEqual(t, string(raw), aggJSON) {
		t.Fatalf("aggregateRating = %s", raw)
	}
}
