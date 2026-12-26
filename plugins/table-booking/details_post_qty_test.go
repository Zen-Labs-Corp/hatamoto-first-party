package main

import (
	"strings"
	"testing"
)

// tourPostHost serves the held experience booking of tourBooking and records
// the details saves and the confirmations.
func tourPostHost(t *testing.T, kind, entries string) (*flowHost, *[]call) {
	h := tourHost(t, tourBooking(kind, ""), entries)
	afterConfirm = func(int64) {}
	t.Cleanup(func() { afterConfirm = func(int64) {} })
	var saves []call
	inner := h.answer
	h.answer = func(c call) (string, error) {
		switch {
		case strings.HasPrefix(c.sql, "WITH u AS (UPDATE tb_bookings SET name"):
			saves = append(saves, c)
			return `{"saved":true}`, nil
		case strings.HasPrefix(c.sql, "SELECT to_jsonb(count(*)) FROM tb_bookings WHERE email"):
			return "0", nil
		}
		return inner(c)
	}
	return h, &saves
}

func TestDetailsPostSavesCounts(t *testing.T) {
	_, saves := tourPostHost(t, "prepaid", tourEntries(tourOptions, tourConfirm))
	res, _ := serve(detailsPost("qty_1", "2", "qty_2", "1", "confirm_exp", "1"))
	if _, q := location(t, res); q.Get("step") != "pay" || len(*saves) != 1 {
		t.Fatalf("step %q, saves %d", q.Get("step"), len(*saves))
	}
	args := (*saves)[0].args
	if args[9] != `[{"label":"Adult","qty":2},{"label":"Child","qty":1}]` || args[6] != true {
		t.Errorf("counts %v ticked %v", args[9], args[6])
	}
}

func TestDetailsPostRefusesBadCounts(t *testing.T) {
	_, saves := tourPostHost(t, "prepaid", tourEntries(tourOptions, tourConfirm))
	for _, kv := range [][]string{
		{"qty_1", "2", "qty_2", "2"},
		{"qty_1", "1", "qty_2", "1"},
		{"qty_1", "4", "qty_2", "-1"},
		{"qty_1", "x", "qty_2", "3"},
		{"qty_1", "3"},
		{},
	} {
		res, _ := serve(detailsPost(append(kv, "confirm_exp", "1")...))
		if _, q := location(t, res); q.Get("step") != "qty" {
			t.Errorf("%v: step %q", kv, q.Get("step"))
		}
	}
	if len(*saves) != 0 {
		t.Errorf("saved %d times", len(*saves))
	}
}

func TestDetailsPostNeedsExperienceTick(t *testing.T) {
	_, saves := tourPostHost(t, "prepaid", tourEntries(tourOptions, tourConfirm))
	res, _ := serve(detailsPost("qty_1", "3", "qty_2", "0"))
	if _, q := location(t, res); q.Get("step") != "tick" || len(*saves) != 0 {
		t.Errorf("paying: step %q saves %d", q.Get("step"), len(*saves))
	}
	h, _ := tourPostHost(t, "none", tourEntries("", tourConfirm))
	res, _ = serve(detailsPost())
	if _, q := location(t, res); q.Get("step") != "tick" || h.confirmed != 0 {
		t.Errorf("free: step %q confirmed %d", q.Get("step"), h.confirmed)
	}
	res, _ = serve(detailsPost("confirm_exp", "1"))
	if path, _ := location(t, res); path != "/reserve/confirmed" || h.confirmed != 1 {
		t.Errorf("free ticked: %s confirmed %d", path, h.confirmed)
	}
}

func TestDetailsPostFailsClosedWithoutExperience(t *testing.T) {
	h, saves := tourPostHost(t, "prepaid", tourEntries(tourOptions, tourConfirm))
	inner := h.answer
	h.answer = func(c call) (string, error) {
		if strings.HasPrefix(c.sql, "SELECT to_jsonb(e) FROM tb_experiences") {
			return "null", nil
		}
		return inner(c)
	}
	res, _ := serve(detailsPost("qty_1", "3", "qty_2", "0", "confirm_exp", "1"))
	if _, q := location(t, res); q.Get("step") != "error" || len(*saves) != 0 {
		t.Errorf("step %q saves %d", q.Get("step"), len(*saves))
	}
}

func TestDetailsPostOrdinaryBookingUnchanged(t *testing.T) {
	h := newFlowHost(t, nil)
	h.booking = heldBooking
	afterConfirm = func(int64) {}
	t.Cleanup(func() { afterConfirm = func(int64) {} })
	res, _ := serve(detailsPost())
	if path, _ := location(t, res); path != "/reserve/confirmed" || h.confirmed != 1 {
		t.Errorf("ordinary: %s confirmed %d", path, h.confirmed)
	}
}
