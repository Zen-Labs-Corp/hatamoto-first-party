package slots

import (
	"sort"
	"time"
)

// maxServices is the most services one visit holds.
const maxServices = 4

// Item is one service of a visit with its person, room and times. End is the
// end of the work; the buffer cells run on to End plus BufferMin.
type Item struct {
	ServiceID  string
	Name       string
	StaffID    int64
	ResourceID int64 // 0 = no room
	Start, End time.Time
	Minutes    int
	BufferMin  int
	PriceCents int64
	TravelMin  int
}

// Slot is one bookable start: one person doing every item back to back.
type Slot struct {
	Start      time.Time
	StaffID    int64
	Items      []Item
	TotalCents int64
}

// Range is a stretch of one owner's cells, [Start, End).
type Range struct {
	Owner      Owner
	Start, End time.Time
}

// Owners lists the cells the slot takes: per item the person, and the room
// when the item has one, from Start to End plus the buffer. The person's
// range is widened by the item's travel on both sides; the room's is not.
func (s Slot) Owners() []Range {
	var out []Range
	for _, it := range s.Items {
		end := it.End.Add(time.Duration(it.BufferMin) * time.Minute)
		travel := time.Duration(it.TravelMin) * time.Minute
		out = append(out, Range{Owner{KindStaff, it.StaffID}, it.Start.Add(-travel), end.Add(travel)})
		if it.ResourceID != 0 {
			out = append(out, Range{Owner{KindResource, it.ResourceID}, it.Start, end})
		}
	}
	return out
}

// Visit tries to place the whole visit for p from start. The services run
// back to back: the next one starts when the previous one ends plus its
// buffer. Each takes p and, when it needs a room, the first free room of its
// list for the same cells. The last item must end by spanEnd (the end of the
// working span start lies in) and its trailing buffer cells must be free too.
// It never returns a slot with a busy cell.
func Visit(in Input, p Person, start time.Time, spanEnd time.Time) (Slot, bool) {
	if n := len(in.Services); n == 0 || n > maxServices {
		return Slot{}, false
	}
	slot := Slot{Start: start, StaffID: p.ID}
	t := start
	for _, svc := range in.Services {
		if !does(svc, p.ID) || t.Unix()%cellSeconds != 0 {
			return Slot{}, false
		}
		minutes, price := svc.Minutes, svc.PriceCents
		if o, ok := svc.Overrides[p.ID]; ok {
			if o.Minutes > 0 {
				minutes = o.Minutes
			}
			if o.Has {
				price = o.PriceCents
			}
		}
		if minutes <= 0 || svc.BufferMin < 0 || svc.TravelMin < 0 {
			return Slot{}, false
		}
		end := t.Add(time.Duration(minutes) * time.Minute)
		cellsEnd := end.Add(time.Duration(svc.BufferMin) * time.Minute)
		travel := time.Duration(svc.TravelMin) * time.Minute
		if !free(in, Owner{KindStaff, p.ID}, t.Add(-travel), cellsEnd.Add(travel)) {
			return Slot{}, false
		}
		var room int64
		if len(svc.Resources) > 0 {
			for _, r := range svc.Resources {
				if free(in, Owner{KindResource, r}, t, cellsEnd) {
					room = r
					break
				}
			}
			if room == 0 {
				return Slot{}, false
			}
		}
		slot.Items = append(slot.Items, Item{
			ServiceID: svc.ID, Name: svc.Name, StaffID: p.ID, ResourceID: room,
			Start: t, End: end, Minutes: minutes, BufferMin: svc.BufferMin, PriceCents: price, TravelMin: svc.TravelMin,
		})
		slot.TotalCents += price
		t = cellsEnd
	}
	if slot.Items[len(slot.Items)-1].End.After(spanEnd) {
		return Slot{}, false
	}
	return slot, true
}

// does reports that p may do svc.
func does(svc Service, id int64) bool {
	if len(svc.Staff) == 0 {
		return true
	}
	for _, s := range svc.Staff {
		if s == id {
			return true
		}
	}
	return false
}

// who is the people a query is about: the chosen person, or everyone in team
// order.
func who(in Input) []Person {
	if in.StaffID == 0 {
		return in.People
	}
	for _, p := range in.People {
		if p.ID == in.StaffID {
			return []Person{p}
		}
	}
	return nil
}

// Day is the offered slots of one local day, by start time. With Anyone there
// is one slot per start, taken by the first free person in team order; with a
// chosen person it is that person's.
func Day(in Input, day time.Time) []Slot {
	if len(in.Services) == 0 || len(in.Services) > maxServices {
		return nil
	}
	byStart := map[int64]Slot{}
	for _, p := range who(in) {
		for _, c := range starts(in, p, day) {
			if _, taken := byStart[c.Start.Unix()]; taken {
				continue
			}
			if s, ok := Visit(in, p, c.Start, c.SpanEnd); ok {
				byStart[c.Start.Unix()] = s
			}
		}
	}
	out := make([]Slot, 0, len(byStart))
	for _, s := range byStart {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out
}

// Days is Day for n days from the date of from.
func Days(in Input, from time.Time, n int) [][]Slot {
	d := dateOf(from)
	out := make([][]Slot, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, Day(in, d.AddDate(0, 0, i)))
	}
	return out
}

// At lists the slots of every person (team order) who can take exactly this
// start: it must be one of that person's candidates of its local day.
func At(in Input, start time.Time) []Slot {
	if len(in.Services) == 0 || len(in.Services) > maxServices {
		return nil
	}
	day := dateOf(start.In(in.Loc))
	var out []Slot
	for _, p := range who(in) {
		for _, c := range starts(in, p, day) {
			if !c.Start.Equal(start) {
				continue
			}
			if s, ok := Visit(in, p, c.Start, c.SpanEnd); ok {
				out = append(out, s)
			}
			break
		}
	}
	return out
}
