package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

type wMember struct {
	id        int64
	email     string
	addedBy   string
	status    string
	confirmed time.Time
	source    string
	onList    bool
}

// wmodel is the members and welcomes tables as far as the welcome reads them.
type wmodel struct {
	since    time.Time
	members  []*wMember
	welcomes map[int64]string // member id -> state
	codes    map[int64]string
	suppress bool
}

func (m *wmodel) rules() []sqlRule {
	byID := func(id int64) *wMember {
		for _, x := range m.members {
			if x.id == id {
				return x
			}
		}
		return nil
	}
	return []sqlRule{
		{"SELECT m.id FROM members m", func(a []any) (string, int64, error) {
			var ids []int64
			for _, x := range m.members {
				if _, has := m.welcomes[x.id]; !has && x.status == "active" && x.addedBy == "form" && (x.source != "enrol" || x.onList) && !x.confirmed.Before(m.since) && len(ids) < int(argInt(a, 0)) {
					ids = append(ids, x.id)
				}
			}
			return mustJSON(append([]int64{}, ids...)), 0, nil
		}},
		{"INSERT INTO welcomes", func(a []any) (string, int64, error) {
			var in []struct {
				M int64  `json:"m"`
				C string `json:"c"`
			}
			_ = json.Unmarshal([]byte(argStr(a, 0)), &in)
			for _, p := range in {
				if _, has := m.welcomes[p.M]; !has {
					m.welcomes[p.M], m.codes[p.M] = "queued", p.C
				}
			}
			return "", int64(len(in)), nil
		}},
		{"FROM welcomes w JOIN members", func(a []any) (string, int64, error) {
			rows := []map[string]any{}
			for _, x := range m.members {
				if m.welcomes[x.id] == "queued" && len(rows) < int(argInt(a, 0)) {
					rows = append(rows, map[string]any{"member_id": x.id, "code": m.codes[x.id], "email": x.email, "status": x.status, "consent_at": x.confirmed})
				}
			}
			return mustJSON(rows), 0, nil
		}},
		{"UPDATE welcomes SET state", func(a []any) (string, int64, error) {
			if byID(argInt(a, 0)) == nil {
				return "", 0, nil
			}
			m.welcomes[argInt(a, 0)] = argStr(a, 1)
			return "", 1, nil
		}},
		{"INSERT INTO newsletter_meta", okCell("")},
		{"SELECT to_jsonb(value) FROM newsletter_meta", okCell(`"` + strings.Repeat("cd", 32) + `"`)},
		{"FROM suppressions", func([]any) (string, int64, error) {
			if m.suppress {
				return `[{"hash":"` + suppressHash(bytesOf(strings.Repeat("cd", 32)), "ada@example.com") + `","reason":"bounce","created_at":"2026-01-01T00:00:00Z"}]`, 0, nil
			}
			return `[]`, 0, nil
		}},
	}
}

func bytesOf(h string) []byte {
	var b []byte
	for i := 0; i+1 < len(h); i += 2 {
		var v byte
		fmt.Sscanf(h[i:i+2], "%02x", &v)
		b = append(b, v)
	}
	return b
}

func welcomeFixture(t *testing.T) (*nlHost, *wmodel) {
	t.Helper()
	h := useNLHost(t)
	useClock(t, clock0)
	h.settings = `{"postal_address":"1 Main St","welcome_text":"Glad you are here."}`
	h.quota = 360
	h.entities = []map[string]any{{"id": "s", "path": "/signin", "url": "https://example.org/signin"}}
	m := &wmodel{since: clock0.Add(-time.Hour), welcomes: map[int64]string{}, codes: map[int64]string{}}
	interceptDB(t, m.rules()...)
	return h, m
}

func TestWelcomeOnConfirm(t *testing.T) {
	h, m := welcomeFixture(t)
	m.members = []*wMember{
		{1, "ada@example.com", "form", "active", clock0.Add(-time.Minute), "", false},
		{2, "old@example.com", "form", "active", clock0.Add(-48 * time.Hour), "", false}, // confirmed before install
		{3, "admin@example.com", "admin", "active", clock0.Add(-time.Minute), "", false}, // added by an admin
		{4, "pending@example.com", "form", "pending", clock0.Add(-time.Minute), "", false},
	}
	sendWelcomes(testBudget(t))
	if len(h.mails) != 1 {
		t.Fatalf("%d mails after the first tick, want 1 (logs %v)", len(h.mails), h.logs)
	}
	mail := h.mails[0]
	if to, _ := mail["to"].([]any); len(to) != 1 || to[0] != "ada@example.com" {
		t.Errorf("to %v", mail["to"])
	}
	text, _ := mail["text"].(string)
	for _, want := range []string{"Glad you are here.", "1 Main St", "https://example.org/p/members/unsubscribe?t="} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q: %q", want, text)
		}
	}
	if mail["subject"] != "Welcome" || m.welcomes[1] != "sent" || len(m.welcomes) != 1 {
		t.Errorf("subject %v, welcomes %v", mail["subject"], m.welcomes)
	}
	// The link in the mail is the member's list unsubscribe token.
	key := bytesOf(strings.Repeat("cd", 32))
	tok := text[strings.Index(text, "t=")+2:]
	tok = strings.TrimSpace(tok)
	if code, ok := verifyTok(key, kindListUnsub, tok); !ok || code != m.codes[1] {
		t.Errorf("unsubscribe token does not verify: %q", tok)
	}
	sendWelcomes(testBudget(t))
	if len(h.mails) != 1 {
		t.Errorf("second tick sent %d mails in all", len(h.mails))
	}
}

func TestWelcomeWithoutDoubleOptIn(t *testing.T) {
	// Double opt-in off: the member is active at signup and gets the welcome on
	// the next tick; an admin-added member does not.
	h, m := welcomeFixture(t)
	m.members = []*wMember{
		{1, "ada@example.com", "form", "active", clock0, "", false},
		{2, "added@example.com", "admin", "active", clock0, "", false},
	}
	sendWelcomes(testBudget(t))
	if len(h.mails) != 1 || m.welcomes[1] != "sent" {
		t.Fatalf("%d mails, welcomes %v", len(h.mails), m.welcomes)
	}
}

func TestWelcomeOffAndSuppressedAndBudget(t *testing.T) {
	h, m := welcomeFixture(t)
	h.settings = `{"welcome_enabled":false}`
	m.members = []*wMember{{1, "ada@example.com", "form", "active", clock0, "", false}}
	sendWelcomes(testBudget(t))
	if len(h.mails) != 0 || len(m.welcomes) != 0 {
		t.Fatalf("welcome_enabled false: %d mails, %v", len(h.mails), m.welcomes)
	}

	h, m = welcomeFixture(t)
	m.suppress = true
	m.members = []*wMember{{1, "ada@example.com", "form", "active", clock0, "", false}}
	sendWelcomes(testBudget(t))
	if len(h.mails) != 0 || m.welcomes[1] != "failed" {
		t.Fatalf("suppressed: %d mails, %v", len(h.mails), m.welcomes)
	}

	// Five members, a budget of three a tick: the rest waits for the next tick.
	h, m = welcomeFixture(t)
	for i := int64(1); i <= 5; i++ {
		m.members = append(m.members, &wMember{i, fmt.Sprintf("m%d@example.com", i), "form", "active", clock0, "", false})
	}
	sendWelcomes(testBudget(t))
	if len(h.mails) != 3 {
		t.Fatalf("first tick %d mails, want 3", len(h.mails))
	}
	b := testBudget(t)
	b.siteUsed = 2 // the queue's share is already spent
	sendWelcomes(b)
	if len(h.mails) != 4 {
		t.Fatalf("second tick %d mails, want 4", len(h.mails))
	}

	// A rate limit stops the run and leaves the member queued.
	h, m = welcomeFixture(t)
	m.members = []*wMember{{1, "ada@example.com", "form", "active", clock0, "", false}}
	h.hostErr[sdk.FnMailSend] = &sdk.HostError{Code: sdk.ErrRateLimited, Message: "x"}
	sendWelcomes(testBudget(t))
	if m.welcomes[1] != "queued" {
		t.Errorf("rate limited: %v", m.welcomes)
	}
}

// withSignin makes the site address known to a PG test host.
func withSignin(t *testing.T) {
	t.Helper()
	base := callHost
	callHost = func(fn string, args, out any) error {
		if fn == sdk.FnEntitiesGet {
			if a, _ := args.(map[string]string); a["path"] == "/signin" {
				return jsonInto(`{"url":"https://example.org/signin"}`, out)
			}
		}
		return base(fn, args, out)
	}
}

// TestWelcomePG runs the welcome statements on real Postgres.
func TestWelcomePG(t *testing.T) {
	e := openPG(t)
	withSignin(t)
	e.settings = `{"postal_address":"1 Main St"}`
	seed(t, e, `INSERT INTO members (email, status, added_by, confirmed_at) VALUES `+
		`('a@example.com', 'active', 'form', now()), ('old@example.com', 'active', 'form', now() - interval '2 days'), `+
		`('adm@example.com', 'active', 'admin', now()), ('p@example.com', 'pending', 'form', NULL)`)
	sendWelcomes(testBudget(t))
	sendWelcomes(testBudget(t))
	if e.mails != 1 {
		t.Fatalf("%d mails, want 1", e.mails)
	}
	if n := count(t, e, `SELECT count(*) FROM welcomes WHERE state = 'sent'`); n != 1 {
		t.Errorf("%d sent welcomes", n)
	}
	// A welcome code works as a list unsubscribe code.
	if n := count(t, e, `SELECT count(*) FROM members m WHERE m.id IN (SELECT member_id FROM welcomes WHERE code = (SELECT code FROM welcomes))`); n != 1 {
		t.Errorf("welcome code finds %d members", n)
	}
}

func TestWelcomeSubjectBytes(t *testing.T) {
	s := nlSettings{WelcomeSubject: strings.Repeat("歓迎", 100)}
	subject, _, _ := welcomeMail(s, "https://example.org/u")
	if len(subject) > 200 || !utf8.ValidString(subject) || subject == "" {
		t.Errorf("subject %d bytes", len(subject))
	}
}

func TestWelcomeSkipsEnrolStudentOffEveryList(t *testing.T) {
	for _, q := range []string{`m.source <> 'enrol'`, `g.kind = 'list'`, `m.added_by = 'form'`} {
		if !strings.Contains(sqlWelcomeCandidates, q) {
			t.Fatalf("candidate SQL lacks %q", q)
		}
	}
	h, m := welcomeFixture(t)
	m.members = []*wMember{
		{1, "student@example.com", "form", "active", clock0.Add(-time.Minute), "enrol", false},
		{2, "ticked@example.com", "form", "active", clock0.Add(-time.Minute), "enrol", true},
		{3, "signup@example.com", "form", "active", clock0.Add(-time.Minute), "/signin", false},
	}
	sendWelcomes(testBudget(t))
	var to []string
	for _, mail := range h.mails {
		to = append(to, mail["to"].([]any)[0].(string))
	}
	if strings.Join(to, ",") != "ticked@example.com,signup@example.com" {
		t.Errorf("welcomed %v", to)
	}
}
