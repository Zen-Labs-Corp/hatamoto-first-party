package main

import "testing"

func TestNormAddress(t *testing.T) {
	for _, c := range []struct {
		in   []string
		want string
	}{
		{[]string{"1 High Street", "Oxford", "OX1 4AA"}, "1 high street, oxford, ox1 4aa"},
		{[]string{"  1   HIGH\tStreet ", "", " oxford "}, "1 high street, oxford"},
		{[]string{"1 High Street,, Oxford ;", "OX1  4AA"}, "1 high street, oxford, ox1 4aa"},
		{[]string{"", "  ", ",;"}, ""},
		{[]string{"Zürich Straße 5", "Köln"}, "zürich straße 5, köln"},
	} {
		if got := normAddress(c.in...); got != c.want {
			t.Errorf("normAddress(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestAddressHash(t *testing.T) {
	if addressHash("") != "" {
		t.Error("empty address must hash to empty")
	}
	a := addressHash("1 high street, oxford")
	if len(a) != 64 || a != addressHash("1 high street, oxford") || a == addressHash("2 high street, oxford") {
		t.Errorf("hash = %q", a)
	}
}

func TestEntryAddress(t *testing.T) {
	s := defaultSettings()
	attrs := map[string]any{"address_line": "1 High St", "town": "Oxford", "postcode": "OX1 4AA"}
	if got := entryAddress(attrs, s); got != "1 high st, oxford, ox1 4aa" {
		t.Errorf("address = %q", got)
	}
	s.Attr["town_attr"] = "city"
	if got := entryAddress(attrs, s); got != "1 high st, ox1 4aa" {
		t.Errorf("address with renamed town = %q", got)
	}
	if got := entryAddress(nil, s); got != "" {
		t.Errorf("address of no attrs = %q", got)
	}
}
