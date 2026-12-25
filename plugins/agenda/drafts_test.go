package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// draftsHost answers the drafts queries by statement.
type draftsHost struct {
	unlinked, counts, speakers, sessions string
	fail                                 bool
	calls                                []string
}

func newDraftsHost(t *testing.T) *draftsHost {
	t.Helper()
	h := &draftsHost{
		unlinked: `false`,
		counts:   `{"accepted":24,"confirmed":22,"waiting":2}`,
		speakers: `[]`,
		sessions: `[]`,
	}
	fixedClock(t, writeAt)
	callHost = func(fn string, args, out any) error {
		h.calls = append(h.calls, fn)
		switch fn {
		case "settings.get":
			return jsonInto(`{"site_url":"https://example.org"}`, out)
		case sdk.FnEntitiesGet:
			return errors.New("no page")
		case sdk.FnEntitiesList:
			return jsonInto(`{"items":[],"next_cursor":""}`, out)
		case "db.query":
			if h.fail {
				return errors.New("down")
			}
			q := args.(map[string]any)["sql"].(string)
			cell := map[string]string{
				draftsUnlinkedSQL: h.unlinked, draftsCountsSQL: h.counts,
				draftSpeakersSQL: h.speakers, draftSessionsSQL: h.sessions,
			}[q]
			return fakeCell(out, cell)
		}
		t.Fatalf("unexpected host call %q", fn)
		return nil
	}
	return h
}

func getDrafts(u *sdk.HTTPUser) sdk.HTTPResponse {
	res, _ := serve(adminReq("/admin/drafts", "/admin/drafts", u, nil, nil))
	return res
}

type draftsReply struct {
	Counts   map[string]int `json:"counts"`
	Speakers stepPack       `json:"speakers"`
	Sessions stepPack       `json:"sessions"`
	NoOrigin bool           `json:"no_origin"`
}

func decodeDrafts(t *testing.T, res sdk.HTTPResponse) draftsReply {
	t.Helper()
	var d draftsReply
	if res.Status != 200 || json.Unmarshal([]byte(res.Body), &d) != nil {
		t.Fatalf("reply = %d %s", res.Status, res.Body)
	}
	return d
}

func TestDraftsEditorForbidden(t *testing.T) {
	h := newDraftsHost(t)
	for _, u := range []*sdk.HTTPUser{editor, nil} {
		if res := getDrafts(u); res.Status != 403 {
			t.Errorf("%+v = %d", u, res.Status)
		}
	}
	if len(h.calls) != 0 {
		t.Errorf("host called: %v", h.calls)
	}
}

func TestDraftsCounts(t *testing.T) {
	h := newDraftsHost(t)
	h.speakers = `[{"id":3,"name":"Ada","role":"","company":"","bio":"Bio","links":["https://a.example/x","javascript:1"]}]`
	h.sessions = `[{"id":5,"title":"Talk","abstract":"A","format":"Talk","level":"","track":"","speaker_entry":"e1"}]`
	d := decodeDrafts(t, getDrafts(ownerUser))
	if d.Counts["accepted"] != 24 || d.Counts["confirmed"] != 22 || d.Counts["waiting"] != 2 {
		t.Errorf("counts = %v", d.Counts)
	}
	if d.Speakers.Packed != 1 || d.Speakers.Left != 1 || d.Sessions.Packed != 1 || d.NoOrigin {
		t.Errorf("reply = %+v", d)
	}
	if got := d.Speakers.Inputs["batch_1"]; !strings.Contains(got, "https://a.example/x") || strings.Contains(got, "javascript") {
		t.Errorf("speaker batch = %s", got)
	}
	if d.Speakers.Inputs["step"] != "speakers" || d.Sessions.Inputs["step"] != "sessions" ||
		d.Sessions.Inputs["batch_1"] != `[{"id":5,"title":"Talk","abstract":"A","format":"Talk","speakers":["e1"]}]` {
		t.Errorf("inputs = %v %v", d.Speakers.Inputs, d.Sessions.Inputs)
	}
}

func TestDraftsLinksOnlyWhenUnlinked(t *testing.T) {
	h := newDraftsHost(t)
	getDrafts(ownerUser)
	for _, c := range h.calls {
		if c == sdk.FnEntitiesList {
			t.Fatal("listed entries with nothing unlinked")
		}
	}
	h.unlinked = `true`
	getDrafts(ownerUser)
	if !strings.Contains(strings.Join(h.calls, ","), sdk.FnEntitiesList) {
		t.Error("did not link")
	}
}

func TestDraftsDBErrorIs503(t *testing.T) {
	h := newDraftsHost(t)
	h.fail = true
	if res := getDrafts(ownerUser); res.Status != 503 || strings.Contains(res.Body, "down") {
		t.Errorf("reply = %d %s", res.Status, res.Body)
	}
}

func rowsJSON(n int, abstract string) string {
	var rows []string
	for i := 1; i <= n; i++ {
		rows = append(rows, fmt.Sprintf(`{"id":%d,"title":"Talk %d","abstract":%q,"format":"","level":"","track":"","speaker_entry":"e1"}`, i, i, abstract))
	}
	return "[" + strings.Join(rows, ",") + "]"
}

func TestDraftsPacksFifteenBatches(t *testing.T) {
	h := newDraftsHost(t)
	h.sessions = rowsJSON(20, strings.Repeat("x", 3000))
	d := decodeDrafts(t, getDrafts(ownerUser))
	if d.Sessions.Packed != 15 || d.Sessions.Left != 20 {
		t.Fatalf("packed %d left %d", d.Sessions.Packed, d.Sessions.Left)
	}
	if len(d.Sessions.Inputs) != 16 || d.Sessions.Inputs["batch_16"] != "" {
		t.Errorf("inputs = %d keys", len(d.Sessions.Inputs))
	}
	for k, v := range d.Sessions.Inputs {
		if k == "step" {
			continue
		}
		var arr []draftSession
		if len(v) > maxBatchBytes || json.Unmarshal([]byte(v), &arr) != nil || len(arr) == 0 {
			t.Errorf("%s: %d bytes, not a JSON array", k, len(v))
		}
	}
}

func TestDraftsPacksSeveralPerBatch(t *testing.T) {
	h := newDraftsHost(t)
	h.sessions = rowsJSON(10, "short")
	d := decodeDrafts(t, getDrafts(ownerUser))
	if d.Sessions.Packed != 10 || len(d.Sessions.Inputs) != 2 {
		t.Errorf("packed %d, inputs %d", d.Sessions.Packed, len(d.Sessions.Inputs))
	}
}

func TestDraftsShortensMultibyte(t *testing.T) {
	h := newDraftsHost(t)
	h.sessions = rowsJSON(1, strings.Repeat("é日", 2500))
	d := decodeDrafts(t, getDrafts(ownerUser))
	b := d.Sessions.Inputs["batch_1"]
	var arr []draftSession
	if d.Sessions.Packed != 1 || d.Sessions.Shortened != 1 || len(b) > maxBatchBytes || json.Unmarshal([]byte(b), &arr) != nil {
		t.Fatalf("reply = %+v (%d bytes)", d.Sessions, len(b))
	}
	if !strings.HasPrefix("é日é日é日", string([]rune(arr[0].Abstract)[:6])) {
		t.Errorf("abstract not cut on a rune boundary: %q", arr[0].Abstract[:12])
	}
}

func TestDraftsHeldTalkCounted(t *testing.T) {
	h := newDraftsHost(t)
	h.sessions = `[{"id":1,"title":"A","abstract":"","format":"","level":"","track":"","speaker_entry":""},` +
		`{"id":2,"title":"B","abstract":"","format":"","level":"","track":"","speaker_entry":"e2"}]`
	d := decodeDrafts(t, getDrafts(ownerUser))
	if d.Sessions.Held != 1 || d.Sessions.Packed != 1 || d.Sessions.Left != 1 {
		t.Errorf("sessions = %+v", d.Sessions)
	}
}

func TestDraftsReplyHasNoEmail(t *testing.T) {
	h := newDraftsHost(t)
	h.speakers = `[{"id":3,"name":"Ada","role":"","company":"","bio":"","links":[],"email":"ada@example.org"}]`
	h.sessions = rowsJSON(2, "talk")
	res := getDrafts(ownerUser)
	if strings.Contains(res.Body, "@") || strings.Contains(res.Body, `"email"`) {
		t.Errorf("reply carries an email: %s", res.Body)
	}
}

func TestDraftItemsHaveNoEmailField(t *testing.T) {
	for _, v := range []any{draftSpeaker{}, draftSession{}} {
		rt := reflect.TypeOf(v)
		for i := 0; i < rt.NumField(); i++ {
			if strings.Contains(strings.ToLower(rt.Field(i).Name+rt.Field(i).Tag.Get("json")), "mail") {
				t.Errorf("%s has field %s", rt.Name(), rt.Field(i).Name)
			}
		}
	}
	for _, q := range []string{draftSpeakersSQL, draftSessionsSQL} {
		if strings.Contains(strings.ToLower(q), "email") {
			t.Errorf("query reads the email column: %s", q)
		}
	}
}
