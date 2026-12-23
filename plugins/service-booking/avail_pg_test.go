package main

import (
	"github.com/Zen-Labs-Corp/hatamoto-first-party/plugins/service-booking/slots"
	"testing"
	"time"
)

var (
	availFrom = time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)
	availTo   = time.Date(2027, 1, 16, 0, 0, 0, 0, time.UTC)
)

func cellOf(s string) int64 {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t.Unix() / 300
}

func (a availability) isBusy(kind string, id int64, at string) bool {
	for _, b := range a.Busy {
		if b.Kind == kind && b.ID == id && b.Cell == cellOf(at) {
			return true
		}
	}
	return false
}

func TestPGAvailabilityBusy(t *testing.T) {
	e := openPG(t)
	seedSalon(t, e)
	seed(t, e, `INSERT INTO sbk_service_resources (service_id, resource_id) VALUES ('cut', 1)`)
	seed(t, e, `INSERT INTO sbk_hours (staff_id, weekday, start_minute, end_minute) VALUES (1, 5, 540, 720), (1, 5, 780, 1020), (2, 5, 600, 900)`)
	seed(t, e, `INSERT INTO sbk_cells (owner_kind, owner_id, cell_start, booking_id) VALUES ('staff', 1, '2027-01-15T10:00:00Z', 7), ('resource', 1, '2027-01-15T10:00:00Z', 7)`)
	seed(t, e, `INSERT INTO sbk_cells (owner_kind, owner_id, cell_start, block_id) VALUES ('staff', 1, '2027-01-15T11:00:00Z', 3)`)
	seed(t, e, `INSERT INTO sbk_cells (owner_kind, owner_id, cell_start, time_off_id) VALUES ('staff', 1, '2027-01-15T12:00:00Z', 4)`)
	seed(t, e, `INSERT INTO sbk_cells (owner_kind, owner_id, cell_start, hold_id, expires_at) VALUES
      ('staff', 1, '2027-01-15T13:00:00Z', 5, now() + interval '5 minutes'),
      ('staff', 1, '2027-01-15T14:00:00Z', 6, now() - interval '1 minute'),
      ('staff', 2, '2027-01-15T11:00:00Z', 8, NULL)`)
	seed(t, e, `INSERT INTO sbk_cells (owner_kind, owner_id, cell_start, booking_id) VALUES ('staff', 1, '2027-01-16T10:00:00Z', 7)`)

	a, err := readAvailability([]string{"cut"}, 0, availFrom, availTo, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Services) != 1 || a.Services[0].ID != "cut" || len(a.Services[0].Resources) != 1 || a.Services[0].PaymentMode != "none" {
		t.Fatalf("services = %+v", a.Services)
	}
	if len(a.People) != 2 || a.People[0].Name != "Mia" && a.People[0].Name != "Priya" {
		t.Fatalf("people = %+v", a.People)
	}
	for _, c := range []struct {
		kind string
		id   int64
		at   string
		want bool
	}{
		{"staff", 1, "2027-01-15T10:00:00Z", true},
		{"resource", 1, "2027-01-15T10:00:00Z", true},
		{"staff", 1, "2027-01-15T11:00:00Z", true},
		{"staff", 1, "2027-01-15T12:00:00Z", true},
		{"staff", 1, "2027-01-15T13:00:00Z", true},
		{"staff", 1, "2027-01-15T14:00:00Z", false},
		{"staff", 2, "2027-01-15T11:00:00Z", true},  // a hold without an expiry is never free
		{"staff", 1, "2027-01-16T10:00:00Z", false}, // outside the window
	} {
		if got := a.isBusy(c.kind, c.id, c.at); got != c.want {
			t.Errorf("busy %s %d %s = %v, want %v", c.kind, c.id, c.at, got, c.want)
		}
	}
	in := a.input(settings{Loc: time.UTC, SlotStepMinutes: 15, HorizonDays: 90, MinNoticeMinutes: 120}, 0, modeInPerson)
	if len(in.People) != 2 || len(in.Services) != 1 || !in.Busy[slotsOwner("staff", 1)][cellOf("2027-01-15T10:00:00Z")] {
		t.Errorf("input = %+v", in)
	}
	if h := in.People[0].Hours[5]; len(h) == 0 {
		t.Errorf("hours of %d = %v", in.People[0].ID, in.People[0].Hours)
	}

	// exclude hides a booking's own cells.
	a, err = readAvailability([]string{"cut"}, 0, availFrom, availTo, 7)
	if err != nil {
		t.Fatal(err)
	}
	if a.isBusy("staff", 1, "2027-01-15T10:00:00Z") || a.isBusy("resource", 1, "2027-01-15T10:00:00Z") || !a.isBusy("staff", 1, "2027-01-15T11:00:00Z") {
		t.Error("exclude hid the wrong cells")
	}
	// A chosen person limits people.
	a, err = readAvailability([]string{"cut"}, 2, availFrom, availTo, 0)
	if err != nil || len(a.People) != 1 || a.People[0].ID != 2 || a.isBusy("staff", 1, "2027-01-15T10:00:00Z") {
		t.Errorf("staff 2 = %+v, %v", a, err)
	}
	assertGuardWords(t, availSQL)
}

func TestPGAvailabilityStaffServices(t *testing.T) {
	e := openPG(t)
	seedSalon(t, e)
	seed(t, e, `INSERT INTO sbk_staff_services (staff_id, service_id, duration_minutes, price_cents) VALUES (1, 'colour', 90, 0), (1, 'cut', NULL, 4000)`)
	seed(t, e, `UPDATE sbk_services SET price_from_cents = 6800 WHERE service_id = 'colour'`)
	// Priya does colour and cut; Mia does neither (both services have rows).
	a, err := readAvailability([]string{"colour", "cut"}, 0, availFrom, availTo, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.People) != 1 || a.People[0].ID != 1 {
		t.Fatalf("people = %+v, want only Priya", a.People)
	}
	if a.Services[0].ID != "colour" || a.Services[1].ID != "cut" {
		t.Errorf("services out of order: %+v", a.Services)
	}
	in := a.input(settings{Loc: time.UTC, SlotStepMinutes: 15, HorizonDays: 90}, 0, modeInPerson)
	if o := in.Services[0].Overrides[1]; o.Minutes != 90 || !o.Has || o.PriceCents != 0 {
		t.Errorf("colour override = %+v", o)
	}
	if o := in.Services[1].Overrides[1]; o.Minutes != 0 || !o.Has || o.PriceCents != 4000 {
		t.Errorf("cut override = %+v", o)
	}
	if in.Services[0].PriceCents != 6800 || in.Services[0].BufferMin != 15 {
		t.Errorf("colour = %+v", in.Services[0])
	}
	// A chosen person who does not do the service leaves no people.
	if a, err = readAvailability([]string{"colour"}, 2, availFrom, availTo, 0); err != nil || len(a.People) != 0 {
		t.Errorf("Mia for colour = %+v, %v", a.People, err)
	}
	// An unknown service is missing; a bad id is refused before the host.
	if a, err = readAvailability([]string{"cut", "nope"}, 0, availFrom, availTo, 0); err != nil || a.complete(2) {
		t.Errorf("unknown service: complete = %v, %v", a.complete(2), err)
	}
	if _, err = readAvailability([]string{"x}"}, 0, availFrom, availTo, 0); err == nil {
		t.Error("a bad service id reached the database")
	}
}

func TestPGAvailabilityRooms(t *testing.T) {
	e := openPG(t)
	seedSalon(t, e)
	seed(t, e, `INSERT INTO sbk_service_resources (service_id, resource_id) VALUES ('cut', 1)`)
	seed(t, e, `UPDATE sbk_resources SET active = false`)
	a, err := readAvailability([]string{"cut"}, 0, availFrom, availTo, 0)
	if err != nil {
		t.Fatal(err)
	}
	in := a.input(settings{Loc: time.UTC, SlotStepMinutes: 15, HorizonDays: 90}, 0, modeInPerson)
	if len(in.People) != 0 {
		t.Errorf("a service whose rooms are all inactive still has %d people", len(in.People))
	}
}

// TestPGAvailabilityVideo: a video input skips the rooms and keeps only the
// people with a video link who offer video; in person is unchanged.
func TestPGAvailabilityVideo(t *testing.T) {
	e := openPG(t)
	seedSalon(t, e)
	seed(t, e, `INSERT INTO sbk_service_resources (service_id, resource_id) VALUES ('cut', 1)`)
	seed(t, e, `UPDATE sbk_resources SET active = false`)
	seed(t, e, `UPDATE sbk_services SET mode = 'either' WHERE service_id = 'cut'`)
	seed(t, e, `UPDATE sbk_staff SET video_link = 'sealed' WHERE id = 1`)
	a, err := readAvailability([]string{"cut"}, 0, availFrom, availTo, 0)
	if err != nil {
		t.Fatal(err)
	}
	if a.Services[0].Mode != "either" || a.Services[0].RequiresMode != "offer" || a.Services[0].IntakeForm != "" {
		t.Errorf("service = %+v", a.Services[0])
	}
	set := settings{Loc: time.UTC, SlotStepMinutes: 15, HorizonDays: 90}
	in := a.input(set, 0, modeVideo)
	if len(in.Services[0].Resources) != 0 || len(in.People) != 1 || in.People[0].ID != 1 {
		t.Errorf("video input: resources %v, people %+v, want no rooms and only person 1", in.Services[0].Resources, in.People)
	}
	old := offersVideo
	defer func() { offersVideo = old }()
	offersVideo = func(string) bool { return false }
	if in := a.input(set, 0, modeVideo); len(in.People) != 0 {
		t.Errorf("people who do not offer video are kept: %+v", in.People)
	}
	if in := a.input(set, 0, modeInPerson); len(in.People) != 0 {
		t.Errorf("in person with all rooms inactive still has %d people", len(in.People))
	}
}

func TestPGAvailabilityTooManyCells(t *testing.T) {
	e := openPG(t)
	seedSalon(t, e)
	seed(t, e, `INSERT INTO sbk_cells (owner_kind, owner_id, cell_start, block_id)
      SELECT 'staff', 1, g, 1 FROM generate_series('2027-01-15T00:00:00Z'::timestamptz, '2027-01-15T00:00:00Z'::timestamptz + interval '1 day' * 80, interval '5 minutes') g`)
	a, err := readAvailability([]string{"cut"}, 1, availFrom, availFrom.AddDate(0, 0, 90), 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Busy) <= maxBusyRows {
		t.Fatalf("%d busy rows, want more than the cap", len(a.Busy))
	}
	if in := a.input(settings{Loc: time.UTC, SlotStepMinutes: 15, HorizonDays: 90}, 0, modeInPerson); len(in.People) != 0 {
		t.Error("slots were offered from capped data")
	}
}

func TestPGResolveStaff(t *testing.T) {
	e := openPG(t)
	seedSalon(t, e)
	seed(t, e, `UPDATE sbk_staff SET entry_id = 'e-priya', slug = 'priya' WHERE id = 1`)
	seed(t, e, `UPDATE sbk_staff SET bookable = false WHERE id = 2`)
	for v, want := range map[string]bool{"e-priya": true, "priya": true, "1": true, "2": false, "3": false, "": false, "nobody": false} {
		id, ok := resolveStaff(v)
		if ok != want || ok && id != 1 {
			t.Errorf("resolveStaff(%q) = %d, %v", v, id, ok)
		}
	}
	assertGuardWords(t, resolveStaffSQL)
}

func slotsOwner(kind string, id int64) slots.Owner { return slots.Owner{Kind: kind, ID: id} }
