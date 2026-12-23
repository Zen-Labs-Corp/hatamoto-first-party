package slots

import (
	"testing"
	"time"
)

var utc = time.UTC

func at(h, m int) time.Time { return time.Date(2027, 1, 4, h, m, 0, 0, utc) }

func hhmm(t time.Time) string { return t.Format("15:04") }

// salon has Priya (1) and Mia (2) on 09:00-17:00, now long before the day.
func salon(services ...Service) Input {
	h := everyDay(span(9*60, 17*60))
	return Input{
		Loc: utc, Now: time.Date(2027, 1, 1, 0, 0, 0, 0, utc), StepMin: 15, HorizonDays: 90,
		People:   []Person{{ID: 1, Hours: h}, {ID: 2, Hours: h}},
		Services: services,
		Busy:     map[Owner]map[int64]bool{},
	}
}

var (
	colour = Service{ID: "colour", Name: "Root colour", Minutes: 90, BufferMin: 15, PriceCents: 9000}
	cut    = Service{ID: "cut", Name: "Cut", Minutes: 60, PriceCents: 5000}
	day    = time.Date(2027, 1, 4, 0, 0, 0, 0, utc)
)

func starting(slots []Slot) map[string]Slot {
	m := map[string]Slot{}
	for _, s := range slots {
		m[hhmm(s.Start)] = s
	}
	return m
}

func TestVisitBackToBack(t *testing.T) {
	in := salon(colour, cut)
	got := At(in, at(9, 0))
	if len(got) != 2 {
		t.Fatalf("At = %d slots, want 2 (both people)", len(got))
	}
	s := got[0]
	if len(s.Items) != 2 || hhmm(s.Items[0].End) != "10:30" || hhmm(s.Items[1].Start) != "10:45" ||
		hhmm(s.Items[1].End) != "11:45" {
		t.Errorf("items = %+v", s.Items)
	}
	if s.TotalCents != 14000 {
		t.Errorf("total = %d", s.TotalCents)
	}
	// 105 minutes after the colour starts, the cut starts: inside the span.
	if d := s.Items[1].Start.Sub(s.Start); d != 105*time.Minute {
		t.Errorf("cut starts %v after the visit", d)
	}
	// The last start that ends inside the span is 17:00 - 165 min = 14:15.
	last := Day(in, day)
	if hhmm(last[len(last)-1].Start) != "14:15" {
		t.Errorf("last start = %s, want 14:15", hhmm(last[len(last)-1].Start))
	}
}

func TestVisitBufferBlocksNext(t *testing.T) {
	in := salon(Service{ID: "colour", Name: "Colour", Minutes: 60, BufferMin: 15})
	in.StaffID = 1
	// Busy right after the end (10:00), inside the buffer.
	busyRange(in, Owner{KindStaff, 1}, at(10, 0), at(10, 5))
	if _, ok := starting(Day(in, day))["09:00"]; ok {
		t.Error("09:00 offered although the buffer cell at 10:00 is busy")
	}
	if _, ok := starting(Day(in, day))["08:45"]; ok {
		t.Error("before the hours")
	}
	// A busy cell after the buffer does not matter.
	in2 := salon(Service{ID: "colour", Name: "Colour", Minutes: 60, BufferMin: 15})
	in2.StaffID = 1
	busyRange(in2, Owner{KindStaff, 1}, at(10, 15), at(10, 20))
	if _, ok := starting(Day(in2, day))["09:00"]; !ok {
		t.Error("09:00 dropped by a cell after the buffer")
	}
}

func TestVisitSharedRoom(t *testing.T) {
	basin := Service{ID: "wash", Name: "Wash", Minutes: 30, Resources: []int64{10}}
	in := salon(basin)
	// Priya is busy in the room at 10:00.
	busyRange(in, Owner{KindResource, 10}, at(10, 0), at(10, 30))
	if got := At(in, at(10, 0)); len(got) != 0 {
		t.Errorf("10:00 offered with the only room busy: %+v", got)
	}
	in.StaffID = 2
	if got := At(in, at(10, 0)); len(got) != 0 {
		t.Error("Mia is offered 10:00 although the room is busy")
	}
	// A service without a room is offered.
	in.Services = []Service{cut}
	if got := At(in, at(10, 0)); len(got) != 1 || got[0].Items[0].ResourceID != 0 {
		t.Errorf("room-free service at 10:00: %+v", got)
	}
}

func TestVisitTwoRooms(t *testing.T) {
	basin := Service{ID: "wash", Name: "Wash", Minutes: 30, Resources: []int64{10, 11}}
	in := salon(basin)
	got := At(in, at(10, 0))
	if len(got) == 0 || got[0].Items[0].ResourceID != 10 {
		t.Fatalf("first room expected: %+v", got)
	}
	busyRange(in, Owner{KindResource, 10}, at(10, 0), at(10, 30))
	got = At(in, at(10, 0))
	if len(got) == 0 || got[0].Items[0].ResourceID != 11 {
		t.Fatalf("second room expected: %+v", got)
	}
	r := got[0].Owners()
	if len(r) != 2 || r[1].Owner != (Owner{KindResource, 11}) || !r[1].Start.Equal(at(10, 0)) || !r[1].End.Equal(at(10, 30)) {
		t.Errorf("owners = %+v", r)
	}
	busyRange(in, Owner{KindResource, 11}, at(10, 15), at(10, 20))
	if got := At(in, at(10, 0)); len(got) != 0 {
		t.Errorf("both rooms busy but offered: %+v", got)
	}
}

func TestVisitAnyoneOrder(t *testing.T) {
	in := salon(cut)
	if got := starting(Day(in, day))["10:00"]; got.StaffID != 1 {
		t.Errorf("both free: person %d, want Priya (1)", got.StaffID)
	}
	busyRange(in, Owner{KindStaff, 1}, at(10, 0), at(11, 0))
	if got := starting(Day(in, day))["10:00"]; got.StaffID != 2 {
		t.Errorf("Priya busy: person %d, want Mia (2)", got.StaffID)
	}
	if n := len(Day(in, day)); n == 0 {
		t.Error("no slots")
	}
	// A named person gets only theirs.
	in.StaffID = 1
	if _, ok := starting(Day(in, day))["10:00"]; ok {
		t.Error("Priya named but busy at 10:00")
	}
	// Anyone: one slot per start.
	in.StaffID = 0
	seen := map[int64]bool{}
	for _, s := range Day(in, day) {
		if seen[s.Start.Unix()] {
			t.Fatalf("%s twice", hhmm(s.Start))
		}
		seen[s.Start.Unix()] = true
	}
}

func TestVisitStaffList(t *testing.T) {
	onlyMia := cut
	onlyMia.Staff = []int64{2}
	in := salon(onlyMia)
	for _, s := range Day(in, day) {
		if s.StaffID != 2 {
			t.Fatalf("person %d offered for a Mia-only service", s.StaffID)
		}
	}
	in.StaffID = 1
	if got := Day(in, day); len(got) != 0 {
		t.Errorf("Priya named for a Mia-only service: %d slots", len(got))
	}
}

func TestVisitOverride(t *testing.T) {
	c := cut
	c.Overrides = map[int64]Override{1: {Minutes: 75, PriceCents: 6500, Has: true}}
	in := salon(c)
	in.StaffID = 1
	s := At(in, at(9, 0))[0]
	if s.Items[0].Minutes != 75 || hhmm(s.Items[0].End) != "10:15" || s.TotalCents != 6500 {
		t.Errorf("override item = %+v total %d", s.Items[0], s.TotalCents)
	}
	in.StaffID = 2
	s = At(in, at(9, 0))[0]
	if s.Items[0].Minutes != 60 || s.TotalCents != 5000 {
		t.Errorf("Mia item = %+v total %d", s.Items[0], s.TotalCents)
	}
	// A duration-only override keeps the service price.
	c.Overrides = map[int64]Override{1: {Minutes: 45}}
	in = salon(c)
	in.StaffID = 1
	if s := At(in, at(9, 0))[0]; s.Items[0].Minutes != 45 || s.TotalCents != 5000 {
		t.Errorf("duration-only override: %+v", s)
	}
}

func TestVisitMax4(t *testing.T) {
	short := Service{ID: "s", Name: "S", Minutes: 15}
	in := salon(short, short, short, short)
	if len(Day(in, day)) == 0 {
		t.Error("4 services must be offered")
	}
	in = salon(short, short, short, short, short)
	if got := Day(in, day); len(got) != 0 {
		t.Errorf("5 services: %d slots", len(got))
	}
	if got := At(in, at(9, 0)); len(got) != 0 {
		t.Errorf("5 services at: %d slots", len(got))
	}
	if got := Day(salon(), day); len(got) != 0 {
		t.Error("no services must give no slots")
	}
}

func TestVisitNoBusyCell(t *testing.T) {
	in := salon(colour, cut)
	busyRange(in, Owner{KindStaff, 1}, at(10, 45), at(10, 50)) // inside the cut's first cell
	busyRange(in, Owner{KindStaff, 2}, at(9, 0), at(9, 5))
	for _, s := range Day(in, day) {
		for _, r := range s.Owners() {
			if !free(in, r.Owner, r.Start, r.End) {
				t.Fatalf("slot %s has a busy cell for %+v", hhmm(s.Start), r.Owner)
			}
		}
	}
	if got := At(in, at(9, 0)); len(got) != 0 {
		t.Errorf("09:00: Priya's cut cell and Mia's first cell are busy: %+v", got)
	}
	if got := At(in, at(11, 0)); len(got) != 2 {
		t.Errorf("11:00 should suit both: %+v", got)
	}
	if _, ok := starting(Day(in, day))["10:00"]; ok && starting(Day(in, day))["10:00"].StaffID == 1 {
		t.Error("Priya offered a visit whose cut starts on her busy cell")
	}
}

func TestVisitBreak(t *testing.T) {
	in := salon(cut)
	h := map[int][]Span{}
	for d := 1; d <= 7; d++ {
		h[d] = []Span{span(9*60, 12*60), span(13*60, 17*60)}
	}
	in.People = []Person{{ID: 1, Hours: h}}
	got := starting(Day(in, day))
	if _, ok := got["11:15"]; ok {
		t.Error("a cut at 11:15 would run into the break")
	}
	if _, ok := got["11:00"]; !ok {
		t.Error("11:00 ends at the break and is fine")
	}
	if _, ok := got["13:00"]; !ok {
		t.Error("13:00 missing")
	}
}

// visitor is one person on 08:00-17:00 doing a 60 minute visit at the
// customer's address with the given travel.
func visitor(travel int) Input {
	in := salon(Service{ID: "fit", Name: "Fitting", Minutes: 60, TravelMin: travel})
	in.People = []Person{{ID: 1, Hours: everyDay(span(8*60, 17*60))}}
	return in
}

func TestVisitTravelKeepsGaps(t *testing.T) {
	in := visitor(30)
	// A visit 09:00-11:00 with travel 30 holds 08:30-11:30.
	busyRange(in, Owner{KindStaff, 1}, at(8, 30), at(11, 30))
	got := starting(Day(in, day))
	for _, c := range []struct {
		start string
		want  bool
	}{
		{"11:00", false}, // its travel before overlaps the old visit
		{"11:30", false}, // before-travel 11:00-11:30 overlaps the old after-travel
		{"12:00", true},  // 11:30 is the first free cell
	} {
		if _, ok := got[c.start]; ok != c.want {
			t.Errorf("%s offered = %v, want %v", c.start, ok, c.want)
		}
	}
	if am := InWindow(Day(in, day), morning, utc); len(am) != 0 && hhmm(am[len(am)-1].Start) >= "11:00" {
		t.Errorf("morning still offers %s", hhmm(am[len(am)-1].Start))
	}
	pm := InWindow(Day(in, day), afternoon, utc)
	if len(pm) == 0 || hhmm(pm[0].Start) != "12:00" {
		t.Errorf("afternoon first start = %+v", pm)
	}
}

func TestVisitTravelMayLieOutsideHours(t *testing.T) {
	got := starting(Day(visitor(30), day))
	if _, ok := got["08:00"]; !ok {
		t.Error("08:00 should be offered: the travel before it lies outside the hours")
	}
	if _, ok := got["16:00"]; !ok {
		t.Error("16:00 ends at 17:00 and is offered")
	}
	if _, ok := got["16:15"]; ok {
		t.Error("16:15 ends after the working span")
	}
}

func TestVisitTravelZeroIsToday(t *testing.T) {
	with, without := visitor(0), salon(Service{ID: "fit", Name: "Fitting", Minutes: 60})
	without.People = with.People
	busyRange(with, Owner{KindStaff, 1}, at(9, 0), at(11, 0))
	busyRange(without, Owner{KindStaff, 1}, at(9, 0), at(11, 0))
	a, b := Day(with, day), Day(without, day)
	if len(a) != len(b) {
		t.Fatalf("%d slots, want %d", len(a), len(b))
	}
	for i := range a {
		if !a[i].Start.Equal(b[i].Start) {
			t.Errorf("slot %d: %s vs %s", i, hhmm(a[i].Start), hhmm(b[i].Start))
		}
	}
	if _, ok := starting(a)["11:00"]; !ok {
		t.Error("without travel 11:00 is offered")
	}
}

func TestVisitNegativeTravelRefused(t *testing.T) {
	if got := Day(visitor(-5), day); len(got) != 0 {
		t.Errorf("negative travel gave %d slots", len(got))
	}
}

func TestOwnersTravel(t *testing.T) {
	in := visitor(30)
	in.Services[0].Resources = nil
	s, ok := Visit(in, in.People[0], at(10, 0), at(17, 0))
	if !ok {
		t.Fatal("no slot")
	}
	r := s.Owners()
	if len(r) != 1 || hhmm(r[0].Start) != "09:30" || hhmm(r[0].End) != "11:30" {
		t.Errorf("staff range = %+v, want 09:30-11:30", r)
	}
	in.Services[0].Resources = []int64{7}
	s, ok = Visit(in, in.People[0], at(10, 0), at(17, 0))
	if !ok {
		t.Fatal("no slot with room")
	}
	for _, r := range s.Owners() {
		switch r.Owner.Kind {
		case KindStaff:
			if hhmm(r.Start) != "09:30" || hhmm(r.End) != "11:30" {
				t.Errorf("staff range = %+v", r)
			}
		case KindResource:
			if hhmm(r.Start) != "10:00" || hhmm(r.End) != "11:00" {
				t.Errorf("room range = %+v, travel must not widen it", r)
			}
		}
	}
}
