package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// dbHandler answers one db call: the single jsonb cell a db.query yields, the
// rows_affected of a db.exec, or an error.
type dbHandler func(args []any) (cell string, n int64, err error)

// call is one recorded host call, its arguments as the host would see them
// (a JSON round trip).
type call struct {
	fn   string
	sql  string
	args []any
	raw  map[string]any
}

// fakeHost fakes the host API. db.query and db.exec are answered by the
// handler keyed by the exact SQL text; an unknown statement fails the test.
type fakeHost struct {
	t        *testing.T
	calls    []call // every host call
	db       map[string]dbHandler
	settings string
	siteInfo string // site.info answer; default an empty title
	mails    []map[string]any
	logs     []string
	sealOff  bool               // data.seal and data.open answer unavailable
	seals    []sdk.DataSealArgs // every data.seal call
	entities []map[string]any
	media    []map[string]any                // media library items
	quota    int                             // mail recipients per hour the permissions call reports; 0 = none
	hostErr  map[string]error                // fails every call of that function
	mailErr  func(args map[string]any) error // fails a mail.send call by its arguments
	signErr  error                           // fails a media.sign call
	kv       map[string]string               // key-value store
	kvTTL    map[string]float64              // ttl_seconds of each key set
	dbCap    bool                            // db.query answers no rows over 1 MiB of HTML-escaped JSON
}

func newFakeHost(t *testing.T) *fakeHost {
	h := &fakeHost{
		t: t, settings: "{}", db: map[string]dbHandler{},
		hostErr: map[string]error{}, kv: map[string]string{}, kvTTL: map[string]float64{},
	}
	// Every entity event reads the podcast show and deletes the entry's item;
	// the defaults say: no podcast content yet. Podcast tests replace them.
	h.db[sqlPodcastShow] = func([]any) (string, int64, error) {
		return `{"content_type":"episode","show_type":"episodic"}`, 0, nil
	}
	h.db[sqlPodcastItemDelete] = func([]any) (string, int64, error) { return "", 0, nil }
	resetPodcastCaches()
	orig := callHost
	t.Cleanup(func() { callHost = orig; resetPodcastCaches() })
	callHost = h.handle
	return h
}

func (h *fakeHost) handle(fn string, args, out any) error {
	var a map[string]any
	b, _ := json.Marshal(args)
	_ = json.Unmarshal(b, &a)
	sql, _ := a["sql"].(string)
	ar, _ := a["args"].([]any)
	h.calls = append(h.calls, call{fn: fn, sql: sql, args: ar, raw: a})
	if err := h.hostErr[fn]; err != nil {
		return err
	}
	switch fn {
	case sdk.FnSiteInfo:
		return jsonInto(cmp.Or(h.siteInfo, `{"title":""}`), out)
	case sdk.FnSettingsGet:
		return jsonInto(h.settings, out)
	case sdk.FnKVGet:
		k, _ := a["key"].(string)
		v, found := h.kv[k]
		return jsonInto(mustJSON(map[string]any{"found": found, "value": v}), out)
	case sdk.FnKVSet:
		k, _ := a["key"].(string)
		v, _ := a["value"].(string)
		h.kv[k] = v
		h.kvTTL[k], _ = a["ttl_seconds"].(float64)
		return nil
	case sdk.FnKVDelete:
		k, _ := a["key"].(string)
		delete(h.kv, k)
		return nil
	case sdk.FnDataSeal, sdk.FnDataOpen:
		if sa, ok := args.(sdk.DataSealArgs); ok {
			h.seals = append(h.seals, sa)
		}
		return fakeSeal(fn, args, out, h.sealOff)
	case sdk.FnLog:
		msg, _ := a["message"].(string)
		h.logs = append(h.logs, msg)
		return nil
	case sdk.FnMailSend:
		if h.mailErr != nil {
			if err := h.mailErr(a); err != nil {
				return err
			}
		}
		h.mails = append(h.mails, a)
		return nil
	case "permissions":
		if h.quota == 0 {
			return jsonInto(`{"granted":[],"requested":[]}`, out)
		}
		return jsonInto(fmt.Sprintf(`{"granted":["mail.send"],"requested":["mail.send"],"mail":{"recipients_per_hour":%d}}`, h.quota), out)
	case sdk.FnEntitiesGet:
		for _, e := range h.entities {
			if p, ok := a["path"].(string); ok && e["path"] == p {
				return jsonInto(mustJSON(e), out)
			}
			if id, ok := a["id"].(string); ok && e["id"] == id {
				return jsonInto(mustJSON(e), out)
			}
			if sl, ok := a["slug"].(string); ok && e["slug"] == sl && e["schema_slug"] == a["schema_slug"] {
				return jsonInto(mustJSON(e), out)
			}
		}
		return &sdk.HostError{Code: sdk.ErrNotFound, Message: "no such entry"}
	case sdk.FnMediaList:
		search, _ := a["search"].(string)
		items := []map[string]any{}
		for _, m := range h.media {
			if name, _ := m["filename"].(string); strings.Contains(name, search) {
				items = append(items, m)
			}
		}
		return jsonInto(mustJSON(map[string]any{"items": items}), out)
	case sdk.FnMediaSign:
		if h.signErr != nil {
			return h.signErr
		}
		sa, _ := args.(sdk.MediaSignArgs)
		links := []sdk.MediaLink{}
		for _, id := range sa.IDs {
			priv := false
			for _, m := range h.media {
				if m["id"] == id && m["public_url"] == nil {
					priv = true
				}
			}
			if !priv {
				return &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "not a private item"}
			}
			links = append(links, sdk.MediaLink{ID: id, URL: "/-/pm/tok-" + id, ExpiresAt: "2030-01-01T00:00:00Z"})
		}
		return jsonInto(mustJSON(links), out)
	case sdk.FnMediaGet:
		for _, m := range h.media {
			if m["id"] == a["id"] {
				return jsonInto(mustJSON(m), out)
			}
		}
		return &sdk.HostError{Code: sdk.ErrNotFound, Message: "no such file"}
	case sdk.FnDBQuery, sdk.FnDBExec:
		assertGuardWords(h.t, sql)
		fnHandler, ok := h.db[sql]
		if !ok {
			h.t.Errorf("unexpected SQL: %.120q", sql)
			return &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "unexpected SQL"}
		}
		cell, n, err := fnHandler(ar)
		if err != nil {
			return err
		}
		if out == nil {
			return nil
		}
		if fn == sdk.FnDBExec {
			return jsonInto(fmt.Sprintf(`{"rows_affected":%d}`, n), out)
		}
		if fn == sdk.FnDBQuery && h.dbCap {
			// Core marshals with HTML escaping and drops every row of a
			// result over 1 MiB.
			var v any
			_ = json.Unmarshal([]byte(cell), &v)
			var buf bytes.Buffer
			_ = json.NewEncoder(&buf).Encode([][]any{{v}})
			if buf.Len() > 1<<20 {
				return jsonInto(`{"rows":[]}`, out)
			}
		}
		return jsonInto(`{"rows":[[`+cell+`]]}`, out)
	}
	h.t.Errorf("unexpected host call %q", fn)
	return nil
}

func jsonInto(raw string, out any) error { return json.Unmarshal([]byte(raw), out) }

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// callsOf returns the recorded calls of one host function.
func (h *fakeHost) callsOf(fn string) []call {
	var out []call
	for _, c := range h.calls {
		if c.fn == fn {
			out = append(out, c)
		}
	}
	return out
}

// dbCalls returns the recorded db.query and db.exec calls.
func (h *fakeHost) dbCalls() []call {
	return append(h.callsOf(sdk.FnDBQuery), h.callsOf(sdk.FnDBExec)...)
}

// useClock fixes the plugin clock and returns a pointer the test may advance.
func useClock(t *testing.T, start time.Time) *time.Time {
	t.Helper()
	cur := start
	orig := now
	now = func() time.Time { return cur }
	t.Cleanup(func() { now = orig })
	return &cur
}

// guardWords are refused by core's SQL guard anywhere in a statement.
var guardWords = map[string]bool{
	"public": true, "set_config": true, "current_setting": true, "copy": true,
	"information_schema": true, "session_user": true,
}

var guardWord = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)

// assertGuardWords fails when sql holds a word the host's SQL guard refuses.
func assertGuardWords(t *testing.T, sql string) {
	t.Helper()
	for _, w := range guardWord.FindAllString(strings.ToLower(sql), -1) {
		if guardWords[w] || strings.HasPrefix(w, "pg_") || strings.HasPrefix(w, "dblink") {
			t.Errorf("SQL holds the refused word %q: %.80q", w, sql)
		}
	}
}

// assertNoSecrets fails when a log line holds an address marker or one of the
// secrets (tokens, cookie values).
func assertNoSecrets(t *testing.T, logs []string, secrets ...string) {
	t.Helper()
	for _, line := range logs {
		if strings.Contains(line, "@") {
			t.Errorf("log line holds an address: %q", line)
		}
		for _, s := range secrets {
			if s != "" && strings.Contains(line, s) {
				t.Errorf("log line holds a secret: %q", line)
			}
		}
	}
}

// The in-memory model behind the store SQL. Time decisions are Go's (the
// handlers only apply the arguments), so tests drive them with useClock.

type memberRow struct {
	ID                                         int64
	Email, Name, Note, Status, Source, AddedBy string
	Created, LastActive                        time.Time
	Confirmed, CompUntil                       *time.Time
	CompTier, CheckoutRef                      string
	Address                                    bool // fulfilment and delivery_address are set
}

type consentRow struct {
	MemberID                     int64
	Kind, TextVersion, Page, How string
	Confirmed                    bool
	Created                      time.Time
	ConfirmedAt                  *time.Time
}

type tokenRecord struct {
	Hash, Purpose, From string
	MemberID, Claim     int64
	Created             time.Time
	Used                *time.Time
}

type sessionRecord struct {
	Hash, CSRF             string
	MemberID               int64
	Created, Expires, Slid time.Time
}

type eventRow struct {
	MemberID  int64
	Kind, Ref string
	Created   time.Time
}

type segmentRow struct {
	ID               int64
	Kind, Slug, Name string
	Description      string
	DefaultOn        bool
}

type savedRow struct {
	MemberID int64
	EntityID string
	Created  time.Time
}

type model struct {
	segments   []*segmentRow
	memberSegs map[[2]int64]bool // (member, segment)
	saved      []*savedRow
	members    []*memberRow
	consents   []*consentRow
	tokens     []*tokenRecord
	sessions   []*sessionRecord
	events     []*eventRow
	counters   map[[2]string]int // (key, window start)
	plans      map[int64]planState
	prices     map[string]string // tiers table: Stripe price id -> tier slug
	claims     []*claimRow
	subs       map[int64]string     // subscription id a member row holds
	tiers      map[string]string    // slug -> name, for the Members tab label
	stripeSeen map[string]time.Time // stripe_events: event id -> received at
	enrolments []*pruneEnrolRow
	orders     []*pruneOrderRow
	certs      []*pruneCertRow
	nextID     int64

	people         []*personRow
	answers        []*answerRow
	peopleConsents map[[2]string]*personConsentRow // (person id, kind)
	nextPerN       int64
	tierSlugs      map[int64]string // tier id -> slug, for the People list
	sealOpens      []sealOpenRow
}

// personRow, answerRow and personConsentRow are the people tables; the sealed
// columns hold the sealed text the host returned.
type personRow struct {
	ID, MemberID                   int64
	TierID                         *int64
	Name                           string
	DOB                            *string
	IsPayer                        bool
	EmergencySealed, MedicalSealed string
	UpdatedAt                      time.Time
}

type answerRow struct {
	MemberID int64
	PersonID *int64
	Key      string
	Value    *string
	Sealed   string
}

// sealOpenRow is a seal_opens row.
type sealOpenRow struct {
	UserID, Field, Action string
	PersonID              int64
	At                    time.Time
}

type personConsentRow struct {
	PersonID int64
	Kind     string
	Granted  bool
	Version  int
	GivenAt  time.Time
	GivenBy  int64
}

// pruneEnrolRow, pruneOrderRow and pruneCertRow are the course rows the prune rules read.
type pruneEnrolRow struct {
	MemberID int64
	EndsAt   *time.Time
	Revoked  bool
}
type pruneOrderRow struct {
	ID, MemberID int64 // MemberID 0 is NULL
	Email, Name  string
	At           time.Time // coalesce(paid_at, created_at)
	Unpaid       bool      // paid_at IS NULL and status open or expired
	HasSession   bool      // stripe_session_id IS NOT NULL; an open order with one is not pruned early
}
type pruneCertRow struct {
	MemberID int64
	IssuedAt time.Time // zero: issued now
}

func argStr(a []any, i int) string { s, _ := a[i].(string); return s }
func argInt(a []any, i int) int64  { f, _ := a[i].(float64); return int64(f) }
func argBool(a []any, i int) bool  { b, _ := a[i].(bool); return b }
func argTime(a []any, i int) time.Time {
	t, err := time.Parse(time.RFC3339Nano, argStr(a, i))
	if err != nil {
		panic("bad time argument: " + err.Error())
	}
	return t
}

func (m *model) member(id int64) *memberRow {
	for _, r := range m.members {
		if r.ID == id {
			return r
		}
	}
	return nil
}

func (m *model) byEmail(email string) *memberRow {
	for _, r := range m.members {
		if r.Email == email {
			return r
		}
	}
	return nil
}

func memberCell(rows ...*memberRow) string {
	out := []map[string]any{}
	for _, r := range rows {
		out = append(out, map[string]any{"id": r.ID, "email": r.Email, "name": r.Name, "status": r.Status,
			"source": r.Source, "created_at": r.Created.UTC().Format(time.RFC3339Nano)})
	}
	return mustJSON(out)
}

// useModel installs handlers for the store statements and returns the model.
func (h *fakeHost) useModel() *model {
	m := &model{memberSegs: map[[2]int64]bool{}, counters: map[[2]string]int{}, plans: map[int64]planState{}, subs: map[int64]string{}, tiers: map[string]string{}, stripeSeen: map[string]time.Time{}}
	h.useSavedModel(m)
	h.useAdminModel(m)
	h.usePruneModel(m)
	h.useClaimModel(m)
	h.usePeopleModel(m)
	h.db[sqlPlanOf] = func(a []any) (string, int64, error) { return mustJSON(m.plans[argInt(a, 0)]), 0, nil }
	// Every tier slug a payment names has a row, unless a test answers otherwise.
	h.db[sqlTierBySlug] = func(a []any) (string, int64, error) {
		return mustJSON([]tier{{ID: 1, Slug: argStr(a, 0), Name: argStr(a, 0)}}), 0, nil
	}
	// Without the private feed fixture the install key is unavailable, so the
	// account page leaves its feed block out.
	h.db[sqlKeyInsert] = func([]any) (string, int64, error) {
		return "", 0, &sdk.HostError{Code: sdk.ErrInternal, Message: "no key in this fixture"}
	}
	h.db[sqlCounterBump] = func(a []any) (string, int64, error) {
		k := [2]string{argStr(a, 0), argStr(a, 1)}
		m.counters[k]++
		return fmt.Sprint(m.counters[k]), 0, nil
	}
	h.db[sqlMemberByEmail] = func(a []any) (string, int64, error) {
		if r := m.byEmail(argStr(a, 0)); r != nil {
			return memberCell(r), 0, nil
		}
		return "[]", 0, nil
	}
	h.db[sqlInsertPending] = func(a []any) (string, int64, error) {
		if m.byEmail(argStr(a, 0)) != nil {
			return "[]", 0, nil
		}
		m.nextID++
		t := argTime(a, 3)
		r := &memberRow{ID: m.nextID, Email: argStr(a, 0), Status: argStr(a, 1), Source: argStr(a, 2), AddedBy: "form", Created: t, LastActive: t, CheckoutRef: argStr(a, 4)}
		if r.Status == "active" {
			r.Confirmed = &t
			m.joinDefaultLists(r.ID)
		}
		m.members = append(m.members, r)
		return memberCell(r), 1, nil
	}
	h.db[sqlCheckoutOwner] = func(a []any) (string, int64, error) {
		r := m.member(argInt(a, 0))
		return fmt.Sprint(r != nil && r.CheckoutRef != "" && r.CheckoutRef == argStr(a, 1)), 0, nil
	}
	h.db[sqlInsertConsent] = func(a []any) (string, int64, error) {
		c := &consentRow{MemberID: argInt(a, 0), Kind: argStr(a, 1), TextVersion: argStr(a, 2), Page: argStr(a, 3),
			How: argStr(a, 4), Confirmed: argBool(a, 5), Created: argTime(a, 6)}
		if c.Confirmed {
			t := c.Created
			c.ConfirmedAt = &t
		}
		m.consents = append(m.consents, c)
		return "null", 1, nil
	}
	h.db[sqlInsertToken] = func(a []any) (string, int64, error) {
		m.tokens = append(m.tokens, &tokenRecord{Hash: argStr(a, 0), MemberID: argInt(a, 1), Purpose: argStr(a, 2), From: argStr(a, 3), Created: argTime(a, 4), Claim: argInt(a, 5)})
		return "null", 1, nil
	}
	h.db[sqlTakeToken] = func(a []any) (string, int64, error) {
		for _, tk := range m.tokens {
			if tk.Hash == argStr(a, 0) && tk.Used == nil {
				t := argTime(a, 1)
				tk.Used = &t
				return mustJSON([]map[string]any{{"member_id": tk.MemberID, "purpose": tk.Purpose, "from_path": tk.From, "claim_id": tk.Claim,
					"created_at": tk.Created.UTC().Format(time.RFC3339Nano)}}), 1, nil
			}
		}
		return "[]", 0, nil
	}
	h.db[sqlConfirmMember] = func(a []any) (string, int64, error) {
		r := m.member(argInt(a, 0))
		if r == nil || r.Status != "pending" {
			return "null", 0, nil
		}
		t := argTime(a, 1)
		r.Status, r.Confirmed, r.LastActive = "active", &t, t
		for _, c := range m.consents {
			if c.MemberID == r.ID && c.Kind == "signup" && !c.Confirmed {
				c.Confirmed, c.ConfirmedAt = true, &t
			}
		}
		m.joinDefaultLists(r.ID)
		return "null", 1, nil
	}
	h.db[sqlInsertSession] = func(a []any) (string, int64, error) {
		m.sessions = append(m.sessions, &sessionRecord{Hash: argStr(a, 0), MemberID: argInt(a, 1), CSRF: argStr(a, 2),
			Created: argTime(a, 3), Expires: argTime(a, 4), Slid: argTime(a, 3)})
		return "null", 1, nil
	}
	h.db[sqlSessionByHash] = func(a []any) (string, int64, error) {
		for _, s := range m.sessions {
			if s.Hash == argStr(a, 0) && s.Expires.After(argTime(a, 1)) {
				r := m.member(s.MemberID)
				if r == nil {
					break
				}
				return mustJSON([]map[string]any{{"member_id": s.MemberID, "email": r.Email, "status": r.Status, "csrf": s.CSRF,
					"expires_at": s.Expires.UTC().Format(time.RFC3339Nano), "slid_at": s.Slid.UTC().Format(time.RFC3339Nano)}}), 0, nil
			}
		}
		return "[]", 0, nil
	}
	h.db[sqlSessionInfo] = func(a []any) (string, int64, error) {
		r := m.member(argInt(a, 0))
		if r == nil {
			return "null", 0, nil
		}
		n := 0
		for _, s := range m.saved {
			if s.MemberID == r.ID {
				n++
			}
		}
		return mustJSON(map[string]any{"name": r.Name, "saved": n}), 0, nil
	}
	h.db[sqlSlideSession] = func(a []any) (string, int64, error) {
		for _, s := range m.sessions {
			if s.Hash == argStr(a, 0) {
				s.Expires, s.Slid = argTime(a, 1), argTime(a, 2)
				return "null", 1, nil
			}
		}
		return "null", 0, nil
	}
	h.db[sqlConfirmEnrolWish] = func(a []any) (string, int64, error) {
		id, at := argInt(a, 0), argTime(a, 1)
		n := 0
		for _, c := range m.consents {
			if c.MemberID == id && c.Kind == "signup" && c.How == "enrol" && !c.Confirmed && !m.chosenAfter(c) {
				c.Confirmed, c.ConfirmedAt = true, &at
				n++
			}
		}
		if n > 0 {
			m.joinDefaultLists(id)
		}
		return "null", int64(n), nil
	}
	h.db[sqlReleaseCheckout] = func(a []any) (string, int64, error) {
		r := m.member(argInt(a, 0))
		if r == nil || r.CheckoutRef == "" {
			return "null", 0, nil
		}
		r.CheckoutRef = ""
		before := len(m.sessions)
		m.sessions = slices.DeleteFunc(m.sessions, func(s *sessionRecord) bool { return s.MemberID == r.ID })
		return "null", int64(before - len(m.sessions)), nil
	}
	h.db[sqlDeleteSession] = func(a []any) (string, int64, error) {
		var keep []*sessionRecord
		for _, s := range m.sessions {
			if s.Hash != argStr(a, 0) {
				keep = append(keep, s)
			}
		}
		n := int64(len(m.sessions) - len(keep))
		m.sessions = keep
		return "null", n, nil
	}
	h.db[sqlTouchMember] = func(a []any) (string, int64, error) {
		if r := m.member(argInt(a, 0)); r != nil {
			r.LastActive = argTime(a, 1)
		}
		return "null", 1, nil
	}
	h.db[sqlInsertEvent] = func(a []any) (string, int64, error) {
		m.events = append(m.events, &eventRow{MemberID: argInt(a, 0), Kind: argStr(a, 1), Ref: argStr(a, 2), Created: argTime(a, 3)})
		return "null", 1, nil
	}
	return m
}

func (m *model) segmentsOf(memberID int64, kind string) []*segmentRow {
	var out []*segmentRow
	for _, g := range m.segments {
		if g.Kind == kind && m.memberSegs[[2]int64{memberID, g.ID}] {
			out = append(out, g)
		}
	}
	return out
}

// joinDefaultLists mirrors the SQL that puts a member who just became active on the default_on lists.
func (m *model) joinDefaultLists(memberID int64) {
	for _, g := range m.segments {
		if g.Kind == "list" && g.DefaultOn {
			m.memberSegs[[2]int64{memberID, g.ID}] = true
		}
	}
}

func rfc(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// useSavedModel installs the handlers of saved posts, list preferences and the
// data export.
func (h *fakeHost) useSavedModel(m *model) {
	h.db[sqlListsForMember] = func(a []any) (string, int64, error) {
		out := []map[string]any{}
		for _, g := range m.segments {
			if g.Kind == "list" {
				out = append(out, map[string]any{"slug": g.Slug, "name": g.Name, "description": g.Description, "on": m.memberSegs[[2]int64{argInt(a, 0), g.ID}]})
			}
		}
		return mustJSON(out), 0, nil
	}
	h.db[sqlSavedIDs] = func(a []any) (string, int64, error) {
		var rows []*savedRow
		for _, r := range m.saved {
			if r.MemberID == argInt(a, 0) {
				rows = append(rows, r)
			}
		}
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].Created.After(rows[j].Created) })
		ids := []string{}
		for _, r := range rows {
			ids = append(ids, r.EntityID)
		}
		if len(ids) > 50 {
			ids = ids[:50]
		}
		return mustJSON(ids), 0, nil
	}
	h.db[sqlSave] = func(a []any) (string, int64, error) {
		for _, r := range m.saved {
			if r.MemberID == argInt(a, 0) && r.EntityID == argStr(a, 1) {
				return "null", 0, nil
			}
		}
		m.saved = append(m.saved, &savedRow{MemberID: argInt(a, 0), EntityID: argStr(a, 1), Created: argTime(a, 2)})
		return "null", 1, nil
	}
	h.db[sqlUnsave] = func(a []any) (string, int64, error) {
		var keep []*savedRow
		for _, r := range m.saved {
			if !(r.MemberID == argInt(a, 0) && r.EntityID == argStr(a, 1)) {
				keep = append(keep, r)
			}
		}
		n := int64(len(m.saved) - len(keep))
		m.saved = keep
		return "null", n, nil
	}
	slugSet := func(a []any) map[string]bool {
		var slugs []string
		_ = json.Unmarshal([]byte(argStr(a, 1)), &slugs)
		set := map[string]bool{}
		for _, s := range slugs {
			set[s] = true
		}
		return set
	}
	h.db[sqlPrefsRemove] = func(a []any) (string, int64, error) {
		set := slugSet(a)
		var n int64
		for _, g := range m.segments {
			k := [2]int64{argInt(a, 0), g.ID}
			if g.Kind == "list" && !set[g.Slug] && m.memberSegs[k] {
				delete(m.memberSegs, k)
				n++
			}
		}
		return "null", n, nil
	}
	h.db[sqlPrefsAdd] = func(a []any) (string, int64, error) {
		set := slugSet(a)
		var n int64
		for _, g := range m.segments {
			k := [2]int64{argInt(a, 0), g.ID}
			if g.Kind == "list" && set[g.Slug] && !m.memberSegs[k] {
				m.memberSegs[k] = true
				n++
			}
		}
		return "null", n, nil
	}
	h.db[sqlExportMe] = func(a []any) (string, int64, error) {
		id := argInt(a, 0)
		r := m.member(id)
		if r == nil {
			return "null", 0, nil
		}
		doc := map[string]any{"member": map[string]any{"email": r.Email, "name": r.Name, "status": r.Status, "source": r.Source,
			"created_at": rfc(r.Created), "last_active_at": rfc(r.LastActive)}}
		consents, lists, labels, saved, events := []any{}, []string{}, []string{}, []any{}, []any{}
		for _, c := range m.consents {
			if c.MemberID == id {
				consents = append(consents, map[string]any{"kind": c.Kind, "text_version": c.TextVersion, "page": c.Page, "how": c.How,
					"confirmed": c.Confirmed, "created_at": rfc(c.Created)})
			}
		}
		for _, g := range m.segmentsOf(id, "list") {
			lists = append(lists, g.Slug)
		}
		for _, g := range m.segmentsOf(id, "label") {
			labels = append(labels, g.Name)
		}
		for _, s := range m.saved {
			if s.MemberID == id {
				saved = append(saved, map[string]any{"entity_id": s.EntityID, "created_at": rfc(s.Created)})
			}
		}
		for _, e := range m.events {
			if e.MemberID == id {
				events = append(events, map[string]any{"kind": e.Kind, "ref": e.Ref, "created_at": rfc(e.Created)})
			}
		}
		doc["consents"], doc["lists"], doc["labels"], doc["saved"], doc["events"] = consents, lists, labels, saved, events
		for _, k := range []string{"enrolments", "progress", "orders", "certificates"} {
			doc[k] = []any{}
		}
		// The member's own people: plain columns, sealed values as markers.
		people, answers, pconsents := []any{}, []any{}, []any{}
		for _, pr := range m.people {
			if pr.MemberID != id {
				continue
			}
			people = append(people, map[string]any{"id": pr.ID, "name": pr.Name, "date_of_birth": pr.DOB, "is_payer": pr.IsPayer,
				"has_emergency_contact": pr.EmergencySealed != "", "has_medical_notes": pr.MedicalSealed != ""})
			for k, c := range m.peopleConsents {
				if k[0] == fmt.Sprint(pr.ID) {
					pconsents = append(pconsents, map[string]any{"person_id": pr.ID, "kind": c.Kind, "granted": c.Granted, "version": c.Version})
				}
			}
		}
		for _, an := range m.answers {
			if an.MemberID != id {
				continue
			}
			row := map[string]any{"person_id": an.PersonID, "field_key": an.Key}
			if an.Value != nil {
				row["value"] = *an.Value
			} else {
				row["sealed"] = true
			}
			answers = append(answers, row)
		}
		doc["people"], doc["person_answers"], doc["consents_people"] = people, answers, pconsents
		return mustJSON(doc), 0, nil
	}
	h.db[sqlLoggedOwnSealed] = func(a []any) (string, int64, error) {
		id := argInt(a, 0)
		type sp struct {
			ID        int64   `json:"id"`
			Emergency *string `json:"emergency"`
			Medical   *string `json:"medical"`
		}
		type sa struct {
			PersonID *int64 `json:"person_id"`
			Key      string `json:"key"`
			Sealed   string `json:"sealed"`
		}
		out := struct {
			People  []sp `json:"people"`
			Answers []sa `json:"answers"`
		}{[]sp{}, []sa{}}
		logged := func(person int64, field string) {
			m.sealOpens = append(m.sealOpens, sealOpenRow{UserID: argStr(a, 1), PersonID: person, Field: field, Action: "export", At: argTime(a, 2)})
		}
		for _, pr := range m.people {
			if pr.MemberID != id {
				continue
			}
			row := sp{ID: pr.ID}
			has := false
			if pr.EmergencySealed != "" {
				row.Emergency, has = &pr.EmergencySealed, true
			}
			if pr.MedicalSealed != "" {
				row.Medical, has = &pr.MedicalSealed, true
			}
			for _, an := range m.answers {
				has = has || (an.PersonID != nil && *an.PersonID == pr.ID && an.Sealed != "")
			}
			if has {
				logged(pr.ID, "all")
			}
			out.People = append(out.People, row)
		}
		payer := false
		for _, an := range m.answers {
			if an.MemberID == id && an.Sealed != "" {
				out.Answers = append(out.Answers, sa{an.PersonID, an.Key, an.Sealed})
				payer = payer || an.PersonID == nil
			}
		}
		if payer {
			logged(0, "payer")
		}
		return mustJSON(out), 0, nil
	}
}

func sdkGet(pattern string, cookies map[string]string) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: "GET", Path: pattern, Pattern: pattern, Cookies: cookies}
}

// useAdminModel installs the handlers of the admin statements.
func (h *fakeHost) useAdminModel(m *model) {
	labelNames := func(id int64) []string {
		names := []string{}
		for _, g := range m.segmentsOf(id, "label") {
			names = append(names, g.Name)
		}
		sort.Strings(names)
		return names
	}
	h.db[sqlAdminMembers] = func(a []any) (string, int64, error) {
		needle := strings.ToLower(strings.NewReplacer(`\%`, "%", `\_`, "_", `\\`, `\`).Replace(strings.Trim(argStr(a, 0), "%")))
		label, after := argStr(a, 1), argInt(a, 2)
		var rows []*memberRow
		for _, r := range m.members {
			if (after == 0 || r.ID < after) &&
				(needle == "" || strings.Contains(strings.ToLower(r.Email), needle) || strings.Contains(strings.ToLower(r.Name), needle)) &&
				(label == "" || slices.Contains(labelNames(r.ID), label)) {
				rows = append(rows, r)
			}
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i].ID > rows[j].ID })
		if len(rows) > 51 {
			rows = rows[:51]
		}
		listsTotal := 0
		for _, g := range m.segments {
			if g.Kind == "list" {
				listsTotal++
			}
		}
		out := []map[string]any{}
		for _, r := range rows {
			var comp any
			if r.CompUntil != nil {
				comp = rfc(*r.CompUntil)
			}
			p := m.plans[r.ID]
			var periodEnd any
			if p.PeriodEnd != nil {
				periodEnd = rfc(*p.PeriodEnd)
			}
			out = append(out, map[string]any{"id": r.ID, "email": r.Email, "name": r.Name, "status": r.Status, "source": r.Source,
				"since": rfc(r.Created), "labels": labelNames(r.ID), "lists_on": len(m.segmentsOf(r.ID, "list")), "lists_total": listsTotal, "comp_until": comp,
				"comp_tier": r.CompTier, "tier_slug": p.Tier, "tier_name": m.tiers[p.Tier], "plan_status": p.Status, "plan_interval": p.Interval,
				"current_period_end": periodEnd})
		}
		return mustJSON(out), 0, nil
	}
	h.db[sqlMemberByID] = func(a []any) (string, int64, error) {
		if r := m.member(argInt(a, 0)); r != nil {
			return memberCell(r), 0, nil
		}
		return "[]", 0, nil
	}
	h.db[sqlInsertAdminMember] = func(a []any) (string, int64, error) {
		if m.byEmail(argStr(a, 0)) != nil {
			return "[]", 0, nil
		}
		m.nextID++
		t := argTime(a, 3)
		r := &memberRow{ID: m.nextID, Email: argStr(a, 0), Name: argStr(a, 1), Note: argStr(a, 2), Status: "active", AddedBy: "admin", Created: t, LastActive: t, Confirmed: &t}
		m.members = append(m.members, r)
		m.joinDefaultLists(r.ID)
		return memberCell(r), 1, nil
	}
	h.db[sqlUpsertLabels] = func(a []any) (string, int64, error) {
		var labels []labelEntry
		_ = json.Unmarshal([]byte(argStr(a, 0)), &labels)
		for _, l := range labels {
			exists := false
			for _, g := range m.segments {
				exists = exists || (g.Kind == "label" && g.Slug == l.Slug)
			}
			if !exists {
				m.segments = append(m.segments, &segmentRow{ID: int64(len(m.segments) + 1), Kind: "label", Slug: l.Slug, Name: l.Name})
			}
		}
		return "null", 0, nil
	}
	labelSet := func(a []any) map[string]bool {
		var labels []labelEntry
		_ = json.Unmarshal([]byte(argStr(a, 1)), &labels)
		set := map[string]bool{}
		for _, l := range labels {
			set[l.Slug] = true
		}
		return set
	}
	h.db[sqlLabelsRemove] = func(a []any) (string, int64, error) {
		set := labelSet(a)
		for _, g := range m.segments {
			if g.Kind == "label" && !set[g.Slug] {
				delete(m.memberSegs, [2]int64{argInt(a, 0), g.ID})
			}
		}
		return "null", 0, nil
	}
	h.db[sqlLabelsAdd] = func(a []any) (string, int64, error) {
		set := labelSet(a)
		for _, g := range m.segments {
			if g.Kind == "label" && set[g.Slug] {
				m.memberSegs[[2]int64{argInt(a, 0), g.ID}] = true
			}
		}
		return "null", 0, nil
	}
	h.db[sqlSetComp] = func(a []any) (string, int64, error) {
		r := m.member(argInt(a, 0))
		if r == nil {
			return "null", 0, nil
		}
		r.CompUntil, r.CompTier = nil, argStr(a, 2)
		if a[1] != nil {
			t := argTime(a, 1)
			r.CompUntil = &t
		}
		return "null", 1, nil
	}
}

// deleteMember removes a member and, as ON DELETE CASCADE does, every row
// that points at it.
// dropPerson removes a person with its answers and consents, as the cascade does.
func (m *model) dropPerson(r *personRow) {
	m.people = slices.DeleteFunc(m.people, func(p *personRow) bool { return p == r })
	m.answers = slices.DeleteFunc(m.answers, func(an *answerRow) bool { return an.PersonID != nil && *an.PersonID == r.ID })
	for k := range m.peopleConsents {
		if k[0] == fmt.Sprint(r.ID) {
			delete(m.peopleConsents, k)
		}
	}
}

func (m *model) deleteMember(id int64) {
	for _, r := range slices.Clone(m.people) {
		if r.MemberID == id {
			m.dropPerson(r)
		}
	}
	m.answers = slices.DeleteFunc(m.answers, func(an *answerRow) bool { return an.MemberID == id })
	m.members = slices.DeleteFunc(m.members, func(r *memberRow) bool { return r.ID == id })
	m.consents = slices.DeleteFunc(m.consents, func(r *consentRow) bool { return r.MemberID == id })
	m.tokens = slices.DeleteFunc(m.tokens, func(r *tokenRecord) bool { return r.MemberID == id })
	m.sessions = slices.DeleteFunc(m.sessions, func(r *sessionRecord) bool { return r.MemberID == id })
	m.saved = slices.DeleteFunc(m.saved, func(r *savedRow) bool { return r.MemberID == id })
	m.events = slices.DeleteFunc(m.events, func(r *eventRow) bool { return r.MemberID == id })
	m.claims = slices.DeleteFunc(m.claims, func(r *claimRow) bool { return r.MemberID == id })
	m.enrolments = slices.DeleteFunc(m.enrolments, func(r *pruneEnrolRow) bool { return r.MemberID == id })
	m.certs = slices.DeleteFunc(m.certs, func(r *pruneCertRow) bool { return r.MemberID == id })
	for _, o := range m.orders {
		if o.MemberID == id {
			o.MemberID, o.Email, o.Name = 0, "", ""
		}
	}
	for k := range m.memberSegs {
		if k[0] == id {
			delete(m.memberSegs, k)
		}
	}
}

// chosenAfter reports a later prefs consent or unsubscribe event for the consent's member.
func (m *model) chosenAfter(c *consentRow) bool {
	return slices.ContainsFunc(m.consents, func(p *consentRow) bool {
		return p.MemberID == c.MemberID && p.Kind == "prefs" && p.Created.After(c.Created)
	}) || slices.ContainsFunc(m.events, func(e *eventRow) bool {
		return e.MemberID == c.MemberID && e.Kind == "prefs" && e.Ref == "unsubscribe" && e.Created.After(c.Created)
	})
}

// usePruneModel installs the retention deletes. The handlers apply the cutoff
// and the batch size they are given, as the statements do.
func (h *fakeHost) usePruneModel(m *model) {
	h.useNewsletterPrune()
	h.useImportPrune()
	h.useDeliveryPrune()
	members := func(match func(*memberRow, time.Time, time.Time) bool) dbHandler {
		return func(a []any) (string, int64, error) {
			cutoff, limit, orderCutoff := argTime(a, 0), int(argInt(a, 1)), argTime(a, 2)
			var ids []int64
			for _, r := range m.members {
				if len(ids) < limit && match(r, cutoff, orderCutoff) {
					ids = append(ids, r.ID)
				}
			}
			for _, id := range ids {
				m.deleteMember(id)
			}
			return "null", int64(len(ids)), nil
		}
	}
	// The guards of keepPlanSQL: a live subscription, a period that ended after
	// the cutoff, a comp that has not ended before it, a live pending claim, a
	// course enrolment that has not ended or been revoked, a course order at or
	// after the order cutoff, or a certificate issued after it.
	kept := func(r *memberRow, c, oc time.Time) bool {
		p := m.plans[r.ID]
		if slices.Contains([]string{"trialing", "active", "past_due", "unpaid"}, p.Status) ||
			(p.PeriodEnd != nil && !p.PeriodEnd.Before(c)) ||
			(r.CompUntil != nil && !r.CompUntil.Before(c)) ||
			(r.CompTier != "" && r.CompUntil == nil) {
			return true
		}
		if slices.ContainsFunc(m.enrolments, func(e *pruneEnrolRow) bool {
			return e.MemberID == r.ID && !e.Revoked && (e.EndsAt == nil || !e.EndsAt.Before(c))
		}) || slices.ContainsFunc(m.orders, func(o *pruneOrderRow) bool { return o.MemberID == r.ID && !o.At.Before(oc) }) ||
			slices.ContainsFunc(m.certs, func(k *pruneCertRow) bool { return k.MemberID == r.ID && !k.IssuedAt.Before(oc) }) {
			return true
		}
		if slices.ContainsFunc(m.people, func(pp *personRow) bool { return pp.MemberID == r.ID }) {
			return true
		}
		return slices.ContainsFunc(m.claims, func(cl *claimRow) bool {
			return cl.MemberID == r.ID && cl.Status != "canceled" && cl.Status != "incomplete_expired"
		})
	}
	// sqlPrunePeople: no live plan or comp, and the period end, comp end or
	// (never paid) the last change before the cutoff; answers and consents follow.
	h.db[sqlPrunePeople] = func(a []any) (string, int64, error) {
		cutoff, limit := argTime(a, 0), int(argInt(a, 1))
		var gone []*personRow
		for _, pr := range m.people {
			if len(gone) >= limit {
				break
			}
			r := m.member(pr.MemberID)
			if r == nil {
				continue
			}
			p := m.plans[r.ID]
			if slices.Contains([]string{"trialing", "active", "past_due", "unpaid"}, p.Status) || (r.CompTier != "" && r.CompUntil == nil) {
				continue
			}
			// greatest(period end, comp end), or the last change when neither is set.
			end, set := pr.UpdatedAt, false
			for _, e := range []*time.Time{p.PeriodEnd, r.CompUntil} {
				if e != nil && (!set || e.After(end)) {
					end, set = *e, true
				}
			}
			if end.Before(cutoff) && pr.UpdatedAt.Before(cutoff) {
				gone = append(gone, pr)
			}
		}
		for _, pr := range gone {
			m.dropPerson(pr)
		}
		return "null", int64(len(gone)), nil
	}
	// sqlPrunePayerAnswers: the same ended-membership rule, aged from the last activity when never paid.
	h.db[sqlPrunePayerAnswers] = func(a []any) (string, int64, error) {
		cutoff, limit := argTime(a, 0), int(argInt(a, 1))
		n := 0
		m.answers = slices.DeleteFunc(m.answers, func(an *answerRow) bool {
			r := m.member(an.MemberID)
			if an.PersonID != nil || r == nil || n >= limit {
				return false
			}
			p := m.plans[r.ID]
			if slices.Contains([]string{"trialing", "active", "past_due", "unpaid"}, p.Status) || (r.CompTier != "" && r.CompUntil == nil) {
				return false
			}
			end, set := r.LastActive, false
			for _, e := range []*time.Time{p.PeriodEnd, r.CompUntil} {
				if e != nil && (!set || e.After(end)) {
					end, set = *e, true
				}
			}
			if end.Before(cutoff) {
				n++
				return true
			}
			return false
		})
		return "null", int64(n), nil
	}
	h.db[sqlPruneSealOpens] = func(a []any) (string, int64, error) {
		before := len(m.sealOpens)
		cutoff := argTime(a, 0)
		m.sealOpens = slices.DeleteFunc(m.sealOpens, func(o sealOpenRow) bool { return o.At.Before(cutoff) })
		return "null", int64(before - len(m.sealOpens)), nil
	}
	h.db[sqlPruneDelivery] = func(a []any) (string, int64, error) {
		cutoff, limit := argTime(a, 0), int(argInt(a, 1))
		var n int64
		for _, r := range m.members {
			p := m.plans[r.ID]
			if n < int64(limit) && r.Address && !slices.Contains([]string{"trialing", "active", "past_due", "unpaid"}, p.Status) &&
				(p.PeriodEnd == nil || p.PeriodEnd.Before(cutoff)) && (r.CompUntil == nil || r.CompUntil.Before(cutoff)) &&
				!(r.CompTier != "" && r.CompUntil == nil) {
				r.Address = false
				n++
			}
		}
		return "null", n, nil
	}
	h.db[sqlPruneMembers] = members(func(r *memberRow, c, oc time.Time) bool {
		onList := func(id int64) bool {
			for _, g := range m.segments {
				if g.Kind == "list" && m.memberSegs[[2]int64{id, g.ID}] {
					return true
				}
			}
			return false
		}
		hasLists := slices.ContainsFunc(m.segments, func(g *segmentRow) bool { return g.Kind == "list" })
		unsub := func(id int64) bool {
			return slices.ContainsFunc(m.events, func(e *eventRow) bool { return e.MemberID == id && e.Kind == "prefs" && e.Ref == "unsubscribe" })
		}
		gone := r.Status == "active" && !onList(r.ID) &&
			(unsub(r.ID) || (slices.Contains([]string{"canceled", "incomplete_expired"}, m.plans[r.ID].Status) && hasLists))
		return (r.Status == "unsubscribed" || r.Status == "lapsed" || gone) && r.LastActive.Before(c) && !kept(r, c, oc)
	})
	h.db[sqlPruneStripeEvents] = func(a []any) (string, int64, error) {
		cutoff, limit := argTime(a, 0), int(argInt(a, 1))
		var n int64
		for id, at := range m.stripeSeen {
			if int(n) < limit && at.Before(cutoff) {
				delete(m.stripeSeen, id)
				n++
			}
		}
		return "null", n, nil
	}
	h.db[sqlPrunePending] = members(func(r *memberRow, c, oc time.Time) bool {
		return r.Status == "pending" && r.Created.Before(c) && !kept(r, c, oc)
	})
	h.db[sqlPruneOrders] = func(a []any) (string, int64, error) {
		cutoff, limit := argTime(a, 0), int(argInt(a, 1))
		var n int64
		m.orders = slices.DeleteFunc(m.orders, func(o *pruneOrderRow) bool {
			if int(n) < limit && (o.At.Before(cutoff) || (o.Unpaid && !o.HasSession && o.At.Before(argTime(a, 2)))) {
				n++
				return true
			}
			return false
		})
		return "null", n, nil
	}
	h.db[sqlPruneClaims] = func(a []any) (string, int64, error) {
		before := len(m.claims)
		cutoff := argTime(a, 0)
		m.claims = slices.DeleteFunc(m.claims, func(c *claimRow) bool {
			return c.Created.Before(cutoff) && (c.Status == "canceled" || c.Status == "incomplete_expired")
		})
		return "null", int64(before - len(m.claims)), nil
	}
	h.db[sqlPruneTokens] = func(a []any) (string, int64, error) {
		before := len(m.tokens)
		cutoff := argTime(a, 0)
		m.tokens = slices.DeleteFunc(m.tokens, func(r *tokenRecord) bool { return r.Created.Before(cutoff) })
		return "null", int64(before - len(m.tokens)), nil
	}
	h.db[sqlPruneCounters] = func(a []any) (string, int64, error) {
		cutoff, limit := argTime(a, 0), int(argInt(a, 1))
		var n int64
		for k := range m.counters {
			if int(n) < limit && argTime([]any{k[1]}, 0).Before(cutoff) {
				delete(m.counters, k)
				n++
			}
		}
		return "null", n, nil
	}
	h.db[sqlPruneSessions] = func(a []any) (string, int64, error) {
		before := len(m.sessions)
		cutoff := argTime(a, 0)
		m.sessions = slices.DeleteFunc(m.sessions, func(r *sessionRecord) bool { return r.Expires.Before(cutoff) })
		return "null", int64(before - len(m.sessions)), nil
	}
}

// fakeSeal answers data.seal and data.open: the sealed text is
// "S(<ctx>):<plain>", and open refuses a context that does not match.
func fakeSeal(fn string, args, out any, off bool) error {
	if off {
		return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "sealing is not set up"}
	}
	if fn == sdk.FnDataSeal {
		a := args.(sdk.DataSealArgs)
		*(out.(*sdk.DataSealResult)) = sdk.DataSealResult{Sealed: "S(" + a.Context + "):" + a.Plaintext}
		return nil
	}
	a := args.(sdk.DataOpenArgs)
	prefix := "S(" + a.Context + "):"
	if !strings.HasPrefix(a.Sealed, prefix) {
		return &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "cannot open"}
	}
	*(out.(*sdk.DataOpenResult)) = sdk.DataOpenResult{Plaintext: strings.TrimPrefix(a.Sealed, prefix)}
	return nil
}

// ptr64 is &v for a literal.
func ptr64(v int64) *int64 { return &v }

// argPtr64 is argument i as an optional id (JSON null is nil).
func argPtr64(a []any, i int) *int64 {
	if a[i] == nil {
		return nil
	}
	return ptr64(argInt(a, i))
}

// person finds a person of a member.
func (m *model) person(memberID, id int64) *personRow {
	for _, p := range m.people {
		if p.ID == id && p.MemberID == memberID {
			return p
		}
	}
	return nil
}

// usePeopleModel answers the people store statements from the model, with the
// scoping and the cap the SQL enforces. Lists carry no sealed text.
func (h *fakeHost) usePeopleModel(m *model) {
	if m.peopleConsents == nil {
		m.peopleConsents = map[[2]string]*personConsentRow{}
	}
	answerKey := func(a *answerRow, member int64, person *int64, key string) bool {
		same := (a.PersonID == nil && person == nil) || (a.PersonID != nil && person != nil && *a.PersonID == *person)
		return a.MemberID == member && same && a.Key == key
	}
	h.db[sqlPeopleOf] = func(a []any) (string, int64, error) {
		out := []person{}
		for _, r := range m.people {
			if r.MemberID != argInt(a, 0) {
				continue
			}
			p := person{ID: r.ID, MemberID: r.MemberID, TierID: r.TierID, Name: r.Name, DOB: r.DOB, IsPayer: r.IsPayer,
				HasEmergency: r.EmergencySealed != "", HasMedical: r.MedicalSealed != "",
				Consents: map[string]personConsent{}, Answers: map[string]string{}, Sealed: []string{}}
			for k, c := range m.peopleConsents {
				if k[0] == fmt.Sprint(r.ID) {
					p.Consents[c.Kind] = personConsent{Granted: c.Granted, Version: c.Version, GivenAt: rfc(c.GivenAt)}
				}
			}
			for _, an := range m.answers {
				if an.PersonID == nil || *an.PersonID != r.ID {
					continue
				}
				if an.Value != nil {
					p.Answers[an.Key] = *an.Value
				} else {
					p.Sealed = append(p.Sealed, an.Key)
				}
			}
			sort.Strings(p.Sealed)
			out = append(out, p)
		}
		return mustJSON(out), 0, nil
	}
	// The People list: each person with the payer's plan, the paid flag from
	// holdsPaid (the SQL twin is currentPlan) and presence flags, never sealed text.
	adminRows := func(at time.Time, grace int) []peopleExportRow {
		var out []peopleExportRow
		for _, r := range m.people {
			row := peopleExportRow{Answers: map[string]string{}}
			row.adminPersonRow = adminPersonRow{ID: r.ID, MemberID: r.MemberID, Name: r.Name, DOB: r.DOB,
				HasEmergency: r.EmergencySealed != "", HasMedical: r.MedicalSealed != ""}
			for _, an := range m.answers {
				if an.PersonID != nil && *an.PersonID == r.ID && an.Value != nil {
					row.Answers[an.Key] = *an.Value
				}
			}
			if c := m.peopleConsents[[2]string{fmt.Sprint(r.ID), "parental"}]; c != nil {
				row.Parental = c.Granted
			}
			if r.TierID != nil {
				row.TierSlug = m.tierSlugs[*r.TierID]
				row.TierName = m.tiers[row.TierSlug]
			}
			for _, mb := range m.members {
				if mb.ID == r.MemberID {
					row.PayerName, row.PayerEmail = mb.Name, mb.Email
				}
			}
			plan := m.plans[r.MemberID]
			row.Paid, _ = holdsPaid(plan, at, grace)
			row.InvoiceDueAt, row.PeriodEnd = plan.InvoiceDueAt, plan.PeriodEnd
			if c := m.peopleConsents[[2]string{fmt.Sprint(r.ID), "photo"}]; c != nil {
				row.Photo = c.Granted
			}
			if c := m.peopleConsents[[2]string{fmt.Sprint(r.ID), "conduct"}]; c != nil && c.Granted {
				row.ConductOK = c.Version
			}
			out = append(out, row)
		}
		sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
		return out
	}
	h.db[sqlAdminPeople] = func(a []any) (string, int64, error) {
		needle := strings.ToLower(strings.ReplaceAll(strings.Trim(argStr(a, 2), "%"), `\`, ""))
		out := []adminPersonRow{}
		for _, row := range adminRows(argTime(a, 0), int(argInt(a, 1))) {
			row := row.adminPersonRow
			switch {
			case needle != "" && !strings.Contains(strings.ToLower(row.Name+" "+row.PayerName), needle):
			case argStr(a, 3) != "" && row.TierSlug != argStr(a, 3):
			case argBool(a, 4) && row.Paid:
			case argBool(a, 5) && row.Photo:
			case len(out) >= int(argInt(a, 6)):
			default:
				out = append(out, row)
			}
		}
		return mustJSON(out), 0, nil
	}
	h.db[sqlAdminPeopleCounts] = func(a []any) (string, int64, error) {
		out := []peopleCountRow{}
		for _, row := range adminRows(argTime(a, 0), int(argInt(a, 1))) {
			out = append(out, peopleCountRow{DOB: row.DOB, Paid: row.Paid, Photo: row.Photo})
		}
		return mustJSON(out), 0, nil
	}
	h.db[sqlPersonOwner] = func(a []any) (string, int64, error) {
		for _, r := range m.people {
			if r.ID == argInt(a, 0) {
				return fmt.Sprintf(`{"member_id":%d}`, r.MemberID), 0, nil
			}
		}
		return "null", 0, nil
	}
	h.db[sqlLoggedSealed] = func(a []any) (string, int64, error) {
		id, field := argInt(a, 0), argStr(a, 1)
		for _, r := range m.people {
			if r.ID != id {
				continue
			}
			sealed := ""
			switch field {
			case "emergency":
				sealed = r.EmergencySealed
			case "medical":
				sealed = r.MedicalSealed
			default:
				for _, an := range m.answers {
					if an.PersonID != nil && *an.PersonID == id && an.Key == field {
						sealed = an.Sealed
					}
				}
			}
			if sealed == "" {
				break
			}
			m.sealOpens = append(m.sealOpens, sealOpenRow{UserID: argStr(a, 2), PersonID: id, Field: field, Action: "open", At: argTime(a, 3)})
			return mustJSON(map[string]string{"sealed": sealed}), 0, nil
		}
		return "null", 0, nil
	}
	h.db[sqlPeopleExport] = func(a []any) (string, int64, error) {
		out := []peopleExportRow{}
		for _, row := range adminRows(argTime(a, 0), int(argInt(a, 1))) {
			if (argStr(a, 2) == "" || row.TierSlug == argStr(a, 2)) && len(out) < int(argInt(a, 3)) {
				out = append(out, row)
			}
		}
		return mustJSON(out), 0, nil
	}
	h.db[sqlLoggedPeopleSealed] = func(a []any) (string, int64, error) {
		var ids []int64
		_ = json.Unmarshal([]byte(argStr(a, 0)), &ids)
		out := []peopleSealed{}
		for _, r := range m.people {
			if !slices.Contains(ids, r.ID) {
				continue
			}
			p := peopleSealed{ID: r.ID, Answers: map[string]string{}}
			if r.EmergencySealed != "" {
				p.Emergency = &r.EmergencySealed
			}
			if r.MedicalSealed != "" {
				p.Medical = &r.MedicalSealed
			}
			for _, an := range m.answers {
				if an.PersonID != nil && *an.PersonID == r.ID && an.Sealed != "" {
					p.Answers[an.Key] = an.Sealed
				}
			}
			m.sealOpens = append(m.sealOpens, sealOpenRow{UserID: argStr(a, 1), PersonID: r.ID, Field: "all", Action: argStr(a, 3), At: argTime(a, 2)})
			out = append(out, p)
		}
		return mustJSON(out), 0, nil
	}
	h.db[sqlSubscriptionOf] = func(a []any) (string, int64, error) {
		return mustJSON(map[string]string{"id": m.subs[argInt(a, 0)]}), 0, nil
	}
	h.db[sqlPayerAnswers] = func(a []any) (string, int64, error) {
		doc := struct {
			Answers map[string]string `json:"answers"`
			Sealed  []string          `json:"sealed"`
		}{map[string]string{}, []string{}}
		for _, an := range m.answers {
			if an.MemberID != argInt(a, 0) || an.PersonID != nil {
				continue
			}
			if an.Value != nil {
				doc.Answers[an.Key] = *an.Value
			} else {
				doc.Sealed = append(doc.Sealed, an.Key)
			}
		}
		sort.Strings(doc.Sealed)
		return mustJSON(doc), 0, nil
	}
	h.db[sqlInsertPerson] = func(a []any) (string, int64, error) {
		n := 0
		for _, r := range m.people {
			if r.MemberID == argInt(a, 0) {
				n++
			}
		}
		if int64(n) >= argInt(a, 6) {
			return "{}", 0, nil
		}
		m.nextPerN++
		r := &personRow{ID: m.nextPerN, MemberID: argInt(a, 0), Name: argStr(a, 1), TierID: argPtr64(a, 3), IsPayer: argBool(a, 4), UpdatedAt: argTime(a, 5)}
		if a[2] != nil {
			d := argStr(a, 2)
			r.DOB = &d
		}
		m.people = append(m.people, r)
		return fmt.Sprintf(`{"id":%d}`, r.ID), 1, nil
	}
	h.db[sqlUpdatePerson] = func(a []any) (string, int64, error) {
		r := m.person(argInt(a, 0), argInt(a, 1))
		if r == nil {
			return "", 0, nil
		}
		r.Name, r.TierID, r.DOB = argStr(a, 2), argPtr64(a, 4), nil
		if a[3] != nil {
			d := argStr(a, 3)
			r.DOB = &d
		}
		return "", 1, nil
	}
	h.db[sqlSetPersonEmergency] = func(a []any) (string, int64, error) {
		r := m.person(argInt(a, 0), argInt(a, 1))
		if r == nil {
			return "", 0, nil
		}
		r.EmergencySealed = argStr(a, 2)
		return "", 1, nil
	}
	h.db[sqlSetPersonMedical] = func(a []any) (string, int64, error) {
		r := m.person(argInt(a, 0), argInt(a, 1))
		if r == nil {
			return "", 0, nil
		}
		r.MedicalSealed = argStr(a, 2)
		return "", 1, nil
	}
	h.db[sqlDeletePerson] = func(a []any) (string, int64, error) {
		r := m.person(argInt(a, 0), argInt(a, 1))
		if r == nil {
			return "", 0, nil
		}
		m.people = slices.DeleteFunc(m.people, func(p *personRow) bool { return p == r })
		m.answers = slices.DeleteFunc(m.answers, func(an *answerRow) bool { return an.PersonID != nil && *an.PersonID == r.ID })
		for k := range m.peopleConsents {
			if k[0] == fmt.Sprint(r.ID) {
				delete(m.peopleConsents, k)
			}
		}
		return "", 1, nil
	}
	h.db[sqlUpsertAnswer] = func(a []any) (string, int64, error) {
		member, person, key := argInt(a, 0), argPtr64(a, 1), argStr(a, 2)
		if person != nil && m.person(member, *person) == nil {
			return "", 0, nil
		}
		row := &answerRow{MemberID: member, PersonID: person, Key: key, Sealed: ""}
		if a[3] != nil {
			v := argStr(a, 3)
			row.Value = &v
		}
		if a[4] != nil {
			row.Sealed = argStr(a, 4)
		}
		for i, an := range m.answers {
			if answerKey(an, member, person, key) {
				m.answers[i] = row
				return "", 1, nil
			}
		}
		m.answers = append(m.answers, row)
		return "", 1, nil
	}
	h.db[sqlDeleteAnswer] = func(a []any) (string, int64, error) {
		member, person, key := argInt(a, 0), argPtr64(a, 1), argStr(a, 2)
		before := len(m.answers)
		m.answers = slices.DeleteFunc(m.answers, func(an *answerRow) bool { return answerKey(an, member, person, key) })
		return "", int64(before - len(m.answers)), nil
	}
	h.db[sqlUpsertConsent] = func(a []any) (string, int64, error) {
		member, person := argInt(a, 0), argInt(a, 1)
		if m.person(member, person) == nil {
			return "", 0, nil
		}
		m.peopleConsents[[2]string{fmt.Sprint(person), argStr(a, 2)}] = &personConsentRow{PersonID: person, Kind: argStr(a, 2),
			Granted: argBool(a, 3), Version: int(argInt(a, 4)), GivenAt: argTime(a, 5), GivenBy: member}
		return "", 1, nil
	}
}
