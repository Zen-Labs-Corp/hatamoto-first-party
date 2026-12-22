package main

import (
	"testing"
	"time"
)

func goodSchedule() scheduleBody {
	return scheduleBody{
		Entry: "e1", StartsOn: "2027-03-01", EndsOn: "2027-12-31", Weekdays: []int{6, 2, 2},
		Times:    []schedTime{{At: "18:00"}, {At: "10:00", Weekdays: []int{6}}},
		Duration: 90, Capacity: 12, TimeZone: "Europe/Lisbon",
	}
}

func TestValidScheduleDefaults(t *testing.T) {
	b := goodSchedule()
	if msg := validSchedule(&b); msg != "" {
		t.Fatal(msg)
	}
	if b.MinParty != 1 || b.DecideHours != nil || len(b.Weekdays) != 2 || b.Weekdays[0] != 2 {
		t.Errorf("defaults %+v", b)
	}
	three := 3
	b = goodSchedule()
	b.MinGuests = &three
	if msg := validSchedule(&b); msg != "" || b.DecideHours == nil || *b.DecideHours != 24 {
		t.Errorf("decision time defaults to 24 hours: %q %v", msg, b.DecideHours)
	}
}

func TestValidScheduleRefusals(t *testing.T) {
	n := func(v int) *int { return &v }
	for name, mut := range map[string]func(*scheduleBody){
		"bad entry":       func(b *scheduleBody) { b.Entry = "a b" },
		"no start":        func(b *scheduleBody) { b.StartsOn = "" },
		"bad start":       func(b *scheduleBody) { b.StartsOn = "2027-13-01" },
		"bad end":         func(b *scheduleBody) { b.EndsOn = "soon" },
		"end before":      func(b *scheduleBody) { b.EndsOn = "2027-02-28" },
		"no weekdays":     func(b *scheduleBody) { b.Weekdays = nil },
		"weekday 0":       func(b *scheduleBody) { b.Weekdays = []int{0} },
		"weekday 8":       func(b *scheduleBody) { b.Weekdays = []int{8} },
		"no times":        func(b *scheduleBody) { b.Times = nil },
		"49 times":        func(b *scheduleBody) { b.Times = make([]schedTime, 49) },
		"24:00":           func(b *scheduleBody) { b.Times[0].At = "24:00" },
		"1800":            func(b *scheduleBody) { b.Times[0].At = "1800" },
		"time twice":      func(b *scheduleBody) { b.Times[1].At = "18:00" },
		"time weekday 9":  func(b *scheduleBody) { b.Times[1].Weekdays = []int{9} },
		"time weekdays 0": func(b *scheduleBody) { b.Times[1].Weekdays = []int{} },
		"length 0":        func(b *scheduleBody) { b.Duration = 0 },
		"length 1441":     func(b *scheduleBody) { b.Duration = 1441 },
		"size 0":          func(b *scheduleBody) { b.Capacity = 0 },
		"size big":        func(b *scheduleBody) { b.Capacity = 100001 },
		"closed bad":      func(b *scheduleBody) { b.Closed = []string{"x"} },
		"closed many":     func(b *scheduleBody) { b.Closed = make([]string, 367) },
		"no zone":         func(b *scheduleBody) { b.TimeZone = "" },
		"zone Local":      func(b *scheduleBody) { b.TimeZone = "Local" },
		"zone unknown":    func(b *scheduleBody) { b.TimeZone = "Mars/Base" },
		"zone long":       func(b *scheduleBody) { b.TimeZone = string(make([]byte, 65)) },
		"notice neg":      func(b *scheduleBody) { b.Notice = -1 },
		"notice big":      func(b *scheduleBody) { b.Notice = 721 },
		"min party neg":   func(b *scheduleBody) { b.MinParty = -1 },
		"max party 0":     func(b *scheduleBody) { b.MaxParty = n(0) },
		"max party 101":   func(b *scheduleBody) { b.MaxParty = n(101) },
		"max below min":   func(b *scheduleBody) { b.MinParty = 3; b.MaxParty = n(2) },
		"min guests 0":    func(b *scheduleBody) { b.MinGuests = n(0) },
		"min over size":   func(b *scheduleBody) { b.MinGuests = n(13) },
		"decide neg":      func(b *scheduleBody) { b.DecideHours = n(-1) },
		"decide big":      func(b *scheduleBody) { b.DecideHours = n(721) },
		"negative id":     func(b *scheduleBody) { b.ID = -1 },
	} {
		b := goodSchedule()
		mut(&b)
		if validSchedule(&b) == "" {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestFitsSchedule(t *testing.T) {
	lisbon, _ := time.LoadLocation("Europe/Lisbon")
	b := goodSchedule()
	b.Closed = []string{"2027-06-05"}
	at := func(s string) time.Time {
		v, err := time.ParseInLocation("2006-01-02 15:04", s, lisbon)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for name, c := range map[string]struct {
		when string
		want bool
	}{
		"Saturday evening":           {"2027-04-10 18:00", true},
		"Saturday also 10:00":        {"2027-04-10 10:00", true},
		"Tuesday has no 10:00":       {"2027-04-13 10:00", false},
		"Tuesday evening":            {"2027-04-13 18:00", true},
		"Wednesday":                  {"2027-04-14 18:00", false},
		"another time of day":        {"2027-04-10 18:30", false},
		"closed day":                 {"2027-06-05 18:00", false},
		"before the season":          {"2027-02-27 18:00", false},
		"after the season":           {"2028-01-04 18:00", false},
		"last day":                   {"2027-12-31 18:00", false}, // a Friday
		"clock change day":           {"2027-03-28 18:00", false}, // a Sunday
		"clock change day, Saturday": {"2027-03-27 18:00", true},
	} {
		if got := fitsSchedule(b, lisbon, at(c.when)); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	b.Weekdays = []int{7}
	if !fitsSchedule(b, lisbon, at("2027-03-28 18:00")) {
		t.Error("18:00 local still fits on the day the clocks change")
	}
}

func TestTimeLabel(t *testing.T) {
	lisbon, _ := time.LoadLocation("Europe/Lisbon")
	utc := time.Date(2027, 4, 8, 17, 0, 0, 0, time.UTC)
	if got := timeLabel(utc, lisbon); got != "Thu 8 Apr 2027, 18:00" {
		t.Error(got)
	}
}
