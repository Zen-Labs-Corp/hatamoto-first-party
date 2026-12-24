package main

import "testing"

var exportRows = []pickRow{
	{Name: "A.jpg", Set: "ceremony", Note: ""},
	{Name: "B.v2.CR3", Set: "party", Note: "Warmer, please"},
	{Name: "C", Set: "party", Note: `He said "no"`},
}

// TestPicksExportThreeNames is the A5 check on three names.
func TestPicksExportThreeNames(t *testing.T) {
	if got, want := filterText(exportRows), "A OR B.v2 OR C"; got != want {
		t.Errorf("filter = %q, want %q", got, want)
	}
	if got, want := namesText(exportRows), "A.jpg\nB.v2.CR3\nC"; got != want {
		t.Errorf("names = %q, want %q", got, want)
	}
	want := "file,set,note\nA.jpg,ceremony,\nB.v2.CR3,party,\"Warmer, please\"\nC,party,\"He said \"\"no\"\"\"\n"
	if got := picksCSV(exportRows); got != want {
		t.Errorf("csv = %q, want %q", got, want)
	}
}

// TestPicksExportEdges checks base names, duplicates, an empty list and the formula guard.
func TestPicksExportEdges(t *testing.T) {
	for in, want := range map[string]string{"B.v2.CR3": "B.v2", "C": "C", ".x": ".x", "a.": "a", "": ""} {
		if got := baseName(in); got != want {
			t.Errorf("baseName(%q) = %q, want %q", in, got, want)
		}
	}
	dup := []pickRow{{Name: "A.jpg"}, {Name: "A.png"}, {Name: "B.jpg"}}
	if got := filterText(dup); got != "A OR B" {
		t.Errorf("duplicate filter = %q", got)
	}
	if filterText(nil) != "" || namesText(nil) != "" || picksCSV(nil) != "file,set,note\n" {
		t.Error("an empty list is not empty")
	}
	rows := []pickRow{{Name: "=SUM(A1)", Set: "+x", Note: "-1"}, {Name: "ok", Set: "@a", Note: "\tt"}}
	want := "file,set,note\n'=SUM(A1),'+x,'-1\nok,'@a,'\tt\n"
	if got := picksCSV(rows); got != want {
		t.Errorf("guarded csv = %q, want %q", got, want)
	}
}
