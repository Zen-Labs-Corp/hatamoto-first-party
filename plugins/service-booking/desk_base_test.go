package main

import (
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func TestDeskUser(t *testing.T) {
	for role, want := range map[string]bool{"owner": true, "editor": true, "viewer": false, "": false, "admin": false} {
		got := deskUser(&sdk.HTTPUser{Role: role}) != nil
		if got != want {
			t.Errorf("deskUser(%q) allowed = %v, want %v", role, got, want)
		}
	}
	if deskUser(nil) != nil {
		t.Error("deskUser(nil) must be nil")
	}
}

func TestDeskAuditWords(t *testing.T) {
	seen := map[string]bool{}
	for _, w := range []string{actArrived, actDone, actNoShow, actPaidDesk, actMove, actCancel, actNoteAdd,
		actTestAdd, actClientOpen, actExportClients, actExportBookings} {
		if w == "" || seen[w] {
			t.Errorf("audit word %q is empty or repeated", w)
		}
		seen[w] = true
	}
	if len(seen) != 11 {
		t.Errorf("%d audit words, want 11", len(seen))
	}
}

func TestDeskAuditWritesRoleAndWord(t *testing.T) {
	h := newFakeHost(t)
	id := int64(5)
	if err := deskAudit("editor", actMove, &id, nil); err != nil {
		t.Fatal(err)
	}
	c := h.dbCalls()
	if len(c) != 1 || c[0].args[0] != "editor" || c[0].args[1] != actMove {
		t.Fatalf("calls = %+v", c)
	}
	assertGuardWords(t, c[0].sql)
}

func TestSiteDayEnd(t *testing.T) {
	london, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ in, want string }{
		// An ordinary winter day: local midnight is UTC midnight.
		{"2027-01-10T15:00:00Z", "2027-01-11T00:00:00Z"},
		// Summer time: local midnight is 23:00 UTC the evening before.
		{"2027-07-10T15:00:00Z", "2027-07-10T23:00:00Z"},
		// 00:30 local on a summer day still ends that day.
		{"2027-07-09T23:30:00Z", "2027-07-10T23:00:00Z"},
		// The day the clocks go forward (2027-03-28) has 23 hours.
		{"2027-03-28T12:00:00Z", "2027-03-28T23:00:00Z"},
		// The day they go back (2027-10-31) has 25.
		{"2027-10-31T12:00:00Z", "2027-11-01T00:00:00Z"},
	}
	for _, c := range cases {
		in, _ := time.Parse(time.RFC3339, c.in)
		want, _ := time.Parse(time.RFC3339, c.want)
		if got := siteDayEnd(in, london); !got.Equal(want) {
			t.Errorf("siteDayEnd(%s) = %s, want %s", c.in, got.UTC().Format(time.RFC3339), c.want)
		}
	}
}
