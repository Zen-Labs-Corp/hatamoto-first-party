package main

import (
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// claimHost answers the reviews query with one entry and the claims query with claimed.
func claimHost(t *testing.T, claimed string) *fakeHost {
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "lst_claims") {
			return claimed, nil
		}
		return entryCell(1, itemCell(1, "Fine.", "")), nil
	}
	return h
}

func fillOne(content map[string]any) map[string]any {
	blocks := []sdk.Block{{Type: reviewsSectionType, Content: content}}
	fillReviews(blocks, loadSettings())
	lst, _ := blocks[0].Content["lst"].(map[string]any)
	return lst
}

func claimCalls(h *fakeHost) int {
	n := 0
	for _, c := range h.dbCalls() {
		if strings.Contains(c.sql, "lst_claims") {
			n++
		}
	}
	return n
}

func TestFillReviewsClaimed(t *testing.T) {
	claimHost(t, "true")
	if lst := fillOne(map[string]any{"entry": "e1", "claim": true}); lst["claimed"] != true {
		t.Errorf("lst = %+v", lst)
	}
}

func TestFillReviewsNotClaimed(t *testing.T) {
	claimHost(t, "false")
	lst := fillOne(map[string]any{"entry": "e1", "claim": true})
	if v, ok := lst["claimed"]; !ok || v != false {
		t.Errorf("lst = %+v", lst)
	}
}

func TestFillReviewsClaimPropOnlyTruthy(t *testing.T) {
	for _, prop := range []any{"false", "0", "no", false, ""} {
		h := claimHost(t, "false")
		lst := fillOne(map[string]any{"entry": "e1", "claim": prop})
		if _, ok := lst["claim"]; ok || claimCalls(h) != 0 {
			t.Errorf("claim %#v: lst = %+v", prop, lst)
		}
		if out := renderSection(t, "listing_reviews", map[string]any{"lst": lst, "claim": prop}); strings.Contains(out, "lst-claim") {
			t.Errorf("claim %#v printed claim markup: %s", prop, out)
		}
	}
	for _, prop := range []any{true, "true", "1"} {
		claimHost(t, "false")
		if lst := fillOne(map[string]any{"entry": "e1", "claim": prop}); lst["claim"] != true {
			t.Errorf("claim %#v: lst = %+v", prop, lst)
		}
	}
}

func TestFillReviewsNoClaimProp(t *testing.T) {
	h := claimHost(t, "true")
	lst := fillOne(map[string]any{"entry": "e1"})
	if _, ok := lst["claimed"]; ok || lst["id"] != "e1" {
		t.Errorf("lst = %+v", lst)
	}
	if n := claimCalls(h); n != 0 {
		t.Errorf("%d claims queries without the claim prop", n)
	}
}
