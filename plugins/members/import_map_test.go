package main

import (
	"encoding/csv"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func readImportFixture(t *testing.T, name string) (header []string, rows [][]string) {
	t.Helper()
	f, err := os.Open("testdata/import/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	all, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return all[0], all[1:]
}

func day(s string) *time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return &t
}

// rec builds an expected record: valid, free, no labels, unless mod says otherwise.
func rec(line int, email string, mod func(*importRecord)) importRecord {
	r := importRecord{Line: line, Email: email, Valid: true, Kind: "free", Labels: []labelEntry{}}
	if mod != nil {
		mod(&r)
	}
	return r
}

func TestImportChunksPresets(t *testing.T) {
	genericMap := mapping{"email": "Mail", "name": "Full name", "note": "Remark", "status": "State",
		"stripe_customer_id": "Customer", "comp_until": "Until", "labels": "Tags", "tier": "Level"}
	cases := []struct {
		file, preset string
		m            mapping
		want         []importRecord
	}{
		{"platform_s.csv", presetS, nil, []importRecord{
			rec(2, "free1@example.com", nil),
			rec(3, "paid1@example.com", func(r *importRecord) { r.Kind = "paid" }),
			rec(4, "paid2@example.com", func(r *importRecord) { r.Kind = "paid" }),
			rec(5, "comp1@example.com", func(r *importRecord) { r.Kind = "comp"; r.CompUntil = day("2027-06-30") }),
			rec(6, "comp2@example.com", func(r *importRecord) { r.Kind = "comp" }),
			rec(7, "comp3@example.com", func(r *importRecord) { r.Kind = "comp"; r.Reason = "end date not read" }),
			rec(8, "off1@example.com", func(r *importRecord) { r.Suppress = "unsubscribe" }),
			rec(9, "paidoff@example.com", func(r *importRecord) { r.Kind = "paid"; r.Suppress = "unsubscribe" }),
			rec(10, "free1@example.com", nil),
			rec(11, "not-an-address", func(r *importRecord) { r.Valid = false; r.Reason = "invalid address" }),
			rec(12, "", func(r *importRecord) { r.Valid = false; r.Reason = "invalid address" }),
			rec(13, "spaced@example.com", func(r *importRecord) { r.Kind = "paid" }),
		}},
		{"platform_g.csv", presetG, nil, []importRecord{
			rec(2, "free1@example.com", func(r *importRecord) {
				r.Name, r.Note = "Free One", "likes tea"
				r.Labels = []labelEntry{{"news", "news"}, {"early-readers", "early readers"}}
			}),
			rec(3, "paid1@example.com", func(r *importRecord) {
				r.Name, r.Kind, r.StripeCustomer = "Paid One", "paid", "cus_ExampleOne1"
				r.Labels = []labelEntry{{"vip", "vip"}}
			}),
			rec(4, "paid2@example.com", func(r *importRecord) { r.Name = "Paid Two" }),
			rec(5, "comp1@example.com", func(r *importRecord) {
				r.Name, r.Kind, r.TierHint = "Comp One", "comp", "Press"
				r.Labels = []labelEntry{{"press", "press"}, {"team", "team"}}
			}),
			rec(6, "comp2@example.com", func(r *importRecord) { r.Name, r.Kind = "Comp Two", "comp" }),
			rec(7, "off1@example.com", func(r *importRecord) {
				r.Name, r.Suppress = "Off One", "unsubscribe"
				r.Labels = []labelEntry{{"old", "old"}}
			}),
			rec(8, "paidoff@example.com", func(r *importRecord) {
				r.Name, r.Kind, r.Suppress, r.StripeCustomer = "Paid Off", "paid", "unsubscribe", "cus_ExampleTwo2"
			}),
			rec(9, "gone1@example.com", func(r *importRecord) {
				r.Name, r.Kind, r.StripeCustomer = "Gone One", "paid", "cus_ExampleGone"
				r.Valid, r.Reason = false, "deleted member"
			}),
			rec(10, "free1@example.com", func(r *importRecord) { r.Name = "Free Again" }),
			rec(11, "not-an-address", func(r *importRecord) {
				r.Name, r.Valid, r.Reason = "Bad Address", false, "invalid address"
			}),
			rec(12, "labels1@example.com", func(r *importRecord) {
				r.Name, r.Reason = "Labels One", "label skipped"
				r.Labels = []labelEntry{{"good", "good"}, {"also-good", "also good"}}
			}),
			rec(13, "quoted@example.com", func(r *importRecord) {
				r.Name, r.Note = "Quote, Name", "line one\nline two"
				r.Labels = []labelEntry{{"a", "a"}, {"b", "b"}}
			}),
		}},
		{"generic.csv", presetGeneric, genericMap, []importRecord{
			rec(2, "free1@example.com", func(r *importRecord) {
				r.Name = "Free One"
				r.Labels = []labelEntry{{"news", "news"}, {"early", "early"}}
			}),
			rec(3, "active1@example.com", func(r *importRecord) { r.Name = "Active One" }),
			rec(4, "subscribed1@example.com", func(r *importRecord) { r.Name = "Subscribed One" }),
			rec(5, "paid1@example.com", func(r *importRecord) {
				r.Name, r.Kind, r.StripeCustomer, r.TierHint = "Paid One", "paid", "cus_ExampleOne1", "Supporter"
			}),
			rec(6, "paid2@example.com", func(r *importRecord) { r.Name, r.Kind = "Paid Two", "paid" }),
			rec(7, "comp1@example.com", func(r *importRecord) {
				r.Name, r.Kind, r.CompUntil, r.TierHint = "Comp One", "comp", day("2027-06-30"), "Press"
				r.Labels = []labelEntry{{"press", "press"}}
			}),
			rec(8, "comp2@example.com", func(r *importRecord) { r.Name, r.Kind = "Comp Two", "comp" }),
			rec(9, "off1@example.com", func(r *importRecord) { r.Name, r.Suppress = "Off One", "unsubscribe" }),
			rec(10, "bounce1@example.com", func(r *importRecord) { r.Name, r.Suppress = "Bounce One", "bounce" }),
			rec(11, "weird1@example.com", func(r *importRecord) {
				r.Name, r.Valid, r.Reason = "Weird One", false, "unknown status"
			}),
			rec(12, "free1@example.com", func(r *importRecord) { r.Name = "Free Again" }),
			rec(13, "broken@", func(r *importRecord) { r.Name, r.Valid, r.Reason = "Broken", false, "invalid address" }),
			rec(14, "idonly@example.com", func(r *importRecord) {
				r.Name, r.Kind, r.StripeCustomer = "Id Only", "paid", "cus_ExampleThree3"
			}),
		}},
	}
	for _, c := range cases {
		t.Run(c.preset, func(t *testing.T) {
			header, rows := readImportFixture(t, c.file)
			if got := detectPreset(header); got != c.preset {
				t.Fatalf("detectPreset = %q, want %q", got, c.preset)
			}
			got, err := mapRows(c.preset, c.m, header, rows, 2)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(c.want) {
				t.Fatalf("%d records, want %d", len(got), len(c.want))
			}
			for i := range got {
				if !reflect.DeepEqual(got[i], c.want[i]) {
					t.Errorf("row %d:\n got %+v\nwant %+v", i, got[i], c.want[i])
				}
			}
		})
	}
}

func TestImportChunksMappingErrors(t *testing.T) {
	header := []string{"Mail", "State"}
	bad := []mapping{
		nil,
		{"status": "State"},
		{"email": ""},
		{"email": "Nope"},
		{"email": "Mail", "colour": "State"},
		{"email": "Mail", "status": "Missing"},
	}
	for _, m := range bad {
		if _, err := mapRows(presetGeneric, m, header, nil, 2); err == nil {
			t.Errorf("mapping %v: want an error", m)
		}
	}
	if _, err := mapRows("other", nil, header, nil, 2); err == nil {
		t.Error("unknown preset: want an error")
	}
	if got := detectPreset([]string{"\ufeffEmail ", "x"}); got != presetGeneric {
		t.Errorf("detectPreset = %q", got)
	}
}

func TestImportChunksLimits(t *testing.T) {
	long := strings.Repeat("é", 400)
	rows := [][]string{{long + "@example.com", long, long, strings.Repeat("x,", 30)}}
	got, err := mapRows(presetGeneric, mapping{"email": "e", "name": "n", "note": "o", "labels": "l"}, []string{"e", "n", "o", "l"}, rows, 2)
	if err != nil {
		t.Fatal(err)
	}
	r := got[0]
	if r.Valid || len([]rune(r.Email)) > maxImportEmail {
		t.Errorf("long address: valid=%v len=%d", r.Valid, len([]rune(r.Email)))
	}
	if len([]rune(r.Name)) != maxImportName {
		t.Errorf("name %d note %d", len([]rune(r.Name)), len([]rune(r.Note)))
	}
	if len(r.Labels) != 1 || r.Labels[0].Slug != "x" {
		t.Errorf("labels = %+v", r.Labels)
	}
}
