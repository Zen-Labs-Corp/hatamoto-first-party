package main

import (
	"os"
	"slices"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// eraseRig is a fake host with two members and the erase statements over the
// member model. staged holds the addresses of import_rows.
type eraseRig struct {
	h      *fakeHost
	m      *model
	staged []string
	log    []string // order of the orders and member statements
	orders []any    // arguments of the last orders statement
}

func newEraseRig(t *testing.T) *eraseRig {
	t.Helper()
	h, m := site(t)
	rig := &eraseRig{h: h, m: m, staged: []string{"ada@example.com", "bob@example.com"}}
	for i, email := range []string{"ada@example.com", "bob@example.com"} {
		id := int64(i + 1)
		m.members = append(m.members, &memberRow{ID: id, Email: email, Status: "active", Created: t0, LastActive: t0})
		m.consents = append(m.consents, &consentRow{MemberID: id, Kind: "signup", How: "form"})
		m.tokens = append(m.tokens, &tokenRecord{Hash: email, MemberID: id})
		m.sessions = append(m.sessions, &sessionRecord{Hash: email, MemberID: id})
		m.saved = append(m.saved, &savedRow{MemberID: id, EntityID: "obj_1"})
		m.events = append(m.events, &eventRow{MemberID: id, Kind: "signup"})
		m.segments = append(m.segments, &segmentRow{ID: id, Kind: "label", Slug: "l" + email[:3], Name: "L"})
		m.memberSegs[[2]int64{id, id}] = true
	}
	m.nextID = 2
	h.db[sqlEraseTarget] = func(a []any) (string, int64, error) {
		r := m.member(argInt(a, 0))
		if r == nil {
			return "null", 0, nil
		}
		live := slices.Contains(liveStatuses, m.plans[r.ID].Status)
		for _, c := range m.claims {
			live = live || (c.MemberID == r.ID && c.Status != "canceled" && c.Status != "incomplete_expired")
		}
		return mustJSON(map[string]any{"email": r.Email, "live": live}), 0, nil
	}
	h.db[sqlEraseImportRows] = func(a []any) (string, int64, error) {
		rig.staged = slices.DeleteFunc(rig.staged, func(e string) bool { return e == argStr(a, 0) })
		return "", 0, nil
	}
	h.db[sqlEraseOrders] = func(a []any) (string, int64, error) {
		rig.log = append(rig.log, "orders")
		rig.orders = a
		return "", 0, nil
	}
	h.db[sqlEraseMember] = func(a []any) (string, int64, error) {
		rig.log = append(rig.log, "member")
		m.deleteMember(argInt(a, 0))
		return "", 1, nil
	}
	return rig
}

func (r *eraseRig) erase(t *testing.T, id string, user *sdk.HTTPUser, body string) int {
	t.Helper()
	code, _ := adminPost(t, "/admin/members/{id}/delete", map[string]string{"id": id}, user, body)
	return code
}

func (r *eraseRig) rowsOf(id int64) int {
	n := 0
	for _, c := range r.m.consents {
		n += btoi(c.MemberID == id)
	}
	for _, c := range r.m.tokens {
		n += btoi(c.MemberID == id)
	}
	for _, c := range r.m.sessions {
		n += btoi(c.MemberID == id)
	}
	for _, c := range r.m.saved {
		n += btoi(c.MemberID == id)
	}
	for _, c := range r.m.events {
		n += btoi(c.MemberID == id)
	}
	for k := range r.m.memberSegs {
		n += btoi(k[0] == id)
	}
	return n
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

const eraseOK = `{"confirm":true}`

func TestEraseMember(t *testing.T) {
	t.Run("owner erases the member and their rows", func(t *testing.T) {
		rig := newEraseRig(t)
		rig.m.plans[1] = planState{Tier: "pro", Status: "canceled"}
		if rig.rowsOf(1) != 6 {
			t.Fatalf("seed: %d rows", rig.rowsOf(1))
		}
		if code := rig.erase(t, "1", asOwner, eraseOK); code != 200 {
			t.Fatalf("status %d", code)
		}
		if rig.m.member(1) != nil || rig.rowsOf(1) != 0 {
			t.Errorf("member 1 left behind: %v, %d rows", rig.m.member(1), rig.rowsOf(1))
		}
		if rig.m.member(2) == nil || rig.rowsOf(2) != 6 {
			t.Errorf("member 2 was touched: %d rows", rig.rowsOf(2))
		}
		if !slices.Equal(rig.staged, []string{"bob@example.com"}) {
			t.Errorf("staged rows %v", rig.staged)
		}
		assertNoSecrets(t, rig.h.logs, "ada@example.com")
		for _, c := range rig.h.dbCalls() {
			if strings.Contains(c.sql, "suppressions") {
				t.Errorf("erasure touched suppressions: %.80s", c.sql)
			}
		}
	})
	t.Run("order contact data is blanked before the member goes", func(t *testing.T) {
		rig := newEraseRig(t)
		if code := rig.erase(t, "1", asOwner, eraseOK); code != 200 {
			t.Fatalf("status %d", code)
		}
		if !slices.Equal(rig.log, []string{"orders", "member"}) {
			t.Errorf("statement order %v", rig.log)
		}
	})
	t.Run("an orders failure keeps the member", func(t *testing.T) {
		rig := newEraseRig(t)
		rig.h.db[sqlEraseOrders] = func([]any) (string, int64, error) {
			return "", 0, &sdk.HostError{Code: sdk.ErrInternal, Message: "row ada@example.com"}
		}
		if code := rig.erase(t, "1", asOwner, eraseOK); code != 503 || rig.m.member(1) == nil {
			t.Errorf("status %d", code)
		}
		assertNoSecrets(t, rig.h.logs, "ada@example.com")
	})
	t.Run("a live subscription or claim is refused", func(t *testing.T) {
		for _, status := range liveStatuses {
			rig := newEraseRig(t)
			rig.m.plans[1] = planState{Tier: "pro", Status: status}
			if code := rig.erase(t, "1", asOwner, eraseOK); code != 409 {
				t.Errorf("%s: status %d", status, code)
			}
			if rig.m.member(1) == nil || len(rig.staged) != 2 {
				t.Errorf("%s: something was deleted", status)
			}
		}
		rig := newEraseRig(t)
		rig.m.claims = append(rig.m.claims, &claimRow{ID: 1, MemberID: 1, Status: "active"})
		if code := rig.erase(t, "1", asOwner, eraseOK); code != 409 || rig.m.member(1) == nil {
			t.Errorf("live claim: status %d", code)
		}
	})
	t.Run("ended plans and comps are allowed", func(t *testing.T) {
		rig := newEraseRig(t)
		rig.m.plans[1] = planState{Tier: "pro", Status: "canceled"}
		rig.m.claims = append(rig.m.claims, &claimRow{ID: 1, MemberID: 1, Status: "canceled"})
		if code := rig.erase(t, "1", asOwner, eraseOK); code != 200 {
			t.Errorf("canceled: %d", code)
		}
		rig.m.members[0].CompTier = "pro"
		if code := rig.erase(t, "2", asOwner, eraseOK); code != 200 {
			t.Errorf("comp only: %d", code)
		}
	})
	t.Run("only the owner", func(t *testing.T) {
		rig := newEraseRig(t)
		for _, u := range []*sdk.HTTPUser{asEditor, asViewer, nil} {
			if code := rig.erase(t, "1", u, eraseOK); code != 403 {
				t.Errorf("%v: %d", u, code)
			}
		}
		if len(rig.h.dbCalls()) != 0 || rig.m.member(1) == nil {
			t.Error("a refused request reached the database")
		}
	})
	t.Run("bad requests", func(t *testing.T) {
		rig := newEraseRig(t)
		if code := rig.erase(t, "99", asOwner, eraseOK); code != 404 {
			t.Errorf("unknown id: %d", code)
		}
		if code := rig.erase(t, "x", asOwner, eraseOK); code != 400 {
			t.Errorf("bad id: %d", code)
		}
		if code := rig.erase(t, "1", asOwner, `{"confirm":false}`); code != 400 {
			t.Errorf("no confirm: %d", code)
		}
		res := do(sdk.HTTPRequest{Method: "POST", Pattern: "/admin/members/{id}/delete", PathValues: map[string]string{"id": "1"}, User: asOwner,
			Body: eraseOK, Headers: map[string]string{"content-type": "text/plain"}})
		if res.Status != 415 {
			t.Errorf("text/plain: %d", res.Status)
		}
		if rig.m.member(1) == nil {
			t.Error("a bad request deleted the member")
		}
	})
	t.Run("a repeat is a 404 and deletes nothing", func(t *testing.T) {
		rig := newEraseRig(t)
		if code := rig.erase(t, "1", asOwner, eraseOK); code != 200 {
			t.Fatalf("first: %d", code)
		}
		before := len(rig.h.calls)
		if code := rig.erase(t, "1", asOwner, eraseOK); code != 404 {
			t.Errorf("repeat: %d", code)
		}
		for _, c := range rig.h.calls[before:] {
			if strings.HasPrefix(c.sql, "DELETE") {
				t.Errorf("repeat issued %.60s", c.sql)
			}
		}
	})
	t.Run("a staging failure keeps the member", func(t *testing.T) {
		rig := newEraseRig(t)
		rig.h.db[sqlEraseImportRows] = func([]any) (string, int64, error) {
			return "", 0, &sdk.HostError{Code: sdk.ErrInternal, Message: "row ada@example.com"}
		}
		if code := rig.erase(t, "1", asOwner, eraseOK); code != 503 {
			t.Errorf("status %d", code)
		}
		if rig.m.member(1) == nil || rig.rowsOf(1) != 6 {
			t.Error("the member went before the staging rows")
		}
		assertNoSecrets(t, rig.h.logs, "ada@example.com")
	})
	t.Run("statements pass the SQL guard", func(t *testing.T) {
		for _, q := range []string{sqlEraseTarget, sqlEraseImportRows, sqlEraseMember} {
			assertGuardWords(t, q)
		}
	})
}

func TestEraseOrdersByAddress(t *testing.T) {
	rig := newEraseRig(t)
	if code := rig.erase(t, "1", asOwner, eraseOK); code != 200 {
		t.Fatalf("status %d", code)
	}
	if len(rig.orders) != 2 || argInt(rig.orders, 0) != 1 || argStr(rig.orders, 1) != "ada@example.com" {
		t.Errorf("orders statement args %v", rig.orders)
	}
	if !strings.Contains(sqlEraseOrders, "lower(email) = lower($2::text)") || strings.Contains(strings.ToLower(sqlEraseOrders), "like") {
		t.Errorf("orders are matched on the exact lower-cased address: %s", sqlEraseOrders)
	}
}

// The three directory tables go with the member: every one of their member
// foreign keys cascades.
func TestEraseCascadesDirectory(t *testing.T) {
	raw, err := os.ReadFile("migrations/012_directory.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(string(raw), "-- +goose Down")
	for _, table := range []string{"listings", "listing_values", "listing_consents"} {
		_, rest, ok := strings.Cut(up, "CREATE TABLE "+table+" (")
		if !ok {
			t.Fatalf("no table %s", table)
		}
		def, _, _ := strings.Cut(rest, ");")
		if !strings.Contains(def, "REFERENCES members(id) ON DELETE CASCADE") {
			t.Errorf("%s does not cascade from members", table)
		}
	}
}

// The people tables go with the payer (every member foreign key cascades, the
// answers and consents cascade from the person) and the audit log keeps no link.
func TestEraseCascadesPeople(t *testing.T) {
	raw, err := os.ReadFile("migrations/018_people.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(string(raw), "-- +goose Down")
	for table, link := range map[string]string{
		"people":          "member_id bigint NOT NULL REFERENCES members(id) ON DELETE CASCADE",
		"person_answers":  "member_id bigint NOT NULL REFERENCES members(id) ON DELETE CASCADE",
		"consents_people": "person_id bigint NOT NULL REFERENCES people(id) ON DELETE CASCADE",
	} {
		_, rest, ok := strings.Cut(up, "CREATE TABLE "+table+" (")
		if !ok {
			t.Fatalf("no table %s", table)
		}
		def, _, _ := strings.Cut(rest, ");")
		if !strings.Contains(def, link) {
			t.Errorf("%s does not cascade", table)
		}
	}
	_, rest, _ := strings.Cut(up, "CREATE TABLE seal_opens (")
	def, _, _ := strings.Cut(rest, ");")
	if strings.Contains(def, "REFERENCES") {
		t.Error("seal_opens must outlive the member: no foreign key")
	}
}

func TestEraseRemovesPeopleKeepsAuditLog(t *testing.T) {
	rig := newEraseRig(t)
	rig.m.plans[1] = planState{Tier: "pro", Status: "canceled"}
	id, err := addPerson(1, "Sam", nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	_ = saveAnswer(1, &id, "school", "North", "")
	_ = saveAnswer(1, nil, "doctor", "North", "")
	_ = saveConsent(1, id, "photo", true, 0)
	keep, _ := addPerson(2, "Rae", nil, nil, false)
	rig.m.sealOpens = []sealOpenRow{{UserID: "u-owner", PersonID: id, Field: "medical", Action: "open", At: t0}}
	if code := rig.erase(t, "1", asOwner, eraseOK); code != 200 {
		t.Fatalf("status %d", code)
	}
	if len(rig.m.people) != 1 || rig.m.people[0].ID != keep || len(rig.m.answers) != 0 || len(rig.m.peopleConsents) != 0 {
		t.Errorf("people %d answers %d consents %d", len(rig.m.people), len(rig.m.answers), len(rig.m.peopleConsents))
	}
	if len(rig.m.sealOpens) != 1 {
		t.Errorf("the audit log lost its rows: %+v", rig.m.sealOpens)
	}
}
