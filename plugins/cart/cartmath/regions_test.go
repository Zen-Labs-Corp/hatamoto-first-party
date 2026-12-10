package cartmath

import (
	"reflect"
	"testing"
)

func TestParseRegions(t *testing.T) {
	raw := `[{"kind":"subdivision","code":"US-CA","mode":"include"},{"kind":"zip","code":"1","mode":"include"},
{"kind":"postcode","code":" ","mode":"exclude"},{"kind":"postcode","code":"BT","mode":"maybe"},{"kind":"postcode","code":"BT","mode":"exclude"}]`
	want := []Region{{"subdivision", "US-CA", "include"}, {"postcode", "BT", "exclude"}}
	if got := ParseRegions([]byte(raw)); !reflect.DeepEqual(got, want) {
		t.Errorf("ParseRegions = %+v, want %+v", got, want)
	}
	if got := ParseRegions([]byte(`nope`)); got != nil {
		t.Errorf("garbage = %+v", got)
	}
	var many []byte = []byte("[")
	for i := 0; i < 60; i++ {
		if i > 0 {
			many = append(many, ',')
		}
		many = append(many, `{"kind":"postcode","code":"A","mode":"include"}`...)
	}
	many = append(many, ']')
	if got := ParseRegions(many); len(got) != MaxRegions {
		t.Errorf("kept %d, want %d", len(got), MaxRegions)
	}
}

func TestRegionOptions(t *testing.T) {
	t.Run("include only", func(t *testing.T) {
		got := RegionOptions("US", []Region{{"subdivision", "US-CA", "include"}, {"subdivision", "NY", "include"}, {"subdivision", "NY", "include"}})
		want := []Option{{"CA", "California"}, {"NY", "New York"}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %+v", got)
		}
	})
	t.Run("exclude only", func(t *testing.T) {
		got := RegionOptions("US", []Region{{"subdivision", "CA", "exclude"}})
		if len(got) != 50 {
			t.Fatalf("len = %d, want 50 (51 minus CA)", len(got))
		}
		for _, o := range got {
			if o.Value == "CA" {
				t.Error("CA offered")
			}
		}
	})
	t.Run("postcodes", func(t *testing.T) {
		got := RegionOptions("GB", []Region{{"postcode", "ls", "include"}, {"postcode", "M 1", "include"}})
		want := []Option{{"LS", "Postcodes starting LS"}, {"M1", "Postcodes starting M1"}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %+v", got)
		}
	})
	t.Run("unknown country", func(t *testing.T) {
		if got := RegionOptions("GB", []Region{{"subdivision", "SCT", "exclude"}}); len(got) != 0 {
			t.Errorf("got %+v", got)
		}
		if got := RegionOptions("GB", []Region{{"postcode", "BT", "exclude"}}); len(got) != 0 {
			t.Errorf("got %+v", got)
		}
	})
	t.Run("include unknown code uses the code", func(t *testing.T) {
		got := RegionOptions("GB", []Region{{"subdivision", "GB-SCT", "include"}})
		if !reflect.DeepEqual(got, []Option{{"SCT", "SCT"}}) {
			t.Errorf("got %+v", got)
		}
	})
}

func TestAddressCheck(t *testing.T) {
	us := []Region{{"subdivision", "US-CA", "include"}, {"subdivision", "NY", "include"}}
	for _, c := range []struct {
		name        string
		rs          []Region
		state, post string
		want        bool
	}{
		{"match", us, "CA", "90001", false},
		{"prefixed code vs bare state", us, "US-CA", "", false},
		{"lower case", us, "ny", "", false},
		{"mismatch", us, "TX", "73301", true},
		{"blank state with subdivision rule", us, "", "90001", true},
		{"excluded postcode", []Region{{"postcode", "BT", "exclude"}}, "", "BT1 1AA", true},
		{"other postcode passes exclude", []Region{{"postcode", "BT", "exclude"}}, "", "LS1 4AP", false},
		{"include postcode lower and spaced", []Region{{"postcode", "LS", "include"}}, "", "ls1 4ap", false},
		{"include postcode miss", []Region{{"postcode", "LS", "include"}}, "", "M1 1AE", true},
		{"blank postcode with postcode rule", []Region{{"postcode", "LS", "include"}}, "", "", true},
		{"no regions", nil, "", "", false},
		{"exclude subdivision hit", []Region{{"subdivision", "CA", "exclude"}}, "CA", "", true},
		{"exclude subdivision miss", []Region{{"subdivision", "CA", "exclude"}}, "NY", "", false},
		{"subdivision rule ignores postcode", us, "CA", "", false},
	} {
		if got := AddressCheck(c.rs, c.state, c.post); got != c.want {
			t.Errorf("%s: AddressCheck = %v, want %v", c.name, got, c.want)
		}
	}
}
