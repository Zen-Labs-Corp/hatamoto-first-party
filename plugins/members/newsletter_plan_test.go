package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

type irow struct {
	id                                   int64
	entity, state, mode, atPlan, subject string
	started                              any
}

// imodel is the issues table and the rate counters in memory.
type imodel struct {
	rows     []*irow
	counters map[string]int
}

func (m *imodel) live(entity string) *irow {
	for _, r := range m.rows {
		if r.entity == entity && r.state != "cancelled" {
			return r
		}
	}
	return nil
}

func (m *imodel) rules() []sqlRule {
	cancel := func(only func(*irow, []any) bool) dbHandler {
		return func(a []any) (string, int64, error) {
			var n int64
			for _, r := range m.rows {
				if r.state == "planned" && only(r, a) {
					r.state, n = "cancelled", n+1
				}
			}
			return "", n, nil
		}
	}
	return []sqlRule{
		{"INSERT INTO newsletter_meta", okCell("")},
		{"FROM newsletter_meta WHERE key", okCell(`"` + strings.Repeat("cd", 32) + `"`)},
		{"INSERT INTO rate_counters", func(a []any) (string, int64, error) {
			m.counters[a[0].(string)]++
			return fmt.Sprint(m.counters[a[0].(string)]), 1, nil
		}},
		{"INSERT INTO issues", func(a []any) (string, int64, error) {
			if m.live(a[0].(string)) != nil {
				return `[]`, 0, nil
			}
			r := &irow{id: int64(len(m.rows) + 1), entity: a[0].(string), subject: a[1].(string), mode: a[3].(string), state: a[4].(string), atPlan: a[5].(string), started: a[9]}
			m.rows = append(m.rows, r)
			return fmt.Sprintf(`[{"id":%d,"entity_id":%q,"subject":%q,"audience":%s,"mode":%q,"state":%q}]`, r.id, r.entity, r.subject, a[2], r.mode, r.state), 1, nil
		}},
		{"FROM issues WHERE entity_id = $1 AND state <> 'cancelled'", func(a []any) (string, int64, error) {
			if r := m.live(a[0].(string)); r != nil {
				return `"` + r.state + `"`, 0, nil
			}
			return `""`, 0, nil
		}},
		{"SET state = 'started', started_at", cancel(func(r *irow, a []any) bool {
			if r.entity != a[0] {
				return false
			}
			r.state = "started"
			return false
		})},
		{"AND post_status_at_plan IN", cancel(func(r *irow, a []any) bool {
			return r.entity == a[0] && (r.atPlan == "scheduled" || r.atPlan == "published")
		})},
		{"WHERE entity_id = $1 AND state = 'planned'", cancel(func(r *irow, a []any) bool { return r.entity == a[0] })},
		{"FROM members m WHERE", okCell(`{"total":3,"full":2}`)},
	}
}

func planFixture(t *testing.T, status string) (*nlHost, *imodel) {
	t.Helper()
	h := useNLHost(t)
	useClock(t, clock0)
	h.settings = `{"postal_address":"1 Main St"}`
	h.quota = 1200
	h.entities = []map[string]any{composeEntity(status, map[string]any{attrBody: "<p>Hi</p>", attrAccess: "members"})}
	m := &imodel{counters: map[string]int{}}
	interceptDB(t, m.rules()...)
	return h, m
}

var editor = &sdk.HTTPUser{ID: "11111111-1111-1111-1111-111111111111", Role: "editor"}

func TestPlanSend(t *testing.T) {
	_, m := planFixture(t, "published")
	v, code, msg := planIssue(planReq{EntityID: "e1", Mode: "now", Audience: audience{"everyone", ""}}, editor)
	if code != 200 || v.State != "started" || v.Subject != "A title" || v.Total == nil || *v.Total != 3 || *v.Teaser != 1 {
		t.Fatalf("now: %d %q %+v", code, msg, v)
	}
	if m.rows[0].started == nil {
		t.Error("a started issue has no start time")
	}
	// One issue per post: planning again is refused, and so is a new one after it.
	if _, code, msg := planIssue(planReq{EntityID: "e1", Mode: "now", Audience: audience{"everyone", ""}}, editor); code != 409 || msg != "Already sent." {
		t.Errorf("again: %d %q", code, msg)
	}

	_, m = planFixture(t, "scheduled")
	v, code, msg = planIssue(planReq{EntityID: "e1", Mode: "on_publish", Subject: " My\nsubject ", Audience: audience{"list", "weekly"}}, editor)
	if code != 200 || v.State != "planned" || v.Subject != "My subject" || m.rows[0].started != nil {
		t.Fatalf("on_publish: %d %q %+v", code, msg, v)
	}
	if _, code, msg := planIssue(planReq{EntityID: "e1", Mode: "on_publish", Audience: audience{"everyone", ""}}, editor); code != 409 || !strings.Contains(msg, "planned issue") {
		t.Errorf("replan: %d %q", code, msg)
	}
	// Taking it back (mode none) frees the post.
	if _, code, _ := planIssue(planReq{EntityID: "e1", Mode: "none"}, editor); code != 200 || m.rows[0].state != "cancelled" {
		t.Errorf("none: %d %s", code, m.rows[0].state)
	}
	if _, code, _ := planIssue(planReq{EntityID: "e1", Mode: "on_publish", Audience: audience{"everyone", ""}}, editor); code != 200 {
		t.Errorf("plan after taking back: %d", code)
	}

	// Refusals.
	for _, tc := range []struct {
		name, status, mode string
		aud                audience
		want               int
	}{
		{"draft now", "draft", "now", audience{"everyone", ""}, 422},
		{"draft on_publish", "draft", "on_publish", audience{"everyone", ""}, 422},
		{"scheduled now", "scheduled", "now", audience{"everyone", ""}, 422},
		{"published on_publish", "published", "on_publish", audience{"everyone", ""}, 422},
		{"bad audience", "published", "now", audience{"list", "No Slug"}, 400},
		{"bad mode", "published", "later", audience{"everyone", ""}, 400},
	} {
		planFixture(t, tc.status)
		if _, code, msg := planIssue(planReq{EntityID: "e1", Mode: tc.mode, Audience: tc.aud}, editor); code != tc.want || msg == "" {
			t.Errorf("%s: %d %q, want %d", tc.name, code, msg, tc.want)
		}
	}
	h, _ := planFixture(t, "published")
	h.entities = nil
	if _, code, _ := planIssue(planReq{EntityID: "e1", Mode: "now", Audience: audience{"everyone", ""}}, editor); code != 422 {
		t.Errorf("missing post: %d", code)
	}
}

func TestPlanTestSend(t *testing.T) {
	h, m := planFixture(t, "published")
	if code, msg := testSend("e1", "me@example.com", "teaser", editor); code != 200 {
		t.Fatalf("test send: %d %q", code, msg)
	}
	if len(h.mails) != 1 || h.mails[0]["subject"] != "[Test] A title" {
		t.Fatalf("mails %v", h.mails)
	}
	html, _ := h.mails[0]["html"].(string)
	if strings.Contains(html, "/p/members/o/") || strings.Contains(html, "/p/members/c/") || !strings.Contains(html, "/p/members/unsubscribe?t=") {
		t.Errorf("a test mail is tracked or has no unsubscribe link: %.200s", html)
	}
	if len(m.rows) != 0 {
		t.Error("a test send queued an issue")
	}
	// Ten an hour per user: the 11th is refused and sends nothing.
	for i := 2; i <= 10; i++ {
		if code, _ := testSend("e1", "me@example.com", "full", editor); code != 200 {
			t.Fatalf("send %d: %d", i, code)
		}
	}
	if code, _ := testSend("e1", "me@example.com", "full", editor); code != 429 || len(h.mails) != 10 {
		t.Errorf("11th: %d, %d mails", code, len(h.mails))
	}
	// Another user has their own count.
	if code, _ := testSend("e1", "me@example.com", "full", &sdk.HTTPUser{ID: "22222222-2222-2222-2222-222222222222", Role: "editor"}); code != 200 {
		t.Errorf("other user: %d", code)
	}
	for _, bad := range []string{"", "a@example.com, b@example.com", "Name <a@example.com>", "a@b@example.com", "a@example.com\nBcc: x@example.com", "plain"} {
		if code, _ := testSend("e1", bad, "full", &sdk.HTTPUser{ID: "33", Role: "editor"}); code != 400 {
			t.Errorf("address %q: %d", bad, code)
		}
	}
	if code, _ := testSend("e1", "me@example.com", "other", editor); code != 400 {
		t.Errorf("variant: %d", code)
	}
}

// TestOnEntityPublished: the publish event starts the planned issue once; a
// second event (publish can fire again) changes nothing and sends nothing.
func TestOnEntityPublished(t *testing.T) {
	h, m := planFixture(t, "scheduled")
	if _, code, _ := planIssue(planReq{EntityID: "e1", Mode: "on_publish", Audience: audience{"everyone", ""}}, editor); code != 200 {
		t.Fatal(code)
	}
	if err := handleEntityPublished(sdk.EntityEvent{ID: "other", Status: "published"}); err != nil || m.rows[0].state != "planned" {
		t.Fatalf("another post started the issue: %s", m.rows[0].state)
	}
	if err := handleEntityPublished(sdk.EntityEvent{ID: "e1", Status: "published"}); err != nil || m.rows[0].state != "started" {
		t.Fatalf("publish: %v %s", err, m.rows[0].state)
	}
	if err := handleEntityPublished(sdk.EntityEvent{ID: "e1", Status: "published"}); err != nil || m.rows[0].state != "started" {
		t.Fatalf("second publish: %v %s", err, m.rows[0].state)
	}
	if len(h.mails) != 0 || len(h.callsOf(sdk.FnHTTPFetch)) != 0 {
		t.Error("the publish hook sent mail itself")
	}
}

func TestUnpublishCancelsPlanned(t *testing.T) {
	for _, tc := range []struct {
		name string
		fire func() error
		want string
	}{
		{"back to draft", func() error { return handleEntityUpdated(sdk.EntityEvent{ID: "e1", Status: "draft"}) }, "cancelled"},
		{"archived", func() error { return handleEntityUpdated(sdk.EntityEvent{ID: "e1", Status: "archived"}) }, "cancelled"},
		{"edited, still scheduled", func() error { return handleEntityUpdated(sdk.EntityEvent{ID: "e1", Status: "scheduled"}) }, "planned"},
		{"deleted", func() error { return handleEntityDeleted(sdk.EntityEvent{ID: "e1"}) }, "cancelled"},
		{"another post", func() error { return handleEntityDeleted(sdk.EntityEvent{ID: "e2"}) }, "planned"},
	} {
		_, m := planFixture(t, "scheduled")
		if _, code, _ := planIssue(planReq{EntityID: "e1", Mode: "on_publish", Audience: audience{"everyone", ""}}, editor); code != 200 {
			t.Fatal(code)
		}
		if err := tc.fire(); err != nil || m.rows[0].state != tc.want {
			t.Errorf("%s: %v, state %s, want %s", tc.name, err, m.rows[0].state, tc.want)
		}
	}
	// A started issue finishes whatever happens to its post.
	_, m := planFixture(t, "published")
	planIssue(planReq{EntityID: "e1", Mode: "now", Audience: audience{"everyone", ""}}, editor)
	_ = handleEntityUpdated(sdk.EntityEvent{ID: "e1", Status: "draft"})
	_ = handleEntityDeleted(sdk.EntityEvent{ID: "e1"})
	if m.rows[0].state != "started" {
		t.Errorf("started issue became %s", m.rows[0].state)
	}
}

func TestSendBlockedWithoutAddress(t *testing.T) {
	h, m := planFixture(t, "published")
	h.settings = `{"sender_name":"Paper"}`
	_, code, msg := planIssue(planReq{EntityID: "e1", Mode: "now", Audience: audience{"everyone", ""}}, editor)
	if code != 409 || !strings.Contains(msg, "postal address") || len(m.rows) != 0 {
		t.Fatalf("no address: %d %q, %d issues", code, msg, len(m.rows))
	}
	if code, msg := testSend("e1", "me@example.com", "full", editor); code != 409 || len(h.mails) != 0 {
		t.Errorf("test send without address: %d %q, %d mails", code, msg, len(h.mails))
	}
	h.settings = `{"postal_address":"1 Main St"}`
	if _, code, msg := planIssue(planReq{EntityID: "e1", Mode: "now", Audience: audience{"everyone", ""}}, editor); code != 200 {
		t.Fatalf("with an address: %d %q", code, msg)
	}
	// The queue tick holds the same block: with the address gone it sends nothing.
	p := &qprov{claim: 10, batch: 10}
	h2, q := queueFixture(t, 5, p)
	h2.settings = `{}`
	sendTick(newBudget())
	if p.calls != 0 || q.count("sent") != 0 {
		t.Errorf("the tick sent without an address")
	}
}

func TestCancelIssue(t *testing.T) {
	_, m := planFixture(t, "scheduled")
	planIssue(planReq{EntityID: "e1", Mode: "on_publish", Audience: audience{"everyone", ""}}, editor)
	next := callHost
	callHost = func(fn string, args, out any) error {
		var a struct{ SQL string }
		b, _ := json.Marshal(args)
		_ = json.Unmarshal(b, &a)
		if strings.Contains(a.SQL, "SET state = 'cancelled', finished_at = $2::timestamptz WHERE id") {
			n := 0
			if m.rows[0].state == "planned" {
				m.rows[0].state, n = "cancelled", 1
			}
			return jsonInto(fmt.Sprintf(`{"rows_affected":%d}`, n), out)
		}
		if strings.Contains(a.SQL, "FROM issues WHERE id") {
			return jsonInto(`{"rows":[["`+m.rows[0].state+`"]]}`, out)
		}
		return next(fn, args, out)
	}
	if code, _ := cancelIssue(1); code != http.StatusOK || m.rows[0].state != "cancelled" {
		t.Fatalf("cancel: %d", code)
	}
	if code, _ := cancelIssue(1); code != http.StatusOK {
		t.Errorf("cancel twice: %d", code)
	}
	m.rows[0].state = "sending"
	if code, msg := cancelIssue(1); code != http.StatusConflict || msg != "Already sending." {
		t.Errorf("cancel sending: %d %q", code, msg)
	}
	m.rows[0].state = "done"
	if code, msg := cancelIssue(1); code != http.StatusConflict || msg != "Already sent." {
		t.Errorf("cancel done: %d %q", code, msg)
	}
}

// TestOnEntityPublishedPG runs the publish idempotence on real SQL: the partial
// unique index and the conditional update.
func TestOnEntityPublishedPG(t *testing.T) {
	e := pgAudience(t)
	e.settings = `{"postal_address":"1 Main St"}`
	e.entities = []map[string]any{composeEntity("scheduled", map[string]any{attrBody: "<p>Hi</p>", attrAccess: "members"})}
	v, code, msg := planIssue(planReq{EntityID: "e1", Mode: "on_publish", Audience: audience{"list", "weekly"}}, editor)
	if code != 200 || v.State != "planned" || v.Total == nil || *v.Total != 2 {
		t.Fatalf("plan: %d %q %+v", code, msg, v)
	}
	if _, code, _ := planIssue(planReq{EntityID: "e1", Mode: "on_publish", Audience: audience{"everyone", ""}}, editor); code != 409 {
		t.Errorf("second plan: %d", code)
	}
	for range 3 {
		_ = handleEntityPublished(sdk.EntityEvent{ID: "e1", Status: "published"})
	}
	if n := count(t, e, `SELECT count(*) FROM issues WHERE state = 'started' AND started_at IS NOT NULL`); n != 1 {
		t.Errorf("%d started issues, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM sends`); n != 0 {
		t.Errorf("the hook wrote %d sends", n)
	}
	if code, _ := cancelIssue(v.ID); code != 409 {
		t.Errorf("cancel after start: %d", code)
	}
	// Taking back a planned issue frees the post for a new plan.
	e.entities = []map[string]any{composeEntity("scheduled", map[string]any{attrBody: "<p>Hi</p>"})}
	e.entities[0]["id"] = "e2"
	if _, code, _ := planIssue(planReq{EntityID: "e2", Mode: "on_publish", Audience: audience{"everyone", ""}}, editor); code != 200 {
		t.Fatal(code)
	}
	_ = handleEntityUpdated(sdk.EntityEvent{ID: "e2", Status: "draft"})
	if n := count(t, e, `SELECT count(*) FROM issues WHERE entity_id = 'e2' AND state = 'cancelled'`); n != 1 {
		t.Errorf("planned issue not cancelled")
	}
	if _, code, _ := planIssue(planReq{EntityID: "e2", Mode: "on_publish", Audience: audience{"everyone", ""}}, editor); code != 200 {
		t.Errorf("plan after cancel: %d", code)
	}
}

// TestUnpublishKeepsStartedIssue: a draft event takes back only a planned
// issue. One that has started stays, so "Send now" after a re-publish is
// refused instead of mailing the readers a second time.
func TestUnpublishKeepsStartedIssue(t *testing.T) {
	_, m := planFixture(t, "published")
	if _, code, msg := planIssue(planReq{EntityID: "e1", Mode: "now", Audience: audience{"everyone", ""}}, editor); code != 200 {
		t.Fatalf("send: %d %q", code, msg)
	}
	_ = handleEntityUpdated(sdk.EntityEvent{ID: "e1", Status: "draft"})
	_ = handleEntityDeleted(sdk.EntityEvent{ID: "e1"})
	if m.rows[0].state != "started" {
		t.Fatalf("issue became %s", m.rows[0].state)
	}
	if _, code, msg := planIssue(planReq{EntityID: "e1", Mode: "now", Audience: audience{"everyone", ""}}, editor); code != 409 || msg != "Already sent." {
		t.Errorf("send again: %d %q", code, msg)
	}
}

// The [Test] prefix counts toward the 200 bytes the host allows.
func TestPlanTestSendLongSubject(t *testing.T) {
	h, _ := planFixture(t, "published")
	h.entities[0]["name"] = strings.Repeat("日", 66) // 198 bytes: over 200 with the prefix
	if code, msg := testSend("e1", "me@example.com", "full", editor); code != 200 {
		t.Fatalf("test send: %d %q", code, msg)
	}
	if got, _ := h.mails[0]["subject"].(string); len(got) > 200 || !strings.HasPrefix(got, "[Test] 日") {
		t.Errorf("subject %q (%d bytes)", got, len(got))
	}
}
