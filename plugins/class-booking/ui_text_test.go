package main

import (
	"os"
	"strings"
	"testing"
)

// uiFile reads a file of the admin page. There is no JS test harness, so the
// admin page is pinned by plain text checks.
func uiFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("ui/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestRulesTableStacksOnPhones(t *testing.T) {
	if js := uiFile(t, "app.js"); !strings.Contains(js, `className: "cb-rules"`) {
		t.Error("the repeating classes table has no cb-rules class")
	}
	css := uiFile(t, "app.css")
	for _, want := range []string{"@media (max-width: 600px)", "table.cb-rules td.cb-actions"} {
		if !strings.Contains(css, want) {
			t.Errorf("app.css lacks %q", want)
		}
	}
}

func TestCancelledTextPlural(t *testing.T) {
	app := uiFile(t, "app.js")
	for _, want := range []string{"function cancelledText(", `n(out.bookings, "booking", "bookings")`, `n(out.credits, "credit", "credits")`} {
		if !strings.Contains(app, want) {
			t.Errorf("app.js lacks %q", want)
		}
	}
	for _, name := range []string{"app.js", "desk.js"} {
		if strings.Contains(uiFile(t, name), "STRINGS.cancelDone") {
			t.Errorf("%s still prints the fixed plural", name)
		}
	}
}

func TestWalkinPostsTheProduct(t *testing.T) {
	js := uiFile(t, "desk.js")
	for _, want := range []string{"product_id:", "DESK_STRINGS.walkinProduct", "out.desk_products"} {
		if !strings.Contains(js, want) {
			t.Errorf("desk.js lacks %q", want)
		}
	}
	if !strings.Contains(js, "product.value !== initial") {
		t.Error("desk.js posts product_id although staff left the picker on its default")
	}
	if strings.Count(js, "walkinBody(") < 3 {
		t.Error("not every walk-in post goes through walkinBody")
	}
}

func TestReadmeWalkinProduct(t *testing.T) {
	b, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	r := string(b)
	if strings.Contains(r, "names no product is recorded at the lowest drop-in price") || !strings.Contains(r, "a pack") {
		t.Error("README still describes the old walk-in price")
	}
}

func TestSaleSaysWhatItSettled(t *testing.T) {
	js := uiFile(t, "customers.js")
	for _, want := range []string{"out.settled", "CUSTOMER_STRINGS.settledOne"} {
		if !strings.Contains(js, want) {
			t.Errorf("customers.js lacks %q", want)
		}
	}
	b, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "open pay-at-desk bookings") {
		t.Error("README does not say a sale pays open desk bookings")
	}
}

// TestInstructorsTabForEditors: the Instructors tab is for owner and editor,
// so it is not in the list of tabs hidden from editors.
func TestInstructorsTabForEditors(t *testing.T) {
	if !strings.Contains(uiFile(t, "index.html"), `id="tab-instructors"`) {
		t.Error("index.html has no Instructors tab")
	}
	app := uiFile(t, "app.js")
	if !strings.Contains(app, `const TABS = ["desk", "customers", "timetable", "rooms", "instructors"`) {
		t.Error("app.js TABS lacks instructors")
	}
	if !strings.Contains(app, `for (const tab of ["emails", "products", "stripe"]) $(`) {
		t.Error("the owner-only tab list changed")
	}
	if !strings.Contains(app, `$("#tab-instructors").addEventListener("click"`) {
		t.Error("the Instructors tab is not wired")
	}
	if strings.Contains(uiFile(t, "instructors.js"), "innerHTML") {
		t.Error("instructors.js sets markup")
	}
}

// TestDeskDaysAdminPage: the Timetable tab has the Desk days panel, the rooms
// have an arrival text and a product can be scoped to desk days.
func TestDeskDaysAdminPage(t *testing.T) {
	if !strings.Contains(uiFile(t, "index.html"), `<script src="days.js"></script>`) {
		t.Error("index.html does not load days.js")
	}
	days := uiFile(t, "days.js")
	for _, want := range []string{"function renderDeskDays(", "function renderArrival(", `kind: "day"`, "cancel_hours:", "arrival_text:", "Arrival info (shown to buyers only)", "+ Desk days", "/delete"} {
		if !strings.Contains(days, want) {
			t.Errorf("days.js lacks %q", want)
		}
	}
	if strings.Contains(days, "innerHTML") {
		t.Error("days.js sets markup")
	}
	app := uiFile(t, "app.js")
	for _, want := range []string{"renderDeskDays(", "renderArrival(", `"kind:day"`, `deskDays: "Desk days"`} {
		if !strings.Contains(app, want) {
			t.Errorf("app.js lacks %q", want)
		}
	}
}

// TestRoomsTodayTab: the Rooms today tab is wired for owner and editor, the
// hourly rules sit under each room, and the room scripts set text only.
func TestRoomsTodayTab(t *testing.T) {
	index := uiFile(t, "index.html")
	for _, want := range []string{`id="tab-roomstoday"`, `id="panel-roomstoday"`, `<script src="rooms_hourly.js"></script>`, `<script src="rooms_today.js"></script>`} {
		if !strings.Contains(index, want) {
			t.Errorf("index.html lacks %q", want)
		}
	}
	app := uiFile(t, "app.js")
	for _, want := range []string{`"instructors", "roomstoday", "emails"`, "roomstoday: () => openRoomsToday()", "renderHourly(tr, r)"} {
		if !strings.Contains(app, want) {
			t.Errorf("app.js lacks %q", want)
		}
	}
	if !strings.Contains(app, `for (const tab of ["emails", "products", "stripe"]) $(`) {
		t.Error("the owner-only tab list changed")
	}
	for _, name := range []string{"rooms_hourly.js", "rooms_today.js"} {
		js := uiFile(t, name)
		if strings.Contains(js, "innerHTML") {
			t.Errorf("%s sets markup", name)
		}
		if strings.Contains(strings.ToLower(js), "meeting") {
			t.Errorf("%s names a kind of room", name)
		}
	}
	if !strings.Contains(uiFile(t, "rooms_today.js"), `$("#tab-roomstoday").addEventListener("click"`) {
		t.Error("the Rooms today tab is not wired")
	}
}
