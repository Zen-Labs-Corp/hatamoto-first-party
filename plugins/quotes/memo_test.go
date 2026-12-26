package main

import (
	"errors"
	"testing"
	"time"
)

// memoClock moves the clock for one test.
func memoClock(t *testing.T) *time.Time {
	t.Helper()
	orig := now
	t.Cleanup(func() { now = orig })
	cur := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	now = func() time.Time { return cur }
	return &cur
}

func TestMemoFreshHitMakesNoSecondLoad(t *testing.T) {
	memoClock(t)
	var e memoEntry[int]
	n := 0
	load := func() (int, error) { n++; return n, nil }
	a, _ := e.get(load)
	b, _ := e.get(load)
	if a != 1 || b != 1 || n != 1 {
		t.Fatalf("a=%d b=%d loads=%d, want one load", a, b, n)
	}
}

func TestMemoReloadsAfterFresh(t *testing.T) {
	clock := memoClock(t)
	var e memoEntry[int]
	n := 0
	load := func() (int, error) { n++; return n, nil }
	e.get(load)
	*clock = clock.Add(memoFresh)
	v, _ := e.get(load)
	if v != 2 || n != 2 {
		t.Fatalf("v=%d loads=%d, want a second load", v, n)
	}
}

func TestMemoErrorServesStaleCopyThenFails(t *testing.T) {
	clock := memoClock(t)
	var e memoEntry[int]
	e.get(func() (int, error) { return 7, nil })
	down := func() (int, error) { return 0, errors.New("down") }
	*clock = clock.Add(memoStale - time.Second)
	if v, err := e.get(down); err != nil || v != 7 {
		t.Fatalf("inside memoStale: v=%d err=%v, want the stale copy", v, err)
	}
	*clock = clock.Add(2 * time.Second)
	if _, err := e.get(down); err == nil {
		t.Fatal("past memoStale: want the error")
	}
}

func TestMemoErrorWithoutCopyAndNoCachedError(t *testing.T) {
	memoClock(t)
	var e memoEntry[int]
	if _, err := e.get(func() (int, error) { return 0, errors.New("down") }); err == nil {
		t.Fatal("want the error")
	}
	if v, err := e.get(func() (int, error) { return 3, nil }); err != nil || v != 3 {
		t.Fatalf("after an error: v=%d err=%v, want a fresh load", v, err)
	}
}

func TestMemoRangeCapAndGroups(t *testing.T) {
	memoClock(t)
	h := newFakeHost(t)
	h.answer = func(c call) (string, error) {
		if c.sql == publicDatesSQL {
			return "[]", nil
		}
		return `{"seasons":[],"prices":[],"specials":[]}`, nil
	}
	s := settings{}
	s.Dates.DayGroups = []dayGroup{{Label: "A", Key: "a"}}
	for i := 0; i < memoMaxRanges; i++ {
		d := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i).Format(dateLayout)
		if _, _, err := publicRange(s, d, d); err != nil {
			t.Fatal(err)
		}
	}
	if len(memoRanges) != memoMaxRanges {
		t.Fatalf("len=%d, want %d", len(memoRanges), memoMaxRanges)
	}
	s.Dates.DayGroups = []dayGroup{{Label: "B", Key: "b"}}
	_, b, _ := publicRange(s, "2027-01-01", "2027-01-01")
	if len(b.Groups) != 1 || b.Groups[0].Key != "b" {
		t.Fatalf("groups %+v, want the current settings groups", b.Groups)
	}
	publicRange(s, "2030-01-01", "2030-01-01")
	if len(memoRanges) != 1 {
		t.Fatalf("len=%d after the cap, want the map cleared to 1", len(memoRanges))
	}
}
