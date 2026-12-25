package main

import (
	"reflect"
	"sort"
	"strings"
	"testing"
)

func intp(n int) *int       { return &n }
func int64p(n int64) *int64 { return &n }

// calTestCal is a one-unit home with plan 1, a 30-night limit and a data
// window around March 2027 (2027-03-10 is a Wednesday).
func calTestCal() guestCal {
	return guestCal{Found: true, Kind: kindHome, Units: 1, Plans: []int64{1}, MaxNights: 30,
		From: "2027-02-20", To: "2027-04-10"}
}

func stateOf(days []calDay) map[string]string {
	m := map[string]string{}
	for _, d := range days {
		m[d.Date] = d.State
	}
	return m
}

func TestGuestCalDays(t *testing.T) {
	const today = "2027-03-01"
	march := func(c guestCal) map[string]string { return stateOf(guestDays(c, today, "2027-03-01", "2027-03-31")) }
	cases := []struct {
		name string
		mod  func(c *guestCal)
		want map[string]string
	}{
		{"turnover keeps the night before and after", func(c *guestCal) {
			c.Turnover = 1
			c.Live = []string{"2027-03-10", "2027-03-11"}
		}, map[string]string{"2027-03-08": "free", "2027-03-09": "noarrive", "2027-03-10": "taken",
			"2027-03-11": "taken", "2027-03-12": "noarrive", "2027-03-13": "free"}},
		{"no turnover: a stay may end where the next starts", func(c *guestCal) {
			c.Live = []string{"2027-03-10"}
		}, map[string]string{"2027-03-09": "free", "2027-03-10": "taken", "2027-03-11": "free"}},
		{"arrival_days mask Saturday only", func(c *guestCal) {
			c.Rules = []restriction{{First: "2027-03-01", Last: "2027-03-31", ArrivalDays: intp(32)}}
		}, map[string]string{"2027-03-12": "noarrive", "2027-03-13": "free", "2027-03-14": "noarrive", "2027-03-20": "free"}},
		{"closed arrival", func(c *guestCal) {
			c.Rules = []restriction{{First: "2027-03-15", Last: "2027-03-16", ClosedArrival: true}}
		}, map[string]string{"2027-03-14": "free", "2027-03-15": "noarrive", "2027-03-16": "noarrive", "2027-03-17": "free"}},
		{"a rule of one plan leaves the day free while another plan sells", func(c *guestCal) {
			c.Plans = []int64{1, 2}
			c.Rules = []restriction{{RatePlanID: int64p(2), First: "2027-03-15", Last: "2027-03-16", ClosedArrival: true}}
		}, map[string]string{"2027-03-15": "free", "2027-03-16": "free"}},
		{"the only plan is the restricted one", func(c *guestCal) {
			c.Plans = []int64{2}
			c.Rules = []restriction{{RatePlanID: int64p(2), First: "2027-03-15", Last: "2027-03-16", ClosedArrival: true}}
		}, map[string]string{"2027-03-14": "free", "2027-03-15": "noarrive"}},
		{"a rule without a plan applies to every plan", func(c *guestCal) {
			c.Plans = []int64{1, 2}
			c.Rules = []restriction{{First: "2027-03-15", Last: "2027-03-16", ClosedArrival: true}}
		}, map[string]string{"2027-03-15": "noarrive"}},
		{"min stay 3 with a 2-night gap", func(c *guestCal) {
			c.Live = []string{"2027-03-12"}
			c.Rules = []restriction{{First: "2027-03-01", Last: "2027-03-31", MinStay: intp(3)}}
		}, map[string]string{"2027-03-08": "free", "2027-03-09": "free", "2027-03-10": "noarrive",
			"2027-03-11": "noarrive", "2027-03-12": "taken", "2027-03-13": "free"}},
		{"closed range and past days", func(c *guestCal) {
			c.Closed = []dateSpan{{First: "2027-03-20", Last: "2027-03-22"}}
		}, map[string]string{"2027-03-01": "free", "2027-03-19": "free", "2027-03-20": "taken", "2027-03-22": "taken", "2027-03-23": "free"}},
		{"unit closed on one of two units leaves the night open", func(c *guestCal) {
			c.Units = 2
			c.UnitShut = []unitSpan{{Unit: 1, First: "2027-03-20", Last: "2027-03-22"}}
		}, map[string]string{"2027-03-21": "free"}},
		{"every unit closed", func(c *guestCal) {
			c.Units = 2
			c.UnitShut = []unitSpan{{Unit: 1, First: "2027-03-20", Last: "2027-03-22"}, {Unit: 2, First: "2027-03-21", Last: "2027-03-25"}}
		}, map[string]string{"2027-03-20": "free", "2027-03-21": "taken", "2027-03-22": "taken", "2027-03-23": "free"}},
		{"no active unit", func(c *guestCal) { c.Units = 0 }, map[string]string{"2027-03-10": "taken"}},
		{"no plan sells", func(c *guestCal) { c.Plans = nil }, map[string]string{"2027-03-10": "noarrive"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := calTestCal()
			tc.mod(&c)
			got := march(c)
			for d, want := range tc.want {
				if got[d] != want {
					t.Errorf("%s: %q, want %q", d, got[d], want)
				}
			}
		})
	}
	t.Run("past days are taken", func(t *testing.T) {
		got := stateOf(guestDays(calTestCal(), "2027-03-05", "2027-03-03", "2027-03-06"))
		want := map[string]string{"2027-03-03": "taken", "2027-03-04": "taken", "2027-03-05": "free", "2027-03-06": "free"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%v", got)
		}
	})
}

func TestGuestCalDepartures(t *testing.T) {
	list := func(m map[string]bool) string {
		var s []string
		for d := range m {
			s = append(s, d)
		}
		sort.Strings(s)
		return strings.Join(s, " ")
	}
	cases := []struct {
		name   string
		mod    func(c *guestCal)
		arrive string
		want   string
	}{
		{"stops at the next taken night", func(c *guestCal) { c.Live = []string{"2027-03-14"} }, "2027-03-10",
			"2027-03-11 2027-03-12 2027-03-13 2027-03-14"},
		{"turnover removes the night before the next stay", func(c *guestCal) {
			c.Turnover = 1
			c.Live = []string{"2027-03-14"}
		}, "2027-03-10", "2027-03-11 2027-03-12 2027-03-13"},
		{"min stay", func(c *guestCal) {
			c.MaxNights = 5
			c.Rules = []restriction{{First: "2027-03-01", Last: "2027-03-31", MinStay: intp(3)}}
		}, "2027-03-10", "2027-03-13 2027-03-14 2027-03-15"},
		{"departure days Saturday only", func(c *guestCal) {
			c.MaxNights = 10
			c.Rules = []restriction{{First: "2027-03-01", Last: "2027-03-31", DepartureDays: intp(32)}}
		}, "2027-03-10", "2027-03-13 2027-03-20"},
		{"closed departure", func(c *guestCal) {
			c.MaxNights = 3
			c.Rules = []restriction{{First: "2027-03-12", Last: "2027-03-12", ClosedDeparture: true}}
		}, "2027-03-10", "2027-03-11 2027-03-13"},
		{"closed arrival", func(c *guestCal) {
			c.Rules = []restriction{{First: "2027-03-10", Last: "2027-03-10", ClosedArrival: true}}
		}, "2027-03-10", ""},
		{"taken arrival", func(c *guestCal) { c.Live = []string{"2027-03-10"} }, "2027-03-10", ""},
		{"plans are united", func(c *guestCal) {
			c.Plans = []int64{1, 2}
			c.MaxNights = 3
			c.Rules = []restriction{{RatePlanID: int64p(1), First: "2027-03-01", Last: "2027-03-31", MinStay: intp(3)}}
		}, "2027-03-10", "2027-03-11 2027-03-12 2027-03-13"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := calTestCal()
			tc.mod(&c)
			if got := list(departures(c, tc.arrive, "2027-03-01")); got != tc.want {
				t.Errorf("%q, want %q", got, tc.want)
			}
		})
	}
	if !arrivable(calTestCal(), "2027-03-01", "2027-03-10") || arrivable(calTestCal(), "2027-03-12", "2027-03-10") {
		t.Error("arrivable disagrees with the day states")
	}
}
