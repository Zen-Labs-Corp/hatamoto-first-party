package main

import (
	"encoding/base64"
	"mime"
	"mime/multipart"
	"strings"
	"testing"
)

func mgSettings(region string) nlSettings {
	var s nlSettings
	s.Provider, s.MGKey, s.MGDomain, s.MGRegion = "mailgun", "key-secret", "mg.example.com", region
	s.SenderName, s.SenderEmail = "The Site", "news@example.com"
	return s
}

func parseForm(t *testing.T, r fetchReq) map[string]string {
	t.Helper()
	_, params, err := mime.ParseMediaType(r.Headers["Content-Type"])
	if err != nil {
		t.Fatal(err)
	}
	mr := multipart.NewReader(strings.NewReader(r.Body), params["boundary"])
	f := map[string]string{}
	for {
		part, err := mr.NextPart()
		if err != nil {
			return f
		}
		var sb strings.Builder
		buf := make([]byte, 4096)
		for {
			n, err := part.Read(buf)
			sb.Write(buf[:n])
			if err != nil {
				break
			}
		}
		f[part.FormName()] = sb.String()
	}
}

// Mailgun is called once per recipient: %recipient.x% is not documented for
// h: headers, so each message carries its own List-Unsubscribe pair.
func TestAdapterMailgun(t *testing.T) {
	h := useNLHost(t)
	useClock(t, clock0)
	h.answer = func(fetchReq) fetchResp { return fetchResp{Status: 200, Body: `{"id":"<mid@mg>","message":"Queued."}`} }
	p, err := pickProvider(mgSettings("us"))
	if err != nil {
		t.Fatal(err)
	}
	msgs := testMsgs(30, 10)
	batches := p.chunk(msgs)
	if len(batches) != 30 {
		t.Fatalf("%d batches for 30 messages", len(batches))
	}
	for _, b := range batches {
		for _, r := range p.send(b, testBudget(t)) {
			if r.Outcome != outSent || r.MessageID != "<mid@mg>" {
				t.Fatalf("result %+v", r)
			}
		}
	}
	if len(h.reqs) != 30 {
		t.Fatalf("%d calls", len(h.reqs))
	}
	r := h.reqs[0]
	if r.URL != "https://api.mailgun.net/v3/mg.example.com/messages" ||
		r.Headers["Authorization"] != "Basic "+base64.StdEncoding.EncodeToString([]byte("api:key-secret")) || r.TimeoutMS == 0 {
		t.Errorf("request %s %v", r.URL, r.Headers)
	}
	f := parseForm(t, r)
	if f["to"] != msgs[0].To || f["from"] != "The Site <news@example.com>" || f["o:tracking"] != "no" ||
		f["h:List-Unsubscribe"] == "" || f["h:List-Unsubscribe-Post"] != "List-Unsubscribe=One-Click" || f["v:hm_send"] != msgs[0].Code {
		t.Errorf("form %v", f)
	}

	h.reqs = nil
	pe, _ := pickProvider(mgSettings("eu"))
	pe.send(batches[0], testBudget(t))
	if !strings.HasPrefix(h.reqs[0].URL, "https://api.eu.mailgun.net/v3/") {
		t.Errorf("eu url %s", h.reqs[0].URL)
	}
}

func TestAdapterMailgunOutcomes(t *testing.T) {
	h := useNLHost(t)
	useClock(t, clock0)
	p := mailgun{mgSettings("us")}
	h.resp = []fetchResp{{Status: 401}, {Status: 400}, {Status: 429}, {Status: 502}, {Code: "timeout"}}
	for i, w := range []string{outBlocked, outFailed, outRetry, outRetry, outUnknown} {
		r := p.send(testMsgs(1, 1), testBudget(t))
		if len(r) != 1 || r[0].Outcome != w || strings.Contains(r[0].Reason, "key-secret") {
			t.Errorf("call %d: %+v, want %s", i, r, w)
		}
	}
}
