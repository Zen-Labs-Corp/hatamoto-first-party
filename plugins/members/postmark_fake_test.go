package main

import (
	"encoding/json"
	"net/url"
	"strings"
	"time"
)

// pmFake is Postmark for tests: batch, batchWithTemplates, templates and
// outbound search. Each request advances *clock by rtt.
type pmFake struct {
	clock           *time.Time
	rtt             time.Duration
	templates       map[string]map[string]string // alias -> Subject, HtmlBody, TextBody
	refuseTemplates bool                         // POST /templates answers 422 with code 1105
	posted          map[string]int               // hm_send code -> times posted to any send endpoint
	accepted        map[string]string            // code -> MessageID, searchable
	recipients      map[string]string            // code -> recipient, for the search answer
	rejectSend      int                          // error code for every row of a template send, when non-zero
	searchErr       int                          // status for GET /messages/outbound when non-zero
	reqs            []fetchReq
}

func newPMFake(clock *time.Time) *pmFake {
	return &pmFake{
		clock: clock, templates: map[string]map[string]string{},
		posted: map[string]int{}, accepted: map[string]string{}, recipients: map[string]string{},
	}
}

func (f *pmFake) answer(r fetchReq) fetchResp {
	f.reqs = append(f.reqs, r)
	if f.clock != nil {
		*f.clock = f.clock.Add(f.rtt)
	}
	u, _ := url.Parse(r.URL)
	path := u.Path
	switch {
	case r.Method == "POST" && path == "/email/batch":
		var in []pmMsg
		if json.Unmarshal([]byte(r.Body), &in) != nil {
			return fetchResp{Status: 422, Body: `{"ErrorCode":402}`}
		}
		rows := make([]map[string]any, len(in))
		for i, m := range in {
			rows[i] = f.accept(m.Metadata["hm_send"], m.To)
		}
		return fetchResp{Status: 200, Body: mustJSON(rows)}
	case r.Method == "POST" && path == "/email/batchWithTemplates":
		var in struct{ Messages []pmTplMsg }
		if json.Unmarshal([]byte(r.Body), &in) != nil {
			return fetchResp{Status: 422, Body: `{"ErrorCode":402}`}
		}
		rows := make([]map[string]any, len(in.Messages))
		for i, m := range in.Messages {
			if f.rejectSend != 0 {
				rows[i] = map[string]any{"ErrorCode": f.rejectSend, "Message": "refused"}
				continue
			}
			if _, ok := f.templates[m.TemplateAlias]; !ok {
				rows[i] = map[string]any{"ErrorCode": 1101, "Message": "template not found"}
				continue
			}
			rows[i] = f.accept(m.Metadata["hm_send"], m.To)
		}
		return fetchResp{Status: 200, Body: mustJSON(rows)}
	case r.Method == "POST" && path == "/templates":
		var in map[string]string
		_ = json.Unmarshal([]byte(r.Body), &in)
		if f.refuseTemplates {
			return fetchResp{Status: 422, Body: `{"ErrorCode":1105,"Message":"limit"}`}
		}
		if in["Name"] == "" || in["Alias"] == "" {
			return fetchResp{Status: 422, Body: `{"ErrorCode":1120,"Message":"missing field"}`}
		}
		f.templates[in["Alias"]] = map[string]string{"Subject": in["Subject"], "HtmlBody": in["HtmlBody"], "TextBody": in["TextBody"]}
		return fetchResp{Status: 200, Body: mustJSON(map[string]any{"TemplateId": len(f.templates), "Alias": in["Alias"], "Active": true})}
	case strings.HasPrefix(path, "/templates/"):
		alias := strings.TrimPrefix(path, "/templates/")
		t, ok := f.templates[alias]
		if !ok {
			return fetchResp{Status: 422, Body: `{"ErrorCode":1101,"Message":"not found"}`}
		}
		if r.Method == "DELETE" {
			delete(f.templates, alias)
			return fetchResp{Status: 200, Body: `{"ErrorCode":0,"Message":"removed"}`}
		}
		return fetchResp{Status: 200, Body: mustJSON(map[string]any{"Alias": alias, "Subject": t["Subject"]})}
	case r.Method == "GET" && path == "/messages/outbound":
		if f.searchErr != 0 {
			return fetchResp{Status: f.searchErr, Body: "{}"}
		}
		want := u.Query().Get("metadata_hm_send")
		var msgs []map[string]any
		if id, ok := f.accepted[want]; ok {
			msgs = append(msgs, map[string]any{
				"MessageID": id, "Recipients": []string{f.recipients[want]},
				"Metadata": map[string]string{"hm_send": want},
			})
		}
		return fetchResp{Status: 200, Body: mustJSON(map[string]any{"TotalCount": len(msgs), "Messages": msgs})}
	}
	return fetchResp{Status: 404, Body: "{}"}
}

func (f *pmFake) accept(code, to string) map[string]any {
	f.posted[code]++
	f.accepted[code] = "pm-" + code
	f.recipients[code] = to
	return map[string]any{"ErrorCode": 0, "Message": "OK", "MessageID": "pm-" + code, "To": to}
}
