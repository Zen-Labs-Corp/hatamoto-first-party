package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// qprov is a provider that answers at once. Each call advances the test clock
// by step, on the offset clock when off is set.
type qprov struct {
	claim, batch int
	step         time.Duration
	off          *time.Duration
	clock        *time.Time
	outcome      string // "" = sent
	reason       string
	sent         []string // codes handed to the provider, in order
	html         []string // rendered html handed to the provider
	calls        int
	windows      []int // rendered bytes handed to chunk, per window
	callsAt      []int // calls made when each window arrived
}

func (p *qprov) name() string  { return "fake" }
func (p *qprov) maxClaim() int { return p.claim }

func (p *qprov) chunk(msgs []outMsg) [][]outMsg {
	bytes := 0
	for _, m := range msgs {
		bytes += len(m.HTML) + len(m.Text)
	}
	p.windows, p.callsAt = append(p.windows, bytes), append(p.callsAt, p.calls)
	var out [][]outMsg
	for len(msgs) > 0 {
		n := min(p.batch, len(msgs))
		out = append(out, msgs[:n])
		msgs = msgs[n:]
	}
	return out
}

func (p *qprov) send(batch []outMsg, _ *budget) []sendResult {
	p.calls++
	if p.off != nil {
		*p.off += p.step
	} else if p.clock != nil {
		*p.clock = p.clock.Add(p.step)
	}
	out := make([]sendResult, len(batch))
	for i, m := range batch {
		p.sent = append(p.sent, m.Code)
		p.html = append(p.html, m.HTML)
		out[i] = sendResult{SendID: m.SendID, Outcome: outSent, MessageID: "m-" + m.Code}
		if p.outcome != "" {
			out[i] = sendResult{SendID: m.SendID, Outcome: p.outcome, Reason: p.reason}
		}
	}
	return out
}

func uniq(s []string) map[string]bool {
	m := map[string]bool{}
	for _, x := range s {
		m[x] = true
	}
	return m
}

// qrow and qmodel are the send queue in memory: just enough of the SQL of
// newsletter_queue.go to run the tick without a database.
type qrow struct {
	id       int64
	state    string
	lease    time.Time
	next     time.Time
	attempts int
	reason   string
	msg      string
	checks   int
	created  time.Time // created_at; zero is recent
	check    time.Time // checkAfter; zero means no look-up is pending
}

type qmodel struct {
	rows       []*qrow
	issueState string
	block      string // issues.blocked_reason
	starts     int    // planned issues started
	access     string // issues.access, frozen on the first tick
	links      map[int]string
	provider   string // issues.provider
}

func newQModel(n int) *qmodel {
	m := &qmodel{issueState: "sending", links: map[int]string{}, provider: "site"}
	for i := 1; i <= n; i++ {
		m.rows = append(m.rows, &qrow{id: int64(i), state: "queued"})
	}
	return m
}

func (m *qmodel) count(state string) int {
	n := 0
	for _, r := range m.rows {
		if r.state == state {
			n++
		}
	}
	return n
}

// checking reports an unknown row that waits for a provider look-up.
func (m *qmodel) checking() bool {
	for _, r := range m.rows {
		if r.state == "unknown" && !r.check.IsZero() {
			return true
		}
	}
	return false
}

func (m *qmodel) states() string {
	var out []string
	for _, s := range []string{"queued", "sending", "sent", "failed", "suppressed", "unknown", "cancelled"} {
		if n := m.count(s); n > 0 {
			out = append(out, fmt.Sprintf("%s=%d", s, n))
		}
	}
	return strings.Join(out, " ")
}

func (m *qmodel) accessJSON() string {
	if m.access == "" {
		return "null"
	}
	return `"` + m.access + `"`
}

func qTime(v any) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, v.(string))
	return t
}

func (m *qmodel) rules() []sqlRule {
	return []sqlRule{
		// The provider's template cleanup: the issue (id 1) is over when it is done.
		{"jsonb_array_elements_text($1::jsonb) x\nWHERE NOT EXISTS", func(a []any) (string, int64, error) {
			if m.issueState == "done" || m.issueState == "stopped" || m.issueState == "cancelled" {
				return a[0].(string), 1, nil
			}
			return "[]", 1, nil
		}},
		{"INSERT INTO newsletter_meta", okCell("")},
		{"FROM newsletter_meta WHERE key", okCell(`"` + strings.Repeat("ab", 32) + `"`)},
		{"state = 'unknown', reason = 'lease_expired'", func(a []any) (string, int64, error) {
			var n int64
			for _, r := range m.rows {
				if r.state == "sending" && r.lease.Before(qTime(a[0])) {
					r.state, r.reason, n = "unknown", "lease_expired", n+1
				}
			}
			return "", n, nil
		}},
		{"FROM issues WHERE state = 'planned'", func([]any) (string, int64, error) {
			if m.issueState == "planned" {
				return `[{"id":1,"entity_id":"e1","subject":"Hello","audience":{"kind":"everyone"},"mode":"on_publish","state":"planned","provider":"` + m.provider + `","fanout_after":"","blocked_reason":"","access":null}]`, 0, nil
			}
			return `[]`, 0, nil
		}},
		{"FROM issues WHERE state IN", func([]any) (string, int64, error) {
			if m.issueState != "started" && m.issueState != "sending" {
				return `[]`, 0, nil
			}
			return `[{"id":1,"entity_id":"e1","subject":"Hello","audience":{"kind":"everyone"},"mode":"now","state":"` + m.issueState + `","provider":"` + m.provider + `","fanout_after":"","blocked_reason":"` + m.block + `","access":` + m.accessJSON() + `}]`, 0, nil
		}},
		{"FOR UPDATE SKIP LOCKED", func(a []any) (string, int64, error) {
			now, lease, limit := qTime(a[0]), qTime(a[1]), int(a[2].(float64))
			var out []string
			for _, r := range m.rows {
				if len(out) == limit {
					break
				}
				if r.state == "queued" && !r.next.After(now) && !r.lease.After(now) {
					r.lease = lease
					out = append(out, fmt.Sprintf(`{"id":%d,"issue_id":1,"code":"%032x","variant":"full","attempts":%d,"email":"m%d@example.com","status":"active","consent_at":null}`, r.id, r.id, r.attempts, r.id))
				}
			}
			return "[" + strings.Join(out, ",") + "]", 0, nil
		}},
		{"FROM suppressions", okCell(`[]`)},
		{"SET state = 'sending', lease_until", func(a []any) (string, int64, error) {
			var want []int64
			_ = json.Unmarshal([]byte(a[0].(string)), &want)
			got := []int64{}
			for _, id := range want {
				if r := m.rows[id-1]; r.state == "queued" {
					r.state, r.lease = "sending", qTime(a[1])
					got = append(got, id)
				}
			}
			b, _ := json.Marshal(got)
			return string(b), 0, nil
		}},
		{"SET check_after = $1", func(a []any) (string, int64, error) {
			var n int64
			if m.issueState != "sending" || m.provider != "postmark" {
				return "", 0, nil
			}
			for _, r := range m.rows {
				if r.state == "unknown" && r.check.IsZero() && r.reason != "unchecked" && (r.created.IsZero() || r.created.After(qTime(a[1]))) {
					r.check, n = qTime(a[0]), n+1
				}
			}
			return "", n, nil
		}},
		{"t.check_after <= $1::timestamptz", func(a []any) (string, int64, error) {
			var out []string
			if m.issueState == "sending" {
				for _, r := range m.rows {
					if len(out) < int(a[1].(float64)) && r.state == "unknown" && !r.check.IsZero() && !r.check.After(qTime(a[0])) {
						out = append(out, fmt.Sprintf(`{"id":%d,"code":"%032x","email":"m%d@example.com","reason":%q,"attempts":%d,"checks":%d}`,
							r.id, r.id, r.id, r.reason, r.attempts, r.checks))
					}
				}
			}
			return "[" + strings.Join(out, ",") + "]", 0, nil
		}},
		{"AS x(i bigint, st text, r text, p text, a int, k int, c text)", func(a []any) (string, int64, error) {
			var ups []checkUpdate
			_ = json.Unmarshal([]byte(a[0].(string)), &ups)
			for _, u := range ups {
				r := m.rows[u.ID-1]
				if r.state != "unknown" {
					continue
				}
				r.state, r.reason, r.lease = u.State, u.Why, time.Time{}
				if u.Msg != "" {
					r.msg = u.Msg
				}
				r.attempts += u.Tries
				r.checks += u.Checks
				r.check = time.Time{}
				if u.After != "" {
					r.check = qTime(u.After)
				}
				if u.State == "queued" {
					r.next = qTime(a[1])
				}
			}
			return "", int64(len(ups)), nil
		}},
		{"SET reason = 'unchecked'", func([]any) (string, int64, error) {
			var n int64
			for _, r := range m.rows {
				if r.state == "unknown" && !r.check.IsZero() {
					r.reason, r.check, n = "unchecked", time.Time{}, n+1
				}
			}
			return "", n, nil
		}},
		{"FROM jsonb_to_recordset", func(a []any) (string, int64, error) {
			var ups []update
			_ = json.Unmarshal([]byte(a[0].(string)), &ups)
			for _, u := range ups {
				r := m.rows[u.ID-1]
				if r.state != a[1].(string) {
					continue
				}
				r.state, r.reason, r.msg, r.lease = u.State, u.Why, u.Msg, time.Time{}
				r.attempts += u.Tries
				if u.Next != "" {
					r.next = qTime(u.Next)
				}
			}
			return "", int64(len(ups)), nil
		}},
		{"SET lease_until = '-infinity'::timestamptz WHERE id IN", func(a []any) (string, int64, error) {
			var want []int64
			_ = json.Unmarshal([]byte(a[0].(string)), &want)
			for _, id := range want {
				if r := m.rows[id-1]; r.state == "queued" {
					r.lease = time.Time{}
				}
			}
			return "", int64(len(want)), nil
		}},
		{"SET state = 'started', started_at", func([]any) (string, int64, error) {
			if m.issueState != "planned" {
				return "", 0, nil
			}
			m.issueState, m.starts = "started", m.starts+1
			return "", 1, nil
		}},
		{"SET access = ", func(a []any) (string, int64, error) {
			if m.access == "" {
				_ = json.Unmarshal([]byte(a[1].(string)), &m.access)
			}
			return "", 1, nil
		}},
		{"INSERT INTO issue_links", func(a []any) (string, int64, error) {
			var ls []struct {
				I int    `json:"i"`
				P string `json:"p"`
			}
			_ = json.Unmarshal([]byte(a[1].(string)), &ls)
			for _, l := range ls {
				if _, ok := m.links[l.I]; !ok {
					m.links[l.I] = l.P
				}
			}
			return "", int64(len(ls)), nil
		}},
		{"FROM issue_links WHERE issue_id", func([]any) (string, int64, error) {
			var out []map[string]any
			for i, p := range m.links {
				out = append(out, map[string]any{"i": i, "p": p})
			}
			b, _ := json.Marshal(out)
			return string(b), 0, nil
		}},
		{"SET blocked_reason", func(a []any) (string, int64, error) { m.block = a[1].(string); return "", 1, nil }},
		{"UPDATE issues SET state = CASE", func([]any) (string, int64, error) {
			if m.issueState != "started" && m.issueState != "sending" {
				return "", 0, nil
			}
			m.issueState = "cancelled"
			if m.count("sent")+m.count("sending")+m.count("unknown") > 0 {
				m.issueState = "stopped"
			}
			for _, r := range m.rows {
				if r.state == "queued" {
					r.state, r.reason = "cancelled", "stopped"
				}
			}
			return "", 0, nil
		}},
		{"WHERE id = $1::bigint AND state = 'cancelled' AND finished_at", func([]any) (string, int64, error) {
			if m.issueState != "cancelled" || m.count("sent")+m.count("sending")+m.count("unknown") == 0 {
				return "", 0, nil
			}
			m.issueState = "stopped"
			return "", 1, nil
		}},
		{"SELECT state FROM issues WHERE id", func([]any) (string, int64, error) { return `"` + m.issueState + `"`, 0, nil }},
		{"UPDATE issues SET state = 'done'", func([]any) (string, int64, error) {
			if m.issueState == "sending" && m.count("queued")+m.count("sending") == 0 && !m.checking() {
				m.issueState = "done"
			}
			return "", 0, nil
		}},
	}
}

// queueFixture installs the model, the host, a post and settings that allow
// sending, and the provider.
func queueFixture(t *testing.T, n int, p *qprov) (*nlHost, *qmodel) {
	t.Helper()
	h := useNLHost(t)
	clock := useClock(t, clock0)
	p.clock = clock
	h.settings = `{"postal_address":"1 Main St"}`
	h.entities = []map[string]any{composeEntity("published", map[string]any{attrBody: "<p>Hi</p>"})}
	m := newQModel(n)
	interceptDB(t, m.rules()...)
	providerFn = func(nlSettings) (provider, error) { return p, nil }
	t.Cleanup(func() { providerFn = pickProvider })
	return h, m
}

// TestQueueResume: a tick that runs out of budget after three sends leaves the
// rest queued; the next tick sends them; every row is sent exactly once.
func TestQueueResume(t *testing.T) {
	p := &qprov{claim: 10, batch: 1, step: 2500 * time.Millisecond}
	_, m := queueFixture(t, 10, p)
	sendTick(newBudget())
	if got := m.states(); got != "queued=7 sent=3" {
		t.Fatalf("after tick 1: %s", got)
	}
	p.step = 0
	sendTick(newBudget())
	if got := m.states(); got != "sent=10" || m.issueState != "done" {
		t.Fatalf("after tick 2: %s, issue %s", got, m.issueState)
	}
	if len(p.sent) != 10 || len(uniq(p.sent)) != 10 {
		t.Fatalf("%d messages, %d distinct", len(p.sent), len(uniq(p.sent)))
	}
}

// TestQueueIdempotent: a finished issue makes no call; a row left sending past
// its lease is unknown and never sent (ISC-10); an unknown outcome stays unknown.
func TestQueueIdempotent(t *testing.T) {
	p := &qprov{claim: 10, batch: 10}
	_, m := queueFixture(t, 4, p)
	m.rows[0].state, m.rows[0].lease = "sending", clock0.Add(-time.Minute)
	sendTick(newBudget())
	if got := m.states(); got != "sent=3 unknown=1" || m.issueState != "done" {
		t.Fatalf("after tick: %s, issue %s", got, m.issueState)
	}
	calls := p.calls
	for range 3 {
		sendTick(newBudget())
	}
	if p.calls != calls || len(p.sent) != 3 {
		t.Fatalf("the provider was called again: %d calls, %d messages", p.calls, len(p.sent))
	}

	// The provider cannot say whether it took the message: unknown, once.
	p2 := &qprov{claim: 10, batch: 10, outcome: outUnknown, reason: "timeout"}
	_, m2 := queueFixture(t, 3, p2)
	sendTick(newBudget())
	sendTick(newBudget())
	if got := m2.states(); got != "unknown=3" || p2.calls != 1 {
		t.Fatalf("unknown outcome: %s after %d calls", got, p2.calls)
	}
}

// TestQueueRetry: a transient failure waits for its backoff and gives up after
// the fifth attempt; being refused for now (budget, quota) costs no attempt.
func TestQueueRetry(t *testing.T) {
	p := &qprov{claim: 10, batch: 10, outcome: outRetry, reason: "http_503"}
	_, m := queueFixture(t, 1, p)
	for i, wait := range []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour} {
		sendTick(newBudget())
		r := m.rows[0]
		if r.state != "queued" || r.attempts != i+1 || !r.next.Equal(p.clock.Add(wait)) {
			t.Fatalf("attempt %d: %s attempts %d next %v", i+1, r.state, r.attempts, r.next.Sub(*p.clock))
		}
		sendTick(newBudget()) // not due yet
		if p.calls != i+1 {
			t.Fatalf("sent before the backoff ended: %d calls", p.calls)
		}
		*p.clock = r.next
	}
	sendTick(newBudget())
	if r := m.rows[0]; r.state != "failed" || r.reason != "gave_up_http_503" || m.issueState != "done" {
		t.Fatalf("final: %s %s, issue %s", r.state, r.reason, m.issueState)
	}

	p3 := &qprov{claim: 10, batch: 10, outcome: outRetry, reason: "rate_limited"}
	_, m3 := queueFixture(t, 1, p3)
	for range 8 {
		sendTick(newBudget())
	}
	if r := m3.rows[0]; r.state != "queued" || r.attempts != 0 {
		t.Fatalf("rate limited: %s attempts %d", r.state, r.attempts)
	}
}

// TestQueueRefusedIssues: a post Members may not read pauses the issue (nothing
// is sent, nothing is cancelled); a missing postal address sends nothing and
// cancels nothing.
func TestQueueRefusedIssues(t *testing.T) {
	p := &qprov{claim: 10, batch: 10}
	h, m := queueFixture(t, 5, p)
	h.entities[0]["body_withheld"] = true
	h.entities[0]["attributes"] = map[string]any{attrBody: "<p>x</p>", attrAccess: "paid"}
	sendTick(newBudget())
	if m.issueState != "sending" || m.count("queued") != 5 || p.calls != 0 || m.block != pausedReason {
		t.Fatalf("withheld: issue %s, %s, %d calls, block %q", m.issueState, m.states(), p.calls, m.block)
	}

	p2 := &qprov{claim: 10, batch: 10}
	h2, m2 := queueFixture(t, 5, p2)
	h2.settings = `{}`
	sendTick(newBudget())
	if m2.issueState != "sending" || p2.calls != 0 || m2.count("queued") != 5 {
		t.Fatalf("blocked: issue %s, %s, %d calls", m2.issueState, m2.states(), p2.calls)
	}
	assertNoSecrets(t, h2.logs)
}

// TestQueueDrains20k: 20,000 queued rows drain in the ticks the claim
// arithmetic gives: ceil(N / (claim * maxCallsPerTick)). It asserts the tick
// count, never wall time.
func TestQueueDrains20k(t *testing.T) {
	const n, claim = 20000, 50
	p := &qprov{claim: claim, batch: claim}
	_, m := queueFixture(t, n, p)
	ticks := 0
	for m.count("queued") > 0 && ticks < 100 {
		sendTick(newBudget())
		ticks++
	}
	want := (n + claim*maxCallsPerTick - 1) / (claim * maxCallsPerTick)
	if ticks != want {
		t.Errorf("%d ticks, want %d", ticks, want)
	}
	if m.count("sent") != n || len(uniq(p.sent)) != n || m.issueState != "done" {
		t.Errorf("%d sent, %d distinct, issue %s", m.count("sent"), len(uniq(p.sent)), m.issueState)
	}
}

// TestQueueRendersOneWindowAtATime: a large post is rendered, sent and dropped
// a window at a time, never for the whole claim before the first send (the
// plugin runs in 16 MiB).
func TestQueueRendersOneWindowAtATime(t *testing.T) {
	p := &qprov{claim: 100, batch: 1}
	h, m := queueFixture(t, 100, p)
	h.entities = []map[string]any{composeEntity("published", map[string]any{
		attrBody: "<p>" + strings.Repeat("word ", 8000) + "</p>",
	})}
	sendTick(newBudget())
	if m.count("sent") != 100 {
		t.Fatalf("%s", m.states())
	}
	if len(p.windows) < 34 {
		t.Fatalf("%d windows for 100 large messages", len(p.windows))
	}
	for i, w := range p.windows {
		// One message is about 85 KiB; a window ends once it passes renderWindow.
		if w > renderWindow+100<<10 {
			t.Errorf("window %d holds %d bytes", i, w)
		}
		if i > 0 && p.callsAt[i] == p.callsAt[i-1] {
			t.Errorf("window %d rendered before window %d was sent", i, i-1)
		}
	}
}

const pmQueueSettings = `{"postal_address":"1 Main St","sender_email":"news@example.com","email_provider":"postmark","postmark_token":"t","postmark_stream":"broadcast"}`

// TestQueuePostmark20kStaysSmall: 20,000 rows through the real Postmark adapter
// all end sent, and no request body passes the batch cap.
func TestQueuePostmark20kStaysSmall(t *testing.T) {
	h, m := queueFixture(t, 20000, &qprov{claim: 1, batch: 1})
	providerFn = pickProvider
	h.settings = pmQueueSettings
	h.entities = []map[string]any{composeEntity("published", map[string]any{
		attrBody: "<p>" + strings.Repeat("word ", 400) + "</p>",
	})}
	h.answer = answerPM
	ticks := 0
	for m.count("queued") > 0 && ticks < 20 {
		sendTick(newBudget())
		ticks++
	}
	if m.count("sent") != 20000 || m.count("unknown") != 0 || m.count("sending") != 0 || m.issueState != "done" {
		t.Fatalf("%s, issue %s", m.states(), m.issueState)
	}
	posted := 0
	for i, r := range h.reqs {
		if len(r.Body) > 192<<10 {
			t.Fatalf("request %d body is %d bytes", i, len(r.Body))
		}
		switch r.URL {
		case pmURL:
			var in []pmMsg
			if err := json.Unmarshal([]byte(r.Body), &in); err != nil {
				t.Fatal(err)
			}
			posted += len(in)
		case pmTplURL:
			var in struct{ Messages []pmTplMsg }
			if err := json.Unmarshal([]byte(r.Body), &in); err != nil {
				t.Fatal(err)
			}
			posted += len(in.Messages)
		}
	}
	if posted != 20000 {
		t.Fatalf("%d messages posted", posted)
	}
}

// TestQueuePostmarkOutageStaysQueued is a regression guard (it also holds
// before the 192 KiB cap): a 503 from Postmark leaves every row queued, none
// sending or unknown, and the next tick after the backoff sends them all.
func TestQueuePostmarkOutageStaysQueued(t *testing.T) {
	p := &qprov{claim: 1, batch: 1}
	h, m := queueFixture(t, 600, p)
	providerFn = pickProvider
	h.settings = pmQueueSettings
	h.answer = func(fetchReq) fetchResp { return fetchResp{Status: 503} }
	sendTick(newBudget())
	if got := m.states(); got != "queued=600" {
		t.Fatalf("after outage: %s", got)
	}
	tried := 0
	for _, r := range m.rows {
		switch r.attempts {
		case 0:
		case 1:
			tried++
			if !r.next.Equal(p.clock.Add(time.Minute)) {
				t.Fatalf("row %d next %v", r.id, r.next.Sub(*p.clock))
			}
		default:
			t.Fatalf("row %d has %d attempts", r.id, r.attempts)
		}
	}
	if tried == 0 {
		t.Fatal("no row was attempted")
	}
	h.answer = answerPM
	*p.clock = p.clock.Add(2 * time.Minute)
	for ticks := 0; m.count("queued") > 0 && ticks < 20; ticks++ {
		sendTick(newBudget())
	}
	if got := m.states(); got != "sent=600" {
		t.Fatalf("after recovery: %s", got)
	}
}

// TestQueueAccountErrors: an answer about the account (a refused key, an
// unverified sender) stops the tick after one call, leaves every row queued at
// no attempt cost and sets a block reason; a later good answer clears it.
func TestQueueAccountErrors(t *testing.T) {
	const base = `{"postal_address":"1 Main St","sender_email":"news@example.com",`
	cases := []struct {
		name, settings string
		resp           fetchResp
		want           string
	}{
		{"postmark 401", base + `"email_provider":"postmark","postmark_token":"t","postmark_stream":"broadcast"}`, fetchResp{Status: 401}, accountDenied},
		{"postmark 422 token", base + `"email_provider":"postmark","postmark_token":"t","postmark_stream":"broadcast"}`, fetchResp{Status: 422, Body: `{"ErrorCode":10}`}, accountDenied},
		{"postmark 422 sender", base + `"email_provider":"postmark","postmark_token":"t","postmark_stream":"broadcast"}`, fetchResp{Status: 422, Body: `{"ErrorCode":400}`}, senderUnverified},
		{"postmark 422 pending approval", base + `"email_provider":"postmark","postmark_token":"t","postmark_stream":"broadcast"}`, fetchResp{Status: 422, Body: `{"ErrorCode":412}`}, accountPending},
		{"postmark row pending approval", base + `"email_provider":"postmark","postmark_token":"t","postmark_stream":"broadcast"}`, fetchResp{Status: 200, Body: `[{"ErrorCode":412},{"ErrorCode":412},{"ErrorCode":412}]`}, accountPending},
		{"postmark row sender", base + `"email_provider":"postmark","postmark_token":"t","postmark_stream":"broadcast"}`, fetchResp{Status: 200, Body: `[{"ErrorCode":401},{"ErrorCode":401},{"ErrorCode":401}]`}, senderUnverified},
		{"ses 403", base + `"email_provider":"ses","ses_region":"us-east-1","ses_access_key_id":"k","ses_secret_key":"s"}`, fetchResp{Status: 403}, accountDenied},
		{"ses 400 sender", base + `"email_provider":"ses","ses_region":"us-east-1","ses_access_key_id":"k","ses_secret_key":"s"}`,
			fetchResp{Status: 400, Body: `{"__type":"MessageRejected","message":"Email address is not verified."}`}, senderUnverified},
		{"mailgun 401", base + `"email_provider":"mailgun","mailgun_key":"k","mailgun_domain":"mg.example.com","mailgun_region":"us"}`, fetchResp{Status: 401}, accountDenied},
		{"mailgun 400 sandbox", base + `"email_provider":"mailgun","mailgun_key":"k","mailgun_domain":"mg.example.com","mailgun_region":"us"}`,
			fetchResp{Status: 400, Body: `{"message":"Sandbox subdomains are for test purposes only."}`}, senderUnverified},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, m := queueFixture(t, 3, &qprov{claim: 10, batch: 10})
			providerFn = pickProvider
			h.settings = tc.settings
			h.answer = func(fetchReq) fetchResp { return tc.resp }
			sendTick(newBudget())
			sends := 0
			for _, r := range h.reqs {
				if !strings.Contains(r.URL, "/templates") {
					sends++
				}
			}
			if sends != 1 {
				t.Fatalf("%d send requests, want the tick to stop after 1", sends)
			}
			if got := m.states(); got != "queued=3" || m.block != tc.want {
				t.Fatalf("rows %s, block %q", got, m.block)
			}
			for _, r := range m.rows {
				if r.attempts != 0 {
					t.Fatalf("row %d cost %d attempts", r.id, r.attempts)
				}
			}
			// The account is fixed: the rows go out and the reason clears. (The
			// canned answer above said every template exists: forget that.)
			clear(h.kv)
			h.answer = func(r fetchReq) fetchResp {
				if strings.Contains(r.URL, "postmarkapp") {
					return answerPM(r)
				}
				return fetchResp{Status: 200, Body: `{"id":"x"}`}
			}
			sendTick(newBudget())
			if got := m.states(); got != "sent=3" || m.block != "" {
				t.Fatalf("after fix: rows %s, block %q", got, m.block)
			}
		})
	}
}

// TestQueueStartsPlannedWhenPublished: a "send when published" issue whose
// publish event was dropped is started by the tick once its post is published,
// and only once.
func TestQueueStartsPlannedWhenPublished(t *testing.T) {
	p := &qprov{claim: 10, batch: 10}
	h, m := queueFixture(t, 3, p)
	m.issueState = "planned"
	h.entities[0]["status"] = "scheduled"
	sendTick(newBudget())
	if m.issueState != "planned" || m.starts != 0 {
		t.Fatalf("started before the post was published: %s", m.issueState)
	}
	h.entities[0]["status"] = "published" // no entity.published hook call
	sendTick(newBudget())
	if m.issueState != "started" || m.starts != 1 {
		t.Fatalf("after publish: issue %s, %d starts", m.issueState, m.starts)
	}
	// The fan-out has run; a late publish event and the next tick find nothing to start.
	m.issueState = "sending"
	_ = handleEntityPublished(sdk.EntityEvent{ID: "e1", Status: "published"})
	sendTick(newBudget())
	if m.starts != 1 || p.calls == 0 {
		t.Errorf("started %d times, %d sends", m.starts, p.calls)
	}
}

// TestQueueUnpublishMidSend: a started issue whose post goes back to a draft is
// paused, never cancelled; it resumes when the post is published again and
// sends only to the rows that were not sent.
func TestQueueUnpublishMidSend(t *testing.T) {
	p := &qprov{claim: 10, batch: 10}
	h, m := queueFixture(t, 5, p)
	m.rows[0].state, m.rows[1].state = "sent", "sent"
	h.entities[0]["status"] = "draft"
	sendTick(newBudget())
	if m.issueState != "sending" || m.count("queued") != 3 || p.calls != 0 || m.block != pausedReason {
		t.Fatalf("unpublished: issue %s, %s, %d calls, block %q", m.issueState, m.states(), p.calls, m.block)
	}
	h.entities[0]["status"] = "published"
	sendTick(newBudget())
	if m.issueState != "done" || m.states() != "sent=5" || len(p.sent) != 3 || len(uniq(p.sent)) != 3 || m.block != "" {
		t.Fatalf("republished: issue %s, %s, %d messages, block %q", m.issueState, m.states(), len(p.sent), m.block)
	}
}

// TestQueueStopPausedIssue: a paused issue whose post is gone is stopped by the
// owner; its queued rows are dropped unsent, the sent ones stay, the post stays
// taken (stopped), and later ticks send nothing.
func TestQueueStopPausedIssue(t *testing.T) {
	p := &qprov{claim: 10, batch: 10}
	h, m := queueFixture(t, 5, p)
	m.rows[0].state, m.rows[1].state = "sent", "sent"
	h.entities[0]["status"] = "draft"
	sendTick(newBudget())
	if code, msg := stopIssue(1); code != 200 {
		t.Fatalf("stop: %d %s", code, msg)
	}
	if m.issueState != "stopped" || m.states() != "sent=2 cancelled=3" {
		t.Fatalf("after stop: issue %s, %s", m.issueState, m.states())
	}
	h.entities[0]["status"] = "published"
	sendTick(newBudget())
	if p.calls != 0 || m.states() != "sent=2 cancelled=3" {
		t.Fatalf("after republish: %d calls, %s", p.calls, m.states())
	}
	// Nothing was received: the issue is cancelled and the post is free.
	_, m2 := queueFixture(t, 3, &qprov{claim: 10, batch: 10})
	if code, _ := stopIssue(1); code != 200 || m2.issueState != "cancelled" || m2.states() != "cancelled=3" {
		t.Fatalf("zero sent: %d, issue %s, %s", code, m2.issueState, m2.states())
	}
}

// TestQueueFreezesAccessAndLinks: what the first tick saw is kept. A post made
// paid mid-send pauses the issue instead of mailing its body to free members; a
// link added or moved mid-send keeps the click target the first tick stored.
func TestQueueFreezesAccessAndLinks(t *testing.T) {
	post := func(access, body string) map[string]any {
		return composeEntity("published", map[string]any{attrBody: body, attrAccess: access})
	}
	p := &qprov{claim: 2, batch: 2, step: 7 * time.Second}
	h, m := queueFixture(t, 6, p)
	h.entities = []map[string]any{post("members", `<p><a href="/a">A</a> <a href="/b">B</a></p>`)}
	sendTick(newBudget())
	if m.access != "members|" || len(p.sent) != 2 {
		t.Fatalf("first tick: access %q, %d sent", m.access, len(p.sent))
	}
	sent := len(p.sent)
	p.step = 0

	h.entities = []map[string]any{post("paid", `<p><a href="/a">A</a> <a href="/b">B</a></p>`)}
	sendTick(newBudget())
	if len(p.sent) != sent || m.block != accessChangedReason {
		t.Fatalf("paid mid-send: %d messages after %d, block %q", len(p.sent), sent, m.block)
	}

	// Back to members, with a new first link: /b still points at index 1.
	h.entities = []map[string]any{post("members", `<p><a href="/new">New</a> <a href="/a">A</a> <a href="/b">B</a></p>`)}
	sendTick(newBudget())
	if len(p.sent) == sent {
		t.Fatalf("nothing sent after the level was restored")
	}
	last := p.html[len(p.html)-1]
	href := func(text string) string {
		return regexp.MustCompile(`href="([^"]*)"[^>]*>` + text + `<`).FindStringSubmatch(last)[1]
	}
	if got := href("B"); !strings.Contains(got, "?l=1") {
		t.Errorf("B points at %s, want click index 1", got)
	}
	if got := href("A"); !strings.Contains(got, "?l=0") {
		t.Errorf("A points at %s, want click index 0", got)
	}
	if got := href("New"); got != "https://example.org/new" {
		t.Errorf("a link added mid-send is %s, want it plain", got)
	}
}
