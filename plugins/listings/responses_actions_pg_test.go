package main

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// respEnv is one entry of contributor A with two responses, and contributor B
// who holds no claim on it.
type respEnv struct {
	e          *pgEnvT
	key        []byte
	mm         *alertMail
	logs       *[]string
	a, b       int64
	sidA, sidB string
	mints      int
	mintTTL    []int
}

func newRespEnv(t *testing.T) *respEnv {
	e, mm, logs, key := pgSigninHost(t)
	n := &respEnv{e: e, key: key, mm: mm, logs: logs}
	n.a, n.sidA = pgClaimer(t, e, "a@example.com")
	n.b, n.sidB = pgClaimer(t, e, "b@example.com")
	seed(t, e, `INSERT INTO lst_entries (entity_id, schema_slug, name, path, status) VALUES ($1, 'listing', 'Barista', '/jobs/b', 'open')`, entryOne)
	seed(t, e, `INSERT INTO lst_claims (entity_id, contributor_id, method, status, slot) VALUES ($1, $2, 'submission', 'approved', 1)`, entryOne, n.a)
	seed(t, e, `INSERT INTO lst_entry_expiry (entity_id, ends_at, pending_id, days, reopen) VALUES ($1, '2999-01-01', 1, 30, 'open')`, entryOne)
	for _, id := range []string{"s1", "s2"} {
		seed(t, e, `INSERT INTO lst_enquiries (submission_id, form_slug, entity_id, kind, routed) VALUES ($1, 'apply', $2, '', 'submitter')`, id, entryOne)
		seed(t, e, `INSERT INTO lst_responses (enquiry_id, entity_id, contributor_id, file_field) SELECT id, $1, $2, 'cv' FROM lst_enquiries WHERE submission_id = $3`, entryOne, n.a, id)
	}
	inner := callHost
	t.Cleanup(func() { callHost = inner })
	callHost = func(fn string, args, out any) error {
		switch fn {
		case sdk.FnFormsFileLink:
			n.mints++
			if a, ok := args.(sdk.FormsFileLinkArgs); ok {
				n.mintTTL = append(n.mintTTL, a.TTLSeconds)
			}
			*(out.(*sdk.FormsFileLink)) = sdk.FormsFileLink{URL: "/-/ff/tok", ExpiresAt: "2999-01-08T12:00:00Z"}
			return nil
		case sdk.FnFormsSubmissions:
			items := []map[string]any{
				{"id": "s2", "status": "new", "created_at": "2999-01-01T00:00:00Z", "data": map[string]any{"name": "Pat Applicant", "email": "pat@applicant.example", "phone": "=1+1",
					"cv": map[string]any{"id": "f", "name": "pat-cv.pdf", "size": 10, "type": "application/pdf"}}},
				{"id": "s1", "status": "new", "created_at": "2999-01-01T00:00:00Z", "data": map[string]any{"name": "Jo Applicant"}},
			}
			raw, _ := json.Marshal(map[string]any{"items": items, "total": 2})
			return json.Unmarshal(raw, out)
		}
		return inner(fn, args, out)
	}
	return n
}

func (n *respEnv) id(t *testing.T, sub string) string {
	t.Helper()
	var id int64
	if err := dbJSON(`SELECT to_jsonb(id) FROM lst_enquiries WHERE submission_id = $1`, &id, sub); err != nil {
		t.Fatal(err)
	}
	return strconv.FormatInt(id, 10)
}

// act posts one action and returns the response.
func (n *respEnv) act(t *testing.T, sid, id, action string, extra url.Values) sdk.HTTPResponse {
	t.Helper()
	v := url.Values{"b": {signBack(n.key, back{P: "/employers"})}, "c": {csrfFor(n.key, tokenHash(sid))}}
	for k, e := range extra {
		v[k] = e
	}
	return serveSessionPost(contributorFormReq("/c/responses/"+id+"/"+action, v, map[string]string{"sid": sid}), responseAction(id, action))
}

func (n *respEnv) word(t *testing.T, r sdk.HTTPResponse) string {
	t.Helper()
	_, v := viewOf(t, n.key, location(t, r))
	return v.M
}

func (n *respEnv) csv(sid, entry string) sdk.HTTPResponse {
	return serveResponsesCSV(sdk.HTTPRequest{Method: "GET", Pattern: "/c/responses.csv", Query: map[string][]string{"e": {entry}}, Cookies: map[string]string{"sid": sid}})
}

func TestPGResponseActionsOfAnotherContributorAreGone(t *testing.T) {
	n := newRespEnv(t)
	id := n.id(t, "s2")
	before := count(t, n.e, `SELECT count(*) FROM lst_responses WHERE stage = '' AND note = '' AND declined_at IS NULL`)
	for _, action := range []string{"stage", "note", "decline", "link"} {
		r := n.act(t, n.sidB, id, action, url.Values{"stage": {"hired"}, "note": {"x"}})
		if w := n.word(t, r); w != "gone" {
			t.Errorf("%s by B answered %q, want gone", action, w)
		}
	}
	if w := n.word(t, n.act(t, n.sidB, "999999", "stage", nil)); w != "gone" {
		t.Errorf("a missing response answered %q", w)
	}
	if after := count(t, n.e, `SELECT count(*) FROM lst_responses WHERE stage = '' AND note = '' AND declined_at IS NULL`); after != before {
		t.Error("a row changed")
	}
	if len(n.mm.sent) != 0 || n.mints != 0 {
		t.Errorf("mail %d, mints %d", len(n.mm.sent), n.mints)
	}
	if r := n.csv(n.sidB, entryOne); r.Status != 404 {
		t.Errorf("CSV for B = %d, want 404", r.Status)
	}
	if r := n.csv("", entryOne); r.Status != 404 {
		t.Errorf("CSV without a session = %d, want 404", r.Status)
	}
}

func TestPGResponseStageNoteAndDigest(t *testing.T) {
	n := newRespEnv(t)
	id := n.id(t, "s2")
	if w := n.word(t, n.act(t, n.sidA, id, "stage", url.Values{"stage": {"interview"}})); w != "stage_saved" {
		t.Fatalf("stage answered %q", w)
	}
	if w := n.word(t, n.act(t, n.sidA, id, "stage", url.Values{"stage": {"Bad Stage"}})); w != "no_change" {
		t.Errorf("invalid stage answered %q", w)
	}
	if c := count(t, n.e, `SELECT count(*) FROM lst_responses WHERE stage = 'interview'`); c != 1 {
		t.Errorf("stage rows = %d", c)
	}
	if w := n.word(t, n.act(t, n.sidA, id, "note", url.Values{"note": {strings.Repeat("n", 1500)}})); w != "note_saved" {
		t.Fatalf("note answered %q", w)
	}
	if c := count(t, n.e, `SELECT count(*) FROM lst_responses WHERE length(note) = 1000`); c != 1 {
		t.Errorf("note is not capped at 1000")
	}
	r := n.act(t, n.sidA, "all", "digest", url.Values{"mode": {"daily"}, "hour": {"6"}})
	if w := n.word(t, r); w != "digest_saved" {
		t.Errorf("digest answered %q", w)
	}
	n.act(t, n.sidA, "all", "digest", url.Values{"mode": {"instant"}, "hour": {"7"}})
	if c := count(t, n.e, `SELECT count(*) FROM lst_digest_prefs WHERE contributor_id = $1 AND mode = 'instant' AND hour = 7`, n.a); c != 1 {
		t.Error("digest preference not upserted")
	}
	if w := n.word(t, n.act(t, n.sidA, "all", "digest", url.Values{"mode": {"weekly"}, "hour": {"6"}})); w != "no_change" {
		t.Errorf("bad mode answered %q", w)
	}
}

func TestPGResponseDeclineMailsOnceToTheSubmissionAddress(t *testing.T) {
	n := newRespEnv(t)
	id := n.id(t, "s2")
	// A form value for the address is never used.
	r := n.act(t, n.sidA, id, "decline", url.Values{"email": {"evil@example.org"}, "to": {"evil@example.org"}})
	if w := n.word(t, r); w != "declined_sent" {
		t.Fatalf("decline answered %q", w)
	}
	if len(n.mm.sent) != 1 || n.mm.sent[0].To != "pat@applicant.example" || !strings.Contains(n.mm.sent[0].Subject, "Barista") {
		t.Fatalf("mail = %+v", n.mm.sent)
	}
	if w := n.word(t, n.act(t, n.sidA, id, "decline", nil)); w != "no_change" || len(n.mm.sent) != 1 {
		t.Errorf("second decline answered %q with %d mails", w, len(n.mm.sent))
	}
	if c := count(t, n.e, `SELECT count(*) FROM lst_responses WHERE stage = 'declined' AND declined_at IS NOT NULL AND decline_mail = 'sent'`); c != 1 {
		t.Errorf("declined rows = %d", c)
	}
	// s1 has no email answer: nothing is sent and the row stays open.
	if w := n.word(t, n.act(t, n.sidA, n.id(t, "s1"), "decline", nil)); w != "unavailable" || len(n.mm.sent) != 1 {
		t.Errorf("decline without an address answered %q", w)
	}
	if c := count(t, n.e, `SELECT count(*) FROM lst_responses WHERE declined_at IS NULL`); c != 1 {
		t.Errorf("open rows = %d, want 1", c)
	}
	// A mail that fails releases the claim.
	n2 := newRespEnv(t)
	n2.mm.sendErr = func(int) error { return &sdk.HostError{Code: sdk.ErrUnavailable} }
	if w := n2.word(t, n2.act(t, n2.sidA, n2.id(t, "s2"), "decline", nil)); w != "unavailable" {
		t.Errorf("failed decline answered %q", w)
	}
	if c := count(t, n2.e, `SELECT count(*) FROM lst_responses WHERE declined_at IS NOT NULL`); c != 0 {
		t.Error("a failed mail left the response declined")
	}
}

func TestPGResponseLinkRedirectsToTheMintedPath(t *testing.T) {
	n := newRespEnv(t)
	r := n.act(t, n.sidA, n.id(t, "s2"), "link", nil)
	if loc := location(t, r); loc != "/-/ff/tok" || n.mints != 1 {
		t.Errorf("location %q, mints %d", loc, n.mints)
	}
	if len(n.mintTTL) != 1 || n.mintTTL[0] != 600 {
		t.Errorf("dashboard link ttl = %v, want [600]", n.mintTTL)
	}
	seed(t, n.e, `UPDATE lst_responses SET file_field = ''`)
	if w := n.word(t, n.act(t, n.sidA, n.id(t, "s2"), "link", nil)); w != "no_file" {
		t.Errorf("no file answered %q", w)
	}
}

func TestPGResponsesCSVAndLogsCarryNoApplicantText(t *testing.T) {
	n := newRespEnv(t)
	r := n.csv(n.sidA, entryOne)
	if r.Status != 200 || !strings.HasPrefix(r.Body, csvBOM+"received_utc,stage,name") || r.Headers["Cache-Control"] != "no-store" {
		t.Fatalf("CSV = %d %.80q", r.Status, r.Body)
	}
	for _, want := range []string{"Pat Applicant", "pat@applicant.example", "'=1+1", "pat-cv.pdf", "Jo Applicant"} {
		if !strings.Contains(r.Body, want) {
			t.Errorf("CSV lacks %q", want)
		}
	}
	n.act(t, n.sidA, n.id(t, "s2"), "decline", nil)
	n.act(t, n.sidA, n.id(t, "s2"), "link", nil)
	for _, l := range *n.logs {
		for _, bad := range []string{"Applicant", "applicant.example", "pat-cv"} {
			if strings.Contains(l, bad) {
				t.Errorf("log %q carries applicant text", l)
			}
		}
	}
}
