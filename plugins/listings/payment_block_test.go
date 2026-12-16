package main

import (
	"reflect"
	"testing"

	sdk "hatamoto.dev/sdk"
)

// A payment_estimate block is listed in render_page.sections, but the section
// template reads the plugin funcs itself: render.page returns the page as it
// came and makes no host call.
func TestPaymentBlockLeavesPageAlone(t *testing.T) {
	h := newFakeHost(t)
	in := sdk.PageContext{Blocks: []sdk.Block{{ID: "pay", Type: "payment_estimate", Content: map[string]any{"disclosure": "full", "price": 10000}}}}
	out, err := searchPage(in)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(out, in) {
		t.Errorf("page changed: %+v", out)
	}
	if n := len(h.dbCalls()); n != 0 {
		t.Errorf("%d host calls, want 0", n)
	}
}
