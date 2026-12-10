package main

import (
	"net/url"
	"strings"
	"testing"
)

func TestJoinRedirects(t *testing.T) {
	for reason, want := range map[string]string{
		"joined": "/book?session=7&step=waitlist", "listed": "/book?session=7&step=waitlist",
		"not_full": "/book?session=7&step=waitlist", "list_full": "/book?session=7&step=waitlist",
		"no_payment": "/book?session=7&step=waitlist", "closed": "/book?session=7&step=waitlist",
		"terms": "/book?session=7&step=terms", "already": "/book?session=7&step=booked",
		"retry": "/book?session=7&step=waitlist", // busy after the tries
	} {
		r := newBookRig(t)
		base := r.answer
		r.answer = func(c call) (string, error) {
			if strings.Contains(c.sql, "'waitlist_joined'") {
				return `{"reason":"` + reason + `"}`, nil
			}
			return base(c)
		}
		res := r.post("/waitlist/join", url.Values{"session": {"7"}})
		if res.Headers["Location"] != want {
			t.Errorf("%s: %q, want %q", reason, res.Headers["Location"], want)
		}
		if reason == "retry" && r.writes("'waitlist_joined'") != bookTries {
			t.Errorf("retry: %d statements, want %d", r.writes("'waitlist_joined'"), bookTries)
		}
	}
}

func TestLeaveRedirects(t *testing.T) {
	r := newBookRig(t)
	res := r.post("/waitlist/leave", url.Values{"session": {"7"}})
	if res.Headers["Location"] != "/book?session=7&step=waitlist" || r.writes("DELETE FROM cb_waitlist") != 1 {
		t.Errorf("%q, %d deletes", res.Headers["Location"], r.writes("DELETE FROM cb_waitlist"))
	}
	if res := r.post("/waitlist/join", url.Values{"session": {"7"}, "csrf": {"bad"}}); res.Status != 403 {
		t.Errorf("bad csrf: %d", res.Status)
	}
}

// promoteRig scripts the waiters and the answer of each booking statement.
func promoteRig(t *testing.T, reasons ...string) (*fakeHost, *int) {
	t.Helper()
	h := newFakeHost(t)
	n := 0
	h.answer = func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "'waiters'"):
			return `{"class_id":"c1","waiters":[{"id":1,"customer_id":11},{"id":2,"customer_id":12},{"id":3,"customer_id":13}]}`, nil
		case strings.Contains(c.sql, "claim_seq"):
			r := reasons[n]
			n++
			return `{"reason":"` + r + `","booking_id":1}`, nil
		}
		return "null", nil
	}
	return h, &n
}

func TestPromoteStopsOnFull(t *testing.T) {
	_, n := promoteRig(t, "booked", "full", "booked")
	if got := promoteSession(7, defaultSettings(), 3); got != 1 || *n != 2 {
		t.Errorf("booked %d after %d statements, want 1 after 2", got, *n)
	}
}

func TestPromoteSkipsNoPayment(t *testing.T) {
	h, n := promoteRig(t, "no_payment", "terms", "booked")
	if got := promoteSession(7, defaultSettings(), 3); got != 1 || *n != 3 {
		t.Errorf("booked %d after %d statements, want 1 after 3", got, *n)
	}
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, "DELETE FROM cb_waitlist WHERE id") {
			t.Error("a skipped waiter was removed")
		}
	}
}

func TestPromoteDropsBookedWaiterAndLimits(t *testing.T) {
	h, n := promoteRig(t, "already", "booked", "booked")
	if got := promoteSession(7, defaultSettings(), 1); got != 1 || *n != 2 {
		t.Errorf("booked %d after %d statements, want 1 after 2", got, *n)
	}
	drops := 0
	for _, c := range h.calls {
		if strings.HasPrefix(c.sql, "DELETE FROM cb_waitlist WHERE id") {
			drops++
		}
	}
	if drops != 1 {
		t.Errorf("%d waiter rows dropped, want 1", drops)
	}
}

func TestPromoteArgs(t *testing.T) {
	h, _ := promoteRig(t, "booked")
	s := defaultSettings()
	s.WaitlistCutoffMinutes = 90
	promoteSession(7, s, 1)
	for _, c := range h.calls {
		if strings.Contains(c.sql, "claim_seq") {
			if c.args[3] != false || c.args[7] != int64(1) && c.args[7] != 1 || c.args[8] != 90 || c.args[9] != "" {
				t.Errorf("args %#v: want no desk, waitlist id 1, cutoff 90, any source", c.args)
			}
		}
	}
}
