package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// lapseModel is one listed member whose plan the test moves. Its page and
// profile statements answer as currentPlanSQL does: from the plan, the clock
// and the grace days they are given.
type lapseModel struct {
	plan    planState
	status  string
	listing string // "listed", "hidden" or "" for none
	pageAt  []time.Time
}

func (m *lapseModel) visible(a []any) bool {
	at, err := time.Parse(time.RFC3339Nano, fmt.Sprint(a[0]))
	if err != nil {
		return false
	}
	m.pageAt = append(m.pageAt, at)
	paid, _ := holdsPaid(m.plan, at, int(a[1].(float64)))
	return m.listing == "listed" && m.status == "active" && paid
}

func lapseHost(t *testing.T, m *lapseModel) *fakeHost {
	h := directoryHost(t, 0, `[]`)
	row := `{"member_id":1,"slug":"oak-co","name":"Oak Co","since":2020,"tier":"pro"}`
	h.db[sqlDirectoryPage] = func(a []any) (string, int64, error) {
		if m.visible(a) {
			return `{"count":1,"rows":[` + row + `]}`, 0, nil
		}
		return `{"count":0,"rows":[]}`, 0, nil
	}
	h.db[sqlDirectoryProfile] = func(a []any) (string, int64, error) {
		if a[2] == "oak-co" && m.visible(a) {
			return `[` + row + `]`, 0, nil
		}
		return `[]`, 0, nil
	}
	h.db[sqlListingWithdraw] = func([]any) (string, int64, error) { m.listing = ""; return "", 1, nil }
	return h
}

// listedNow reports whether the directory and the profile show the member.
func listedNow(t *testing.T) bool {
	t.Helper()
	s := settings{DirectoryEnabled: true}
	d := normaliseFields(nil)
	v := dirViewer{Anonymous: true}
	inList := directoryContent(dirQuery{}, v, d, s)["count"] == 1
	inProfile := profileContent("oak-co", v, d, s)["not_listed"] != true
	if inList != inProfile {
		t.Fatalf("list shows %v, profile shows %v", inList, inProfile)
	}
	return inList
}

func TestListingGoneOnLapse(t *testing.T) {
	day := 24 * time.Hour
	start := time.Date(2027, 3, 10, 12, 0, 0, 0, time.UTC)
	end := start.Add(30 * day)
	m := &lapseModel{status: "active", listing: "listed", plan: planState{Tier: "pro", Status: "active"}}
	lapseHost(t, m)
	clock := useClock(t, start)
	grace := settings{}.graceDays()

	check := func(step string, want bool) {
		t.Helper()
		if got := listedNow(t); got != want {
			t.Errorf("%s: listed = %v, want %v", step, got, want)
		}
	}
	check("active", true)

	// The list statements read the clock and the grace days at request time.
	*clock = start.Add(day)
	listedNow(t)
	if got := m.pageAt[len(m.pageAt)-1]; !got.Equal(*clock) {
		t.Errorf("statement got %v, want the clock %v", got, *clock)
	}

	t.Run("past due then grace over", func(t *testing.T) {
		since := start.Add(day)
		m.plan = planState{Tier: "pro", Status: "past_due", PastDueSince: &since}
		*clock = since.Add(time.Duration(grace)*day - time.Hour)
		check("inside the grace", true)
		*clock = since.Add(time.Duration(grace) * day)
		check("grace over", false)
		m.plan = planState{Tier: "pro", Status: "active"}
		check("paid again: back as it was", true)
	})
	t.Run("canceled until the period end", func(t *testing.T) {
		m.plan = planState{Tier: "pro", Status: "canceled", PeriodEnd: &end}
		*clock = end.Add(-time.Hour)
		check("before the period end", true)
		*clock = end
		check("at the period end", false)
		m.plan = planState{Tier: "pro", Status: "active"}
	})
	t.Run("inactive member", func(t *testing.T) {
		m.status = "suspended"
		check("status", false)
		m.status = "active"
	})
	t.Run("office hide", func(t *testing.T) {
		m.listing = "hidden"
		check("hidden", false)
		m.listing = "listed"
		check("shown again", true)
	})
	t.Run("withdraw", func(t *testing.T) {
		if err := withdrawListing(1); err != nil {
			t.Fatal(err)
		}
		check("withdrawn", false)
	})
	t.Run("erase", func(t *testing.T) {
		m.listing, m.status = "", ""
		check("erased", false)
	})
	// Every refusal reads alike.
	a := fmt.Sprint(profileContent("oak-co", dirViewer{Anonymous: true}, normaliseFields(nil), settings{DirectoryEnabled: true}))
	b := fmt.Sprint(profileContent("nobody", dirViewer{Anonymous: true}, normaliseFields(nil), settings{DirectoryEnabled: true}))
	if a != b || !strings.Contains(a, "not_listed:true") {
		t.Errorf("not_listed differs: %s vs %s", a, b)
	}
}
