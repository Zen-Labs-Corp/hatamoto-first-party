package main

import (
	"reflect"
	"testing"
	"time"
)

var lisbon = func() *time.Location { l, _ := time.LoadLocation("Europe/Lisbon"); return l }()

// testDay is a Friday in winter with a dinner service from 19:00 to 21:00.
func testDay() dayView {
	svc := service{ID: 1, Name: "Dinner", First: "19:00", Last: "21:00", Turn: [4]int{90, 90, 120, 150}, Mode: "tables"}
	return dayView{
		Day:      civilDate{2027, 1, 15},
		Services: []service{svc},
		Walkin:   map[int64]int{1: 0},
		Areas:    []availArea{{1, "Inside", "inside"}, {2, "Terrace", "terrace"}},
		Tables: []availTable{
			{ID: 1, Label: "T1", AreaID: 1, MinSeats: 1, MaxSeats: 2},
			{ID: 2, Label: "T2", AreaID: 1, MinSeats: 2, MaxSeats: 4},
			{ID: 3, Label: "T3", AreaID: 2, MinSeats: 1, MaxSeats: 2},
			{ID: 4, Label: "T4", AreaID: 2, MinSeats: 2, MaxSeats: 6},
		},
		Claimed: map[cellKey]bool{},
		Counts:  map[cellKey]countVal{},
	}
}

func engSettings() engineSettings {
	return engineSettings{Loc: lisbon, WindowDays: 60, CutoffMin: 120, PartyMax: 8, HoldMin: 10}
}

func at(h, m int) time.Time { return time.Date(2027, 1, 15, h, m, 0, 0, lisbon) }

func claim(v dayView, table int64, from time.Time, dwell time.Duration) {
	for _, c := range cells(from, dwell) {
		v.Claimed[cellKey{table, c.Unix()}] = true
	}
}

func TestCandidatesSmallestTableFirst(t *testing.T) {
	v := testDay()
	svc := v.Services[0]
	if got := v.candidates(svc, at(19, 0), 2, ""); !reflect.DeepEqual(got, [][]int64{{1}, {3}, {2}, {4}}) {
		t.Errorf("party 2 = %v, want T1 T3 (2 seats) before T2 (4) before T4 (6)", got)
	}
	if got := v.candidates(svc, at(19, 0), 3, ""); !reflect.DeepEqual(got, [][]int64{{2}, {4}}) {
		t.Errorf("party 3 = %v", got)
	}
	claim(v, 1, at(19, 0), 90*time.Minute)
	if got := v.candidates(svc, at(19, 0), 2, ""); got[0][0] != 3 {
		t.Errorf("T1 is claimed, first = %v", got)
	}
	// A claim that overlaps the dwell by one cell still takes the table.
	v = testDay()
	claim(v, 1, at(20, 15), 15*time.Minute)
	for _, c := range v.candidates(svc, at(19, 0), 2, "") {
		if len(c) == 1 && c[0] == 1 {
			t.Error("T1 offered over a claimed cell inside the dwell")
		}
	}
	if got := v.candidates(svc, at(20, 30), 2, ""); got[0][0] != 1 {
		t.Errorf("a seating after the claim should have T1: %v", got)
	}
}

func TestCandidatesComboAfterTables(t *testing.T) {
	v := testDay()
	v.Combos = []availCombo{
		{ID: 9, MinSeats: 5, MaxSeats: 8, TableIDs: []int64{2, 4}},
		{ID: 8, MinSeats: 5, MaxSeats: 6, TableIDs: []int64{2, 3, 1}},
		{ID: 7, MinSeats: 3, MaxSeats: 4, TableIDs: []int64{1, 3}},
	}
	svc := v.Services[0]
	if got := v.candidates(svc, at(19, 0), 6, ""); !reflect.DeepEqual(got, [][]int64{{4}, {2, 3, 1}, {2, 4}}) {
		t.Errorf("party 6 = %v: the single table first, then combos by seats", got)
	}
	// The single table is taken: the combos remain, and a combo with a taken member drops out.
	claim(v, 4, at(19, 0), 2*time.Hour)
	if got := v.candidates(svc, at(19, 0), 6, ""); !reflect.DeepEqual(got, [][]int64{{2, 3, 1}}) {
		t.Errorf("party 6 with T4 taken = %v", got)
	}
	if got := v.candidates(svc, at(19, 0), 4, ""); !reflect.DeepEqual(got, [][]int64{{2}, {1, 3}}) {
		t.Errorf("party 4 = %v", got)
	}
	// An offline table is not in v.Tables, so a combo with it is never offered.
	v.Tables = v.Tables[:2]
	if got := v.candidates(svc, at(19, 0), 6, ""); len(got) != 0 {
		t.Errorf("combo over an offline table offered: %v", got)
	}
}

func TestAreaFilter(t *testing.T) {
	v := testDay()
	svc := v.Services[0]
	if got := v.candidates(svc, at(19, 0), 2, "terrace"); !reflect.DeepEqual(got, [][]int64{{3}, {4}}) {
		t.Errorf("terrace = %v", got)
	}
	if got := v.candidates(svc, at(19, 0), 2, "inside"); !reflect.DeepEqual(got, [][]int64{{1}, {2}}) {
		t.Errorf("inside = %v", got)
	}
	if got := v.candidates(svc, at(19, 0), 2, "nowhere"); len(got) != 0 {
		t.Errorf("unknown area = %v", got)
	}
	// A combo that spans two areas is not "inside".
	v.Combos = []availCombo{{ID: 1, MinSeats: 3, MaxSeats: 4, TableIDs: []int64{1, 3}}}
	if got := v.candidates(svc, at(19, 0), 3, "inside"); !reflect.DeepEqual(got, [][]int64{{2}}) {
		t.Errorf("cross-area combo inside = %v", got)
	}
}

func TestCoversModeNoTables(t *testing.T) {
	v := testDay()
	v.Tables, v.Areas = nil, nil
	capacity := 6
	svc := service{ID: 1, Name: "Lunch", First: "12:00", Last: "13:00", Turn: [4]int{60, 60, 60, 60}, Mode: "covers", CoversCap: &capacity}
	v.Services = []service{svc}
	if got := v.candidates(svc, at(12, 0), 2, ""); len(got) != 1 || len(got[0]) != 0 {
		t.Errorf("covers mode candidates = %v, want one empty set", got)
	}
	s := engSettings()
	setNow(t, at(8, 0))
	if got := listTimes(v, 4, "", s); len(got) != 1 || len(got[0].Times) != 5 {
		t.Fatalf("empty restaurant: %v", got)
	}
	// 4 covers already present from 12:00 for an hour: a party of 4 does not fit 12:00..12:45.
	for _, c := range cells(at(12, 0), time.Hour) {
		v.Counts[cellKey{1, c.Unix()}] = countVal{Covers: 4, Arrivals: 4}
	}
	got := listTimes(v, 4, "", s)
	if len(got) != 1 {
		t.Fatalf("times = %v", got)
	}
	for _, tm := range got[0].Times {
		if tm.Hour() == 12 {
			t.Errorf("%v offered over a full cell", tm)
		}
	}
	// A party of 2 still fits (4 + 2 <= 6).
	if got := listTimes(v, 2, "", s); len(got[0].Times) != 5 {
		t.Errorf("party 2 times = %d, want 5", len(got[0].Times))
	}
}

func TestPacingLimitsArrivals(t *testing.T) {
	v := testDay()
	v.Services[0].Pace = 4
	svc := v.Services[0]
	v.Counts[cellKey{1, cells(at(19, 0), time.Minute)[0].Unix()}] = countVal{Covers: 2, Arrivals: 2}
	if !v.countsAllow(svc, at(19, 0), 2) {
		t.Error("2 + 2 arrivals at a pace of 4 should fit")
	}
	if v.countsAllow(svc, at(19, 0), 3) {
		t.Error("2 + 3 arrivals at a pace of 4 should not fit")
	}
	// Only the arrival cell counts for pacing: covers already seated in a later cell do not.
	v.Counts = map[cellKey]countVal{{1, cells(at(19, 15), time.Minute)[0].Unix()}: {Covers: 4, Arrivals: 4}}
	if !v.countsAllow(svc, at(19, 0), 4) {
		t.Error("arrivals of the next cell blocked this one")
	}
	if v.countsAllow(svc, at(19, 15), 1) {
		t.Error("a full arrival cell accepted another cover")
	}
	v.Services[0].Pace = 0
	if !v.countsAllow(v.Services[0], at(19, 15), 40) {
		t.Error("pacing off still limited arrivals")
	}
}

func TestWalkinShareReducesCap(t *testing.T) {
	v := testDay() // online seats: 2 + 4 + 2 + 6 = 14
	svc := v.Services[0]
	if got := v.coverCap(svc); got != noLimit {
		t.Errorf("tables mode, no share: cap = %d", got)
	}
	v.Walkin[1] = 50
	if got := v.coverCap(svc); got != 7 {
		t.Errorf("tables mode, 50%%: cap = %d, want 7", got)
	}
	if !v.countsAllow(svc, at(19, 0), 6) || v.countsAllow(svc, at(19, 0), 8) {
		t.Error("a party of 8 should not fit a cap of 7, a party of 6 should")
	}
	capacity := 40
	cv := service{ID: 2, Mode: "covers", CoversCap: &capacity}
	v.Walkin[2] = 25
	if got := v.coverCap(cv); got != 30 {
		t.Errorf("covers mode, 25%%: cap = %d, want 30", got)
	}
	v.Walkin[2] = 0
	if got := v.coverCap(cv); got != 40 {
		t.Errorf("covers mode, no share: cap = %d", got)
	}
	// The share applies only to the cap that exists; the floor rounds down.
	capacity = 7
	v.Walkin[2] = 10
	if got := v.coverCap(cv); got != 6 {
		t.Errorf("7 covers at 10%% = %d, want 6", got)
	}
}

// TestSelfBookingLeftOutOfCounts: a change leaves the booking's own covers out.
func TestSelfBookingLeftOutOfCounts(t *testing.T) {
	cs := cells(at(19, 0), 90*time.Minute)
	var doc availabilityDoc
	for i, c := range cs {
		arr := 0
		if i == 0 {
			arr = 4
		}
		doc.Counts = append(doc.Counts, struct {
			ServiceID int64 `json:"service_id"`
			Slot      int64 `json:"slot"`
			Covers    int   `json:"covers"`
			Arrivals  int   `json:"arrivals"`
		}{1, c.Unix(), 4, arr})
	}
	doc.Self = &struct {
		ServiceID int64   `json:"service_id"`
		Party     int     `json:"party"`
		Slots     []int64 `json:"slots"`
	}{1, 4, []int64{cs[0].Unix(), cs[1].Unix(), cs[2].Unix(), cs[3].Unix(), cs[4].Unix(), cs[5].Unix()}}
	v := buildDayView(civilDate{2027, 1, 15}, doc)
	for _, c := range cs {
		if n := v.Counts[cellKey{1, c.Unix()}]; n.Covers != 0 || n.Arrivals != 0 {
			t.Errorf("cell %v still counts %v", c, n)
		}
	}
}
