package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const (
	seedName  = "Ada Example"
	seedEmail = "ada@example.org"
	seedBio   = "Ada bio text"
	seedLink  = "https://ada.example.org"
)

var seedStrings = []string{seedName, seedEmail, seedBio, seedLink, "Bob Example"}

// reviewHost fakes the host for the reviewer routes. Speaker data comes back
// only for statements that read speakers_map, and, for the reveal-aware
// statements, only for proposals in revealed.
type reviewHost struct {
	t        *testing.T
	settings string
	revealed map[int64]bool
	decision string // the detail row's decision object; "" = undecided
	dbErr    error
	sqls     []string
	args     [][]any
}

func newReviewHost(t *testing.T, settings string) *reviewHost {
	t.Helper()
	h := &reviewHost{t: t, settings: settings, revealed: map[int64]bool{}}
	callHost = func(fn string, args, out any) error {
		switch fn {
		case "settings.get":
			return jsonInto(h.settings, out)
		case "db.query":
			a := args.(map[string]any)
			q := a["sql"].(string)
			h.sqls = append(h.sqls, q)
			h.args = append(h.args, a["args"].([]any))
			if h.dbErr != nil {
				return h.dbErr
			}
			return fakeCell(out, h.cell(q, a["args"].([]any)))
		}
		t.Fatalf("unexpected host call %q", fn)
		return nil
	}
	return h
}

func (h *reviewHost) cell(q string, args []any) string {
	named := strings.Contains(q, "speakers_map")
	gated := strings.Contains(q, "d.revealed_at IS NOT NULL")
	switch {
	case strings.Contains(q, "jsonb_object_agg(criterion, m)"):
		return `[{"id":1,"title":"Talk one","status":"submitted","reviews":2,"means":{}}]`
	case strings.Contains(q, "jsonb_build_object(\n  'all'"):
		return `{"all":3,"review":2,"shortlist":1,"accepted":0,"waitlisted":0}`
	case strings.Contains(q, "LIMIT 1001"):
		name := ""
		if named {
			name = `,"name":"` + seedName + `"`
		}
		return `[{"id":1,"title":"Talk one","format":"Talk","level":"","track":"Web","status":"submitted","mean":4.5,"reviews":2` + name + `},
{"id":2,"title":"Talk two","format":"Talk","level":"","track":"Web","status":"submitted","mean":null,"reviews":0` + strings.Replace(name, seedName, "Bob Example", 1) + `}]`
	case strings.Contains(q, "p.id IN (SELECT value::bigint"):
		var ids []int64
		_ = json.Unmarshal([]byte(args[0].(string)), &ids)
		var parts []string
		for _, id := range ids {
			if h.revealed[id] {
				n := seedName
				if id == 2 {
					n = "Bob Example"
				}
				parts = append(parts, `{"id":`+itoa(id)+`,"name":"`+n+`"}`)
			}
		}
		return "[" + strings.Join(parts, ",") + "]"
	case strings.Contains(q, "SELECT (SELECT to_jsonb(r)"):
		id := args[0].(int64)
		if id == 404 {
			return "null"
		}
		rev := "null"
		if h.revealed[id] {
			rev = `{"by":"owner1","at":"2027-01-02T03:04:05Z"}`
		}
		sp := ""
		if named && !gated {
			sp = `,"speaker":{"name":"` + seedName + `","email":"` + seedEmail + `","bio":"` + seedBio + `","links":["` + seedLink + `"]}`
		}
		return `{"id":` + itoa(id) + `,"title":"Talk","abstract":"About it","format":"Talk","level":"","track":"Web","notes":"n","status":"submitted","revealed":` + rev + `,"decision":` + orDefault(h.decision, `{"outcome":"","mail_sent":false,"answer":"","answer_by":null}`) + sp + `}`
	case strings.Contains(q, "SELECT (SELECT jsonb_build_object('name'"):
		if gated && h.revealed[args[0].(int64)] {
			return `{"name":"` + seedName + `","email":"` + seedEmail + `","bio":"` + seedBio + `","links":["` + seedLink + `"]}`
		}
		return "null"
	case strings.Contains(q, "jsonb_build_object('mean'"):
		return `{"Relevance":{"mean":4,"n":2}}`
	case strings.Contains(q, "reviewer = $2"):
		return `{"Relevance":5}`
	case strings.Contains(q, "FROM comments"):
		return `[{"author":"u2","body":"Good","created_at":"2027-01-01T00:00:00Z"}]`
	}
	h.t.Fatalf("unexpected SQL: %s", q)
	return ""
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

func (h *reviewHost) assertGated(anonymous bool) {
	h.t.Helper()
	for _, q := range h.sqls {
		if anonymous && strings.Contains(q, "speakers_map") && !strings.Contains(q, "d.revealed_at IS NOT NULL") {
			h.t.Errorf("anonymous statement reads speakers_map without the reveal condition:\n%s", q)
		}
	}
}

func adminReq(path, pattern string, u *sdk.HTTPUser, pv map[string]string, q map[string][]string) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: "GET", Path: path, Pattern: pattern, User: u, PathValues: pv, Query: q}
}

func detailReq(id string, u *sdk.HTTPUser) sdk.HTTPRequest {
	return adminReq("/admin/proposal/"+id, "/admin/proposal/{id}", u, map[string]string{"id": id}, nil)
}

func noSeed(t *testing.T, what, body string) {
	t.Helper()
	for _, s := range seedStrings {
		if strings.Contains(body, s) {
			t.Errorf("%s leaks %q: %s", what, s, body)
		}
	}
}

const reviewSettings = `{"review_criteria":["Relevance","Clarity"],"tracks":[{"name":"Web"}],"formats":[{"name":"Talk","minutes":30}]}`

func TestAnonymousReviewHidesSpeakers(t *testing.T) {
	h := newReviewHost(t, reviewSettings)
	for _, req := range []sdk.HTTPRequest{
		adminReq("/admin/proposals", "/admin/proposals", editor, nil, nil),
		detailReq("1", editor),
		detailReq("2", editor),
	} {
		res := call(t, req)
		if res.Status != 200 {
			t.Fatalf("%s = %d %s", req.Path, res.Status, res.Body)
		}
		noSeed(t, req.Path, res.Body)
	}
	h.assertGated(true)
	// the overview and clash routes never read the speaker tables
	g := &adminHost{settings: reviewSettings, sessions: twoSessions, names: `{}`}
	g.install(t)
	noSeed(t, "overview", call(t, get("/admin/overview", editor)).Body)
	noSeed(t, "clashes", call(t, get("/admin/clashes", editor)).Body)
}

func TestListRevealedShowsOnlyThatSpeaker(t *testing.T) {
	h := newReviewHost(t, reviewSettings)
	h.revealed[1] = true
	res := call(t, adminReq("/admin/proposals", "/admin/proposals", editor, nil, nil))
	if !strings.Contains(res.Body, seedName) || strings.Contains(res.Body, "Bob Example") {
		t.Errorf("body = %s", res.Body)
	}
	var l proposalList
	_ = json.Unmarshal([]byte(res.Body), &l)
	if !l.Proposals[0].Revealed || l.Proposals[1].Revealed || l.Proposals[1].Speaker != nil {
		t.Errorf("rows = %+v", l.Proposals)
	}
	noSeed(t, "detail 2", call(t, detailReq("2", editor)).Body)
	d := call(t, detailReq("1", editor)).Body
	for _, s := range []string{seedName, seedEmail, seedBio, seedLink, `"by":"owner1"`} {
		if !strings.Contains(d, s) {
			t.Errorf("revealed detail lacks %q: %s", s, d)
		}
	}
	h.assertGated(true)
}

func TestNotAnonymousShowsSpeakers(t *testing.T) {
	newReviewHost(t, `{"anonymous_review":false}`)
	list := call(t, adminReq("/admin/proposals", "/admin/proposals", editor, nil, nil)).Body
	if !strings.Contains(list, seedName) {
		t.Errorf("list = %s", list)
	}
	d := call(t, detailReq("1", editor)).Body
	for _, s := range []string{seedName, seedEmail, seedBio, seedLink} {
		if !strings.Contains(d, s) {
			t.Errorf("detail lacks %q: %s", s, d)
		}
	}

}

func TestDetailMineMeansAndComments(t *testing.T) {
	h := newReviewHost(t, reviewSettings)
	var d proposalDetail
	_ = json.Unmarshal([]byte(call(t, detailReq("1", &sdk.HTTPUser{ID: "u9", Role: "owner"})).Body), &d)
	if d.Role != "owner" || !d.Anonymous || d.Mine["Relevance"] != 5 || len(d.Means) != 2 || d.Means[0].Criterion != "Relevance" ||
		d.Means[1].N != 0 || len(d.Comments) != 1 || d.Comments[0].Author != "u2" || d.Abstract != "About it" {
		t.Errorf("detail = %+v", d)
	}
	for i, q := range h.sqls {
		if strings.Contains(q, "reviewer = $2") && h.args[i][1] != "u9" {
			t.Errorf("mine args = %v", h.args[i])
		}
		if strings.Contains(q, "criterion = ANY") && !strings.Contains(q, "jsonb_array_elements_text") {
			t.Errorf("means do not restrict to the criteria: %s", q)
		}
	}
	for i, q := range h.sqls {
		if strings.Contains(q, "FROM scores") && h.args[i][len(h.args[i])-1] != `["Relevance","Clarity"]` {
			t.Errorf("criteria arg = %v", h.args[i])
		}
	}
}

func TestListFiltersArrive(t *testing.T) {
	h := newReviewHost(t, reviewSettings)
	q := map[string][]string{"view": {"shortlist"}, "track": {"Web"}, "format": {"Talk"}, "status": {"submitted"}}
	call(t, adminReq("/admin/proposals", "/admin/proposals", editor, nil, q))
	var got []any
	for i, s := range h.sqls {
		if strings.Contains(s, "LIMIT 1001") {
			got = h.args[i]
		}
	}
	want := []any{`["Relevance","Clarity"]`, "Web", "Talk", "submitted", "shortlist"}
	if len(got) != 5 {
		t.Fatalf("args = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("arg %d = %v, want %v", i, got[i], want[i])
		}
	}
	// unknown values are ignored
	h.sqls, h.args = nil, nil
	call(t, adminReq("/admin/proposals", "/admin/proposals", editor, nil,
		map[string][]string{"view": {"x"}, "track": {"Nope"}, "format": {"; DROP"}, "status": {"withdrawn"}}))
	for i, s := range h.sqls {
		if strings.Contains(s, "LIMIT 1001") && (h.args[i][1] != "" || h.args[i][2] != "" || h.args[i][3] != "" || h.args[i][4] != "all") {
			t.Errorf("unknown filters not ignored: %v", h.args[i])
		}
	}
}

func TestListSQLShape(t *testing.T) {
	for _, c := range []string{"a.status = 'submitted' AND a.reviews < 2", "a.reviews >= 2", "DESC NULLS LAST"} {
		if !strings.Contains(listSQLAnon, c) || !strings.Contains(listSQLNamed, c) {
			t.Errorf("list SQL lacks %q", c)
		}
	}
	if strings.Contains(listSQLAnon, "speakers_map") || strings.Contains(aggSQL, "speakers_map") || strings.Contains(detailSQLAnon, "speakers_map") {
		t.Error("an anonymous statement reads speakers_map")
	}
	for _, q := range []string{revealedNamesSQL, speakerRevealedSQL} {
		if !strings.Contains(q, "d.revealed_at IS NOT NULL") {
			t.Errorf("reveal condition missing: %s", q)
		}
	}
}

func TestReviewRoutesRefuseAndMiss(t *testing.T) {
	h := newReviewHost(t, reviewSettings)
	for _, req := range []sdk.HTTPRequest{
		adminReq("/admin/proposals", "/admin/proposals", nil, nil, nil),
		detailReq("1", nil),
	} {
		if res := call(t, req); res.Status != 403 {
			t.Errorf("%s without a user = %d", req.Path, res.Status)
		}
	}
	if len(h.sqls) != 0 {
		t.Errorf("SQL issued for a nil user: %v", h.sqls)
	}
	for _, id := range []string{"abc", "0", "-3", "99999999999999999999"} {
		if res := call(t, detailReq(id, editor)); res.Status != 404 {
			t.Errorf("id %q = %d", id, res.Status)
		}
	}
	if res := call(t, detailReq("404", editor)); res.Status != 404 || !strings.Contains(res.Body, "not found") {
		t.Errorf("unknown id = %d %s", res.Status, res.Body)
	}
}

func TestReviewDBErrorHidesHostText(t *testing.T) {
	h := newReviewHost(t, reviewSettings)
	h.dbErr = errors.New("pq: secret relation proposals")
	for _, req := range []sdk.HTTPRequest{adminReq("/admin/proposals", "/admin/proposals", editor, nil, nil), detailReq("1", editor)} {
		res := call(t, req)
		if res.Status != 200 || !strings.Contains(res.Body, proposalsUnreadable) || strings.Contains(res.Body, "secret") {
			t.Errorf("%s = %d %s", req.Path, res.Status, res.Body)
		}
	}
}

const acceptedDecision = `{"outcome":"accepted","mail_sent":true,"answer":"","answer_by":"2027-03-20"}`

func TestProposalDetailDecisionOwner(t *testing.T) {
	h := newReviewHost(t, reviewSettings)
	h.decision = acceptedDecision
	var d proposalDetail
	_ = json.Unmarshal([]byte(call(t, detailReq("1", ownerUser)).Body), &d)
	if d.Decision.Outcome != "accepted" || !d.Decision.MailSent || d.Decision.Answer != "" || !ptrEq(d.Decision.AnswerBy, "2027-03-20") {
		t.Errorf("decision = %+v", d.Decision)
	}
	found := false
	for _, q := range h.sqls {
		if strings.Contains(q, "AS decision") {
			found = true
			if !strings.Contains(q, "o.sent_at IS NOT NULL") || !strings.Contains(q, "'decision-' || d.outcome") {
				t.Errorf("mail_sent does not check the sent decision mail:\n%s", q)
			}
		}
	}
	if !found {
		t.Error("no statement reads the decision")
	}
}

func TestProposalDetailDecisionEditor(t *testing.T) {
	h := newReviewHost(t, reviewSettings)
	h.decision = acceptedDecision
	body := call(t, detailReq("1", editor)).Body
	var d proposalDetail
	_ = json.Unmarshal([]byte(body), &d)
	if d.Role != "editor" || d.Decision.Outcome != "accepted" || strings.Contains(body, "@") || strings.Contains(body, seedName) {
		t.Errorf("detail = %s", body)
	}
}
