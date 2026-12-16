package main

import "testing"

func TestFacetRefsQuotesNullSegment(t *testing.T) {
	for attr, want := range map[string]string{
		"size.null":  `{size,"null"}`,
		"null.value": `{"null",value}`,
		"size.value": `{size,value}`,
		"size.nullx": `{size,nullx}`,
	} {
		var a argList
		facetRefs(&a, attr)
		if len(a.args) != 1 || a.args[0] != want {
			t.Errorf("%s: args = %v, want %s", attr, a.args, want)
		}
	}
}
