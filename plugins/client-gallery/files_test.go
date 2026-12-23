package main

import (
	"encoding/json"
	"strconv"
	"testing"

	"hatamoto.dev/sdk"
)

// TestFilesOrderAndFilter checks case-insensitive name order, then id, and that SVG and non-images are dropped.
func TestFilesOrderAndFilter(t *testing.T) {
	in := []mediaItem{
		{ID: "b", Filename: "b.jpg", MimeType: "image/jpeg"},
		{ID: "x", Filename: "a.svg", MimeType: "image/svg+xml"},
		{ID: "c", Filename: "C.png", MimeType: "image/png"},
		{ID: "d", Filename: "doc.pdf", MimeType: "application/pdf"},
		{ID: "a2", Filename: "A.jpg", MimeType: "image/jpeg"},
		{ID: "a1", Filename: "a.jpg", MimeType: "image/jpeg"},
		{ID: "e", Filename: "e.bin"},
	}
	var got []string
	for _, it := range orderFiles(in) {
		got = append(got, it.ID)
	}
	want := []string{"a1", "a2", "b", "c"}
	if len(got) != len(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
}

// TestFilesSyncChunks checks 4500 files go in 3 inserts of 2000, 2000 and 500 rows with pos 0..4499.
func TestFilesSyncChunks(t *testing.T) {
	h := newFakeHost(t)
	items := make([]mediaItem, 4500)
	for i := range items {
		items[i] = mediaItem{ID: "m" + strconv.Itoa(i), Filename: "f" + strconv.Itoa(10000+i) + ".jpg", MimeType: "image/jpeg"}
	}
	if err := syncFiles(7, map[string][]mediaItem{"set": items}); err != nil {
		t.Fatal(err)
	}
	if len(h.calls) != 3 {
		t.Fatalf("%d calls", len(h.calls))
	}
	next := 0
	for i, size := range []int{2000, 2000, 500} {
		c := h.calls[i]
		if c.fn != sdk.FnDBExec || c.sql != sqlFilesInsert || c.args[0] != float64(7) || c.args[1] != "set" {
			t.Fatalf("call %d: %+v", i, c)
		}
		assertGuardWords(t, c.sql)
		var rows []fileRow
		if err := json.Unmarshal([]byte(c.args[2].(string)), &rows); err != nil || len(rows) != size {
			t.Fatalf("chunk %d: %d rows, %v", i, len(rows), err)
		}
		for _, r := range rows {
			if r.Pos != next {
				t.Fatalf("pos %d, want %d", r.Pos, next)
			}
			next++
		}
	}
}

// TestFilesSyncSkipsEmptySet checks a set without shown files makes no call.
func TestFilesSyncSkipsEmptySet(t *testing.T) {
	h := newFakeHost(t)
	if err := syncFiles(1, map[string][]mediaItem{"s": {{ID: "a", Filename: "a.pdf", MimeType: "application/pdf"}}}); err != nil {
		t.Fatal(err)
	}
	h.noCalls()
}
