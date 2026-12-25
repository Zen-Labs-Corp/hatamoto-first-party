package main

import (
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func TestDirectoryViewer(t *testing.T) {
	clock := time.Date(2027, 3, 10, 12, 0, 0, 0, time.UTC)
	useClock(t, clock)
	day := 24 * time.Hour
	cases := []struct {
		name         string
		sess         *session
		plan         planState
		anonymous    bool
		current, can bool
	}{
		{name: "anonymous", anonymous: true},
		{name: "free sign-up", sess: &session{MemberID: 1, Status: "active"}},
		{name: "paid", sess: &session{MemberID: 1, Status: "active"}, plan: planState{Tier: "pro", Status: "active"}, current: true, can: true},
		{name: "paid but not active", sess: &session{MemberID: 1, Status: "pending"}, plan: planState{Tier: "pro", Status: "active"}},
		{name: "in grace", sess: &session{MemberID: 1, Status: "active"}, plan: planState{Status: "past_due", PastDueSince: at(clock.Add(-3 * day))}, current: true, can: true},
		{name: "grace over", sess: &session{MemberID: 1, Status: "active"}, plan: planState{Status: "past_due", PastDueSince: at(clock.Add(-8 * day))}},
		{name: "canceled before the period end", sess: &session{MemberID: 1, Status: "active"}, plan: planState{Status: "canceled", PeriodEnd: at(clock.Add(day))}, current: true, can: true},
		{name: "canceled after the period end", sess: &session{MemberID: 1, Status: "active"}, plan: planState{Status: "canceled", PeriodEnd: at(clock.Add(-day))}},
		{name: "comp", sess: &session{MemberID: 1, Status: "active"}, plan: planState{CompTier: "pro", CompUntil: at(clock.Add(day))}, current: true, can: true},
		{name: "comp ended", sess: &session{MemberID: 1, Status: "active"}, plan: planState{CompTier: "pro", CompUntil: at(clock.Add(-day))}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newFakeHost(t)
			h.db[sqlPlanOf] = func([]any) (string, int64, error) { return mustJSON(c.plan), 0, nil }
			if c.sess != nil {
				c.sess.CSRF = "tok"
			}
			v := directoryViewer(c.sess, settings{})
			if v.Anonymous != c.anonymous || v.Current != c.current || canList(v) != c.can {
				t.Errorf("%+v can=%v", v, canList(v))
			}
			if c.sess != nil && (v.MemberID != 1 || v.CSRF != "tok") {
				t.Errorf("identity lost: %+v", v)
			}
			if c.sess == nil && len(h.calls) != 0 {
				t.Error("a visitor must cost no host call")
			}
		})
	}
	t.Run("plan unreadable fails closed", func(t *testing.T) {
		h := newFakeHost(t)
		h.db[sqlPlanOf] = func([]any) (string, int64, error) {
			return "", 0, &sdk.HostError{Code: sdk.ErrInternal, Message: "boom"}
		}
		if v := directoryViewer(&session{MemberID: 1, Status: "active"}, settings{}); v.Current || v.Anonymous {
			t.Errorf("%+v", v)
		}
	})
}
