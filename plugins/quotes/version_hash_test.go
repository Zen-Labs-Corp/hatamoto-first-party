package main

import (
	"reflect"
	"testing"
)

func hashFixture() frozenVersion {
	return frozenVersion{
		Ref: "Q-1001", Version: 1, Currency: "GBP",
		Lines: []frozenLine{
			{Description: "Blueprint", QtyH: 100, Unit: "", UnitPriceMinor: 680000},
			{Description: "Extra", QtyH: 150, Unit: "h", UnitPriceMinor: 34000, Optional: true, Ticked: true},
		},
		TaxRateBP: 2000, DepositRule: "percent", DepositPercent: 20, ValidUntil: "2027-01-07",
		Terms: "Pay in 14 days", Notice: "No refunds",
		SubtotalMinor: 731000, TaxMinor: 146200, TotalMinor: 877200, DepositMinor: 175440,
	}
}

func TestVersionHashGolden(t *testing.T) {
	const want = "9c81c65cfa01b9a6ec58e62b6a84edba0ed362314c19c955a87e5b3b20b9c746"
	if got := versionHash(hashFixture()); got != want {
		t.Errorf("hash = %s, want %s", got, want)
	}
}

// Changing any single field changes the hash.
func TestVersionHashSensitive(t *testing.T) {
	base := versionHash(hashFixture())
	n := reflect.TypeOf(frozenVersion{}).NumField()
	for i := 0; i < n; i++ {
		v := hashFixture()
		f := reflect.ValueOf(&v).Elem().Field(i)
		switch f.Kind() {
		case reflect.String:
			f.SetString(f.String() + "x")
		case reflect.Int, reflect.Int64:
			f.SetInt(f.Int() + 1)
		case reflect.Bool:
			f.SetBool(!f.Bool())
		case reflect.Slice:
			v.Lines[0].Description += "x"
		}
		if versionHash(v) == base {
			t.Errorf("field %s does not change the hash", reflect.TypeOf(v).Field(i).Name)
		}
	}
	for _, mut := range []func(*frozenLine){
		func(l *frozenLine) { l.QtyH++ }, func(l *frozenLine) { l.Unit = "x" }, func(l *frozenLine) { l.UnitPriceMinor++ },
		func(l *frozenLine) { l.Optional = !l.Optional }, func(l *frozenLine) { l.Ticked = !l.Ticked },
	} {
		v := hashFixture()
		mut(&v.Lines[1])
		if versionHash(v) == base {
			t.Error("a line field does not change the hash")
		}
	}
}

func TestVersionHashNilLines(t *testing.T) {
	a, b := hashFixture(), hashFixture()
	a.Lines, b.Lines = nil, []frozenLine{}
	if versionHash(a) != versionHash(b) {
		t.Error("nil and empty lines differ")
	}
}
