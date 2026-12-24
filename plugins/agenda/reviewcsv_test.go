package main

import (
	"encoding/csv"
	"errors"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// csvHost answers the CSV statement; speaker columns only for statements that read speakers_map.
func csvHost(t *testing.T, settings, title string) *[]string {
	t.Helper()
	var sqls []string
	callHost = func(fn string, args, out any) error {
		switch fn {
		case "settings.get":
			return jsonInto(settings, out)
		case "db.query":
			q := args.(map[string]any)["sql"].(string)
			sqls = append(sqls, q)
			speaker := ""
			if strings.Contains(q, "speakers_map") {
				speaker = `,"name":"` + seedName + `","email":"` + seedEmail + `","bio":"` + seedBio + `","links":["` + seedLink + `","https://b.example.org"]`
			}
			return fakeCell(out, `[{"id":1,"title":"`+title+`","format":"Talk","level":"","track":"Web","status":"submitted","mean":4.5,"reviews":2,"means":{"Clarity":4,"Relevance":5}`+speaker+`}]`)
		}
		t.Fatalf("unexpected host call %q", fn)
		return nil
	}
	return &sqls
}

func csvReq(u *sdk.HTTPUser) sdk.HTTPRequest {
	return adminReq("/admin/proposals.csv", "/admin/proposals.csv", u, nil, nil)
}

func records(t *testing.T, body string) [][]string {
	t.Helper()
	recs, err := csv.NewReader(strings.NewReader(body)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

func TestCSVAnonymousHasNoSpeakerColumns(t *testing.T) {
	sqls := csvHost(t, `{"review_criteria":["Relevance","Clarity"]}`, "Talk one")
	res := call(t, csvReq(editor))
	if res.Status != 200 || res.Headers["Content-Type"] != "text/csv; charset=utf-8" ||
		res.Headers["Content-Disposition"] != `attachment; filename="proposals.csv"` {
		t.Fatalf("status %d headers %v", res.Status, res.Headers)
	}
	recs := records(t, res.Body)
	want := "id,title,format,level,track,status,mean,reviews,Relevance mean,Clarity mean"
	if strings.Join(recs[0], ",") != want {
		t.Errorf("header = %v", recs[0])
	}
	if strings.Join(recs[1], ",") != "1,Talk one,Talk,,Web,submitted,4.50,2,5.00,4.00" {
		t.Errorf("row = %v", recs[1])
	}
	noSeed(t, "csv", res.Body)
	for _, q := range *sqls {
		if strings.Contains(q, "speakers_map") {
			t.Errorf("anonymous CSV reads speakers_map: %s", q)
		}
	}
}

func TestCSVRevealDoesNotAddSpeakerColumns(t *testing.T) {
	h := newReviewHost(t, reviewSettings)
	h.revealed[1] = true
	csvHostOver := callHost
	callHost = func(fn string, args, out any) error {
		if fn == "db.query" && strings.Contains(args.(map[string]any)["sql"].(string), "jsonb_object_agg(criterion, m)") {
			return fakeCell(out, `[{"id":1,"title":"T","status":"submitted","reviews":2,"means":{}}]`)
		}
		return csvHostOver(fn, args, out)
	}
	res := call(t, csvReq(editor))
	noSeed(t, "csv", res.Body)
	if strings.Contains(res.Body, "email") {
		t.Errorf("speaker columns: %s", res.Body)
	}
}

func TestCSVNotAnonymousAddsSpeakerColumns(t *testing.T) {
	csvHost(t, `{"anonymous_review":false}`, "T")
	recs := records(t, call(t, csvReq(editor)).Body)
	if got := strings.Join(recs[0][len(recs[0])-4:], ","); got != "name,email,bio,links" {
		t.Errorf("header = %v", recs[0])
	}
	last := recs[1][len(recs[1])-4:]
	if last[0] != seedName || last[1] != seedEmail || last[2] != seedBio || last[3] != seedLink+" https://b.example.org" {
		t.Errorf("speaker cells = %v", last)
	}
}

func TestCSVFormulaCellsAreQuoted(t *testing.T) {
	csvHost(t, `{}`, "=cmd()")
	recs := records(t, call(t, csvReq(editor)).Body)
	if recs[1][1] != "'=cmd()" {
		t.Errorf("title cell = %q", recs[1][1])
	}
	for _, c := range []string{"+1", "-1", "@x", "\tx", "\rx"} {
		if csvCell(c) != "'"+c {
			t.Errorf("csvCell(%q) = %q", c, csvCell(c))
		}
	}
	if csvCell("plain") != "plain" || csvCell("") != "" {
		t.Error("plain cells changed")
	}
}

func TestCSVCriteriaFollowSettingsOrder(t *testing.T) {
	csvHost(t, `{"review_criteria":["Fit","Depth","Clarity"]}`, "T")
	recs := records(t, call(t, csvReq(editor)).Body)
	if got := strings.Join(recs[0][8:], ","); got != "Fit mean,Depth mean,Clarity mean" {
		t.Errorf("criteria columns = %q", got)
	}
}

func TestCSVRefusalsAndErrors(t *testing.T) {
	csvHost(t, `{}`, "T")
	if res := call(t, csvReq(nil)); res.Status != 403 {
		t.Errorf("nil user = %d", res.Status)
	}
	callHost = func(fn string, args, out any) error {
		if fn == "settings.get" {
			return jsonInto(`{}`, out)
		}
		return errors.New("pq: secret relation")
	}
	res := call(t, csvReq(editor))
	if res.Status != 503 || res.Body != "unavailable" {
		t.Errorf("host error = %d %q", res.Status, res.Body)
	}
}
