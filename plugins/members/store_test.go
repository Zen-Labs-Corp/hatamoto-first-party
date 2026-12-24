package main

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)

func TestNormEmail(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"Ada@Example.com", "ada@example.com", true},
		{"  ada@example.com \n", "ada@example.com", true},
		{"o'neil+news@mail.example.co", "o'neil+news@mail.example.co", true},
		{"", "", false},
		{"ada", "", false},
		{"ada@", "", false},
		{"@example.com", "", false},
		{"ada@example", "", false},
		{"ada@@example.com", "", false},
		{"a@b@example.com", "", false},
		{"ada lovelace@example.com", "", false},
		{"ada@exa mple.com", "", false},
		{"ada@example.com\x00", "", false},
		{"ada@.example.com", "", false},
		{"ada@example.com.", "", false},
		{"ada@exam..ple.com", "", false},
		{"<ada@example.com>", "", false},
		{"ada@example.com,bob@example.com", "", false},
		{strings.Repeat("a", 250) + "@example.com", "", false},
	}
	for _, c := range cases {
		got, ok := normEmail(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("normEmail(%q) = %q, %v; want %q, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestTakeToken(t *testing.T) {
	h := newFakeHost(t)
	h.useModel()
	clock := useClock(t, t0)
	raw, err := newSignInToken(7, "signin", "/posts/a")
	if err != nil {
		t.Fatal(err)
	}
	// The database only ever sees the hash.
	hex64 := regexp.MustCompile(`^[0-9a-f]{64}$`)
	for _, c := range h.dbCalls() {
		for _, a := range c.args {
			if s, ok := a.(string); ok && strings.Contains(s, raw) {
				t.Fatalf("raw token reached the database: %v", c.args)
			}
		}
	}
	if got := h.dbCalls()[0].args[0].(string); !hex64.MatchString(got) {
		t.Fatalf("stored token %q is not a sha256 hex", got)
	}

	*clock = t0.Add(14*time.Minute + 59*time.Second)
	row, err := takeToken(raw)
	if err != nil || row.MemberID != 7 || row.Purpose != "signin" || row.From != "/posts/a" {
		t.Fatalf("take at 14m59s: %+v %v", row, err)
	}
	if _, err := takeToken(raw); err != errUsed {
		t.Fatalf("second take: %v", err)
	}
	if _, err := takeToken("never-issued"); err != errUsed {
		t.Fatalf("unknown token: %v", err)
	}

	*clock = t0
	raw2, _ := newSignInToken(7, "signin", "")
	*clock = t0.Add(15*time.Minute + time.Second)
	if _, err := takeToken(raw2); err != errExpired {
		t.Fatalf("take at 15m01s: %v", err)
	}
	// An expired token is spent: it cannot be tried again.
	if _, err := takeToken(raw2); err != errUsed {
		t.Fatalf("retry after expiry: %v", err)
	}
}

func TestLookupSession(t *testing.T) {
	h := newFakeHost(t)
	m := h.useModel()
	clock := useClock(t, t0)
	m.members = append(m.members, &memberRow{ID: 3, Email: "ada@example.com", Status: "active"})
	raw, csrf, err := createSession(3)
	if err != nil || csrf == "" || csrf == raw {
		t.Fatalf("createSession: %v", err)
	}
	for _, c := range h.dbCalls() {
		for _, a := range c.args {
			if a == raw || a == csrf && c.sql != sqlInsertSession {
				t.Fatalf("raw session id reached the database: %v", c.args)
			}
		}
	}
	if m.sessions[0].Hash == raw || len(m.sessions[0].Hash) != 64 {
		t.Fatalf("stored id %q", m.sessions[0].Hash)
	}

	*clock = t0.Add(30 * time.Minute)
	s, err := lookupSession(raw)
	if err != nil || s == nil || s.Slid || s.Status != "active" || s.MemberID != 3 {
		t.Fatalf("lookup at 30m: %+v %v", s, err)
	}
	*clock = t0.Add(61 * time.Minute)
	s, _ = lookupSession(raw)
	if s == nil || !s.Slid {
		t.Fatalf("lookup at 61m: %+v", s)
	}
	if want := t0.Add(61*time.Minute + sessionTTL); !m.sessions[0].Expires.Equal(want) {
		t.Fatalf("expiry %v, want %v", m.sessions[0].Expires, want)
	}
	if want := t0.Add(61 * time.Minute); !m.member(3).LastActive.Equal(want) {
		t.Fatalf("last_active_at %v, want %v: a slide must keep the member active", m.member(3).LastActive, want)
	}
	if s, _ = lookupSession(raw); s == nil || s.Slid {
		t.Fatalf("second lookup slid again: %+v", s)
	}

	// sessionStatus never writes.
	*clock = t0.Add(3 * time.Hour)
	before := len(h.callsOf("db.exec"))
	if s, _ := sessionStatus(raw); s == nil {
		t.Fatal("sessionStatus lost the session")
	}
	if len(h.callsOf("db.exec")) != before {
		t.Fatal("sessionStatus wrote")
	}

	for _, bad := range []string{"", strings.Repeat("x", 129), "unknown"} {
		if s, err := lookupSession(bad); s != nil || err != nil {
			t.Errorf("lookup(%.10q) = %+v, %v", bad, s, err)
		}
	}
	*clock = t0.Add(61*time.Minute + sessionTTL + time.Second)
	if s, _ := lookupSession(raw); s != nil {
		t.Fatal("expired session resolved")
	}
	if err := deleteSession(raw); err != nil || len(m.sessions) != 0 {
		t.Fatalf("deleteSession: %v %d", err, len(m.sessions))
	}
}

func TestMemberStore(t *testing.T) {
	h := newFakeHost(t)
	m := h.useModel()
	useClock(t, t0)
	got, err := insertPending("ada@example.com", "/posts/a", false, "")
	if err != nil || got == nil || got.Status != "pending" || got.Source != "/posts/a" {
		t.Fatalf("insertPending: %+v %v", got, err)
	}
	if again, err := insertPending("ada@example.com", "/", false, ""); again != nil || err != nil {
		t.Fatalf("duplicate: %+v %v", again, err)
	}
	if err := recordConsent(got.ID, "signup", consentTextVersion, "/posts/a", "form", false); err != nil {
		t.Fatal(err)
	}
	if err := confirmMember(got.ID); err != nil {
		t.Fatal(err)
	}
	if m.members[0].Status != "active" || !m.consents[0].Confirmed {
		t.Fatalf("not confirmed: %+v %+v", m.members[0], m.consents[0])
	}
	found, _ := memberByEmail("ada@example.com")
	if found == nil || found.ID != got.ID {
		t.Fatalf("memberByEmail: %+v", found)
	}
	if none, _ := memberByEmail("bob@example.com"); none != nil {
		t.Fatal("found a member that does not exist")
	}
	logEvent(got.ID, "signup", "social")
	if len(m.events) != 1 || m.events[0].Ref != "social" {
		t.Fatalf("events %+v", m.events)
	}
}

func TestStoreSQLPassesGuard(t *testing.T) {
	for _, q := range []string{sqlMemberByEmail, sqlInsertPending, sqlInsertConsent, sqlInsertToken, sqlTakeToken, sqlConfirmMember,
		sqlInsertSession, sqlSessionByHash, sqlSlideSession, sqlDeleteSession, sqlTouchMember, sqlInsertEvent,
		sqlHoldClaim, sqlAttachClaim, sqlApplyClaimSubscription, sqlApplyClaimInvoice, sqlPruneClaims, sqlStuckClaims, sqlReleaseCheckout, sqlMemberClaim, sqlWaitingClaims} {
		assertGuardWords(t, q)
	}
}

// A wish waits for the verified sign-in, and a later prefs consent or an
// unsubscribe link overrides it.
func TestConfirmEnrolWishSkipsLaterChoice(t *testing.T) {
	_, m := site(t)
	m.segments = append(m.segments, &segmentRow{ID: 1, Kind: "list", Slug: "weekly", DefaultOn: true})
	wish := func(id int64) {
		m.consents = append(m.consents, &consentRow{MemberID: id, Kind: "signup", How: "enrol", Created: t0.Add(-48 * time.Hour)})
	}
	for id := int64(1); id <= 3; id++ {
		wish(id)
	}
	m.consents = append(m.consents, &consentRow{MemberID: 1, Kind: "prefs", How: "form", Confirmed: true, Created: t0.Add(-24 * time.Hour)})
	m.events = append(m.events, &eventRow{MemberID: 2, Kind: "prefs", Ref: "unsubscribe", Created: t0.Add(-24 * time.Hour)})
	for id := int64(1); id <= 3; id++ {
		if err := confirmEnrolWish(id); err != nil {
			t.Fatal(err)
		}
	}
	if len(m.memberSegs) != 1 || !m.memberSegs[[2]int64{3, 1}] {
		t.Fatalf("lists joined %v, want only member 3", m.memberSegs)
	}
}
