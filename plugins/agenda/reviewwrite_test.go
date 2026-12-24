package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

var (
	ownerUser = &sdk.HTTPUser{ID: "owner1", Role: "owner"}
	writeAt   = time.Date(2027, 2, 10, 6, 30, 0, 0, time.UTC)
)

// writeHost fakes db.query for the review writes and records statement and args.
type writeHost struct {
	t     *testing.T
	reply string
	err   error
	calls []storeCall
}

func newWriteHost(t *testing.T, settings, reply string) *writeHost {
	t.Helper()
	fixedClock(t, writeAt)
	h := &writeHost{t: t, reply: reply}
	callHost = func(fn string, args, out any) error {
		switch fn {
		case "settings.get":
			return jsonInto(settings, out)
		case "db.query":
			a := args.(map[string]any)
			h.calls = append(h.calls, storeCall{a["sql"].(string), a["args"].([]any)})
			if h.err != nil {
				return h.err
			}
			return fakeCell(out, h.reply)
		}
		t.Fatalf("unexpected host call %q", fn)
		return nil
	}
	return h
}

func postJSON(path string, u *sdk.HTTPUser, body string) sdk.HTTPRequest {
	return sdk.HTTPRequest{Method: "POST", Path: path, Pattern: path, User: u, Body: body}
}

const scoreFound = `{"found":true,"saved":2}`

func score(body string, u *sdk.HTTPUser) sdk.HTTPResponse {
	res, _ := serve(postJSON("/admin/score", u, body))
	return res
}

func comment(body string, u *sdk.HTTPUser) sdk.HTTPResponse {
	res, _ := serve(postJSON("/admin/comment", u, body))
	return res
}

func TestScoreSavedByOwnerAndEditor(t *testing.T) {
	for _, u := range []*sdk.HTTPUser{ownerUser, editor} {
		h := newWriteHost(t, reviewSettings, scoreFound)
		res := score(`{"proposal_id":7,"scores":{"Relevance":4,"Clarity":5}}`, u)
		if res.Status != 200 || res.Body != `{"ok":true,"saved":2}` || res.Headers["Cache-Control"] != "no-store" {
			t.Fatalf("%s: %d %s %v", u.Role, res.Status, res.Body, res.Headers)
		}
		c := h.calls[len(h.calls)-1]
		if !strings.Contains(c.sql, "ON CONFLICT (proposal_id, reviewer, criterion) DO UPDATE") || strings.Contains(c.sql, "speakers_map") {
			t.Errorf("sql = %s", c.sql)
		}
		if len(c.args) != 4 || c.args[0] != int64(7) || c.args[1] != u.ID || c.args[2] != `{"Clarity":5,"Relevance":4}` || c.args[3] != stamp(writeAt) {
			t.Errorf("args = %v", c.args)
		}
	}
}

func TestScoreRefusesOthers(t *testing.T) {
	for _, u := range []*sdk.HTTPUser{{ID: "v", Role: "viewer"}, nil, {ID: "", Role: "owner"}} {
		h := newWriteHost(t, reviewSettings, scoreFound)
		if res := score(`{"proposal_id":7,"scores":{"Relevance":4,"Clarity":5}}`, u); res.Status != 403 {
			t.Errorf("%+v = %d", u, res.Status)
		}
		if res := comment(`{"proposal_id":7,"body":"x"}`, u); res.Status != 403 {
			t.Errorf("comment %+v = %d", u, res.Status)
		}
		if len(h.calls) != 0 {
			t.Errorf("SQL issued: %v", h.calls)
		}
	}
}

func TestScoreValidation(t *testing.T) {
	for _, c := range []struct{ body, settings, msg string }{
		{`{"proposal_id":7,"scores":{"Relevance":0,"Clarity":5}}`, reviewSettings, "Scores go from 1 to 5."},
		{`{"proposal_id":7,"scores":{"Relevance":6,"Clarity":5}}`, reviewSettings, "Scores go from 1 to 5."},
		{`{"proposal_id":7,"scores":{"Relevance":-1,"Clarity":5}}`, reviewSettings, "Scores go from 1 to 5."},
		{`{"proposal_id":7,"scores":{"Relevance":4.5,"Clarity":5}}`, reviewSettings, "Bad request."},
		{`{"proposal_id":7,"scores":{"Relevance":"4","Clarity":5}}`, reviewSettings, "Bad request."},
		{`{"proposal_id":7,"scores":{"Relevance":4,"Clarity":5,"Bogus":3}}`, reviewSettings, "Unknown criterion."},
		{`{"proposal_id":7,"scores":{"relevance":4,"Clarity":5}}`, reviewSettings, "Unknown criterion."},
		{`{"proposal_id":7,"scores":{"Relevance":4}}`, reviewSettings, "Score every criterion."},
		{`{"proposal_id":7,"scores":{"Relevance":4,"Clarity":5}}`, `{"review_criteria":["Fit","Depth","Clarity"]}`, "Unknown criterion."},
		{`{"proposal_id":7,"scores":{"Fit":4,"Clarity":5}}`, `{"review_criteria":["Fit","Depth","Clarity"]}`, "Score every criterion."},
		{`{"proposal_id":0,"scores":{"Relevance":4,"Clarity":5}}`, reviewSettings, "Bad request."},
		{`{"proposal_id":7,"scores":{"Relevance":4,"Clarity":5},"reviewer":"u2"}`, reviewSettings, "Bad request."},
		{`{"proposal_id":7,"scores":{"Relevance":4,"Clarity":5}} {}`, reviewSettings, "Bad request."},
		{`{"proposal_id":7,"scores":{"Relevance":4,"Clarity":5},"x":"` + strings.Repeat("a", 4100) + `"}`, reviewSettings, "Bad request."},
	} {
		h := newWriteHost(t, c.settings, scoreFound)
		res := score(c.body, ownerUser)
		if res.Status != 400 || !strings.Contains(res.Body, c.msg) {
			t.Errorf("%.60s = %d %s, want 400 %q", c.body, res.Status, res.Body, c.msg)
		}
		if len(h.calls) != 0 {
			t.Errorf("%.60s issued SQL", c.body)
		}
	}
}

func TestScoreThreeCriteria(t *testing.T) {
	h := newWriteHost(t, `{"review_criteria":["Fit","Depth","Clarity"]}`, scoreFound)
	if res := score(`{"proposal_id":7,"scores":{"Fit":1,"Depth":2,"Clarity":3}}`, ownerUser); res.Status != 200 {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	if h.calls[0].args[2] != `{"Clarity":3,"Depth":2,"Fit":1}` {
		t.Errorf("args = %v", h.calls[0].args)
	}
}

func TestScoreBodyBase64Refused(t *testing.T) {
	newWriteHost(t, reviewSettings, scoreFound)
	req := postJSON("/admin/score", ownerUser, `{}`)
	req.BodyB64 = "e30="
	if res, _ := serve(req); res.Status != 400 {
		t.Errorf("BodyB64 = %d", res.Status)
	}
}

func TestScoreMissingAndHostError(t *testing.T) {
	newWriteHost(t, reviewSettings, `{"found":false,"saved":0}`)
	if res := score(`{"proposal_id":7,"scores":{"Relevance":4,"Clarity":5}}`, ownerUser); res.Status != 404 {
		t.Errorf("missing = %d", res.Status)
	}
	h := newWriteHost(t, reviewSettings, scoreFound)
	h.err = errors.New("pq: secret relation scores")
	res := score(`{"proposal_id":7,"scores":{"Relevance":4,"Clarity":5}}`, ownerUser)
	if res.Status != 503 || strings.Contains(res.Body, "secret") || !strings.Contains(res.Body, "cannot be saved") {
		t.Errorf("host error = %d %s", res.Status, res.Body)
	}
}

func TestCommentSaved(t *testing.T) {
	h := newWriteHost(t, reviewSettings, `12`)
	res := comment(`{"proposal_id":7,"body":"  Good\u0000 fit\u0007\nfor us  "}`, editor)
	if res.Status != 200 || res.Body != `{"id":12,"ok":true}` || res.Headers["Cache-Control"] != "no-store" {
		t.Fatalf("%d %s", res.Status, res.Body)
	}
	c := h.calls[0]
	if strings.Contains(c.sql, "speakers_map") || c.args[0] != int64(7) || c.args[1] != "u1" || c.args[2] != "Good fit\nfor us" || c.args[3] != stamp(writeAt) {
		t.Errorf("call = %+v", c)
	}
}

func TestCommentLimits(t *testing.T) {
	h := newWriteHost(t, reviewSettings, `5`)
	for _, body := range []string{"  ", `\u0000\u0007`, strings.Repeat("a", 2001), strings.Repeat("é", 2001)} {
		if res := comment(`{"proposal_id":7,"body":"`+body+`"}`, ownerUser); res.Status != 400 || !strings.Contains(res.Body, "Write 1 to 2,000 characters.") {
			t.Errorf("%.20q = %d %s", body, res.Status, res.Body)
		}
	}
	if len(h.calls) != 0 {
		t.Error("SQL issued for a refused comment")
	}
	for _, r := range []string{"é", "字"} {
		if res := comment(`{"proposal_id":7,"body":"`+strings.Repeat(r, 2000)+`"}`, ownerUser); res.Status != 200 {
			t.Errorf("2,000 %q = %d %s", r, res.Status, res.Body)
		}
	}
}

func TestCommentMissingAndHostError(t *testing.T) {
	h := newWriteHost(t, reviewSettings, `0`)
	if res := comment(`{"proposal_id":7,"body":"x"}`, ownerUser); res.Status != 404 {
		t.Errorf("missing = %d", res.Status)
	}
	h.err = errors.New("pq: secret")
	if res := comment(`{"proposal_id":7,"body":"x"}`, ownerUser); res.Status != 503 || strings.Contains(res.Body, "secret") {
		t.Errorf("host error = %d %s", res.Status, res.Body)
	}
}

func TestWritesNeverEchoSpeakers(t *testing.T) {
	h := newWriteHost(t, reviewSettings, scoreFound)
	callHost = func(fn string, args, out any) error {
		if fn == "db.query" {
			q := args.(map[string]any)["sql"].(string)
			h.calls = append(h.calls, storeCall{sql: q})
			cell := scoreFound
			if strings.Contains(q, "INTO comments") {
				cell = "3"
			}
			if strings.Contains(q, "speakers_map") {
				cell = `{"name":"` + seedName + `","email":"` + seedEmail + `"}`
			}
			return fakeCell(out, cell)
		}
		return jsonInto(reviewSettings, out)
	}
	for _, res := range []sdk.HTTPResponse{
		score(`{"proposal_id":7,"scores":{"Relevance":4,"Clarity":5}}`, ownerUser),
		comment(`{"proposal_id":7,"body":"x"}`, ownerUser),
	} {
		noSeed(t, "write response", res.Body)
	}
	for _, c := range h.calls {
		if strings.Contains(c.sql, "speakers_map") {
			t.Errorf("write reads speakers_map: %s", c.sql)
		}
	}
}
