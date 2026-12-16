package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
)

var listUnsubValue = regexp.MustCompile(`^<https://example\.org/p/members/unsubscribe\?t=([0-9a-f]{32}\.[0-9a-f]{32})>$`)

// TestListHeaders sends a queued issue through the real adapters and reads the
// captured requests: every provider message carries the RFC 8058 pair, whose
// token is the signed token of that send (ISC-9); site mail, which cannot set
// headers, carries the same link and the postal address in the body (D1); every
// footer has the postal address.
func TestListHeaders(t *testing.T) {
	const base = `"postal_address":"1 Main St","sender_email":"news@example.org",`
	type msg struct {
		code    string
		to      string
		headers map[string]string
		html    string
		text    string
	}
	for _, tc := range []struct {
		name, settings string
		answer         func(r fetchReq) fetchResp
		parse          func(t *testing.T, r fetchReq) []msg
	}{
		{"postmark", `{` + base + `"email_provider":"postmark","postmark_token":"tok","postmark_stream":"broadcast"}`, answerPM,
			func(t *testing.T, r fetchReq) []msg {
				var out []msg
				if r.URL == pmTplURL {
					// A template message: fill the stored template with the reader's model.
					var tin struct{ Messages []pmTplMsg }
					if err := json.Unmarshal([]byte(r.Body), &tin); err != nil {
						t.Fatal(err)
					}
					for _, m := range tin.Messages {
						tpl := pmDefault.templates[m.TemplateAlias]
						h := map[string]string{}
						for _, x := range m.Headers {
							h[x.Name] = x.Value
						}
						out = append(out, msg{m.Metadata["hm_send"], m.To, h, fill(tpl["HtmlBody"], m.TemplateModel), fill(tpl["TextBody"], m.TemplateModel)})
					}
					return out
				}
				if r.URL != pmURL {
					return nil
				}
				var in []pmMsg
				if err := json.Unmarshal([]byte(r.Body), &in); err != nil {
					t.Fatal(err)
				}
				for _, m := range in {
					h := map[string]string{}
					for _, x := range m.Headers {
						h[x.Name] = x.Value
					}
					out = append(out, msg{m.Metadata["hm_send"], m.To, h, m.HTMLBody, m.TextBody})
				}
				return out
			}},
		{"ses", `{` + base + `"email_provider":"ses","ses_region":"us-east-1","ses_access_key_id":"AKIDEXAMPLE","ses_secret_key":"secret"}`,
			func(fetchReq) fetchResp { return fetchResp{Status: 200, Body: `{"MessageId":"mid"}`} },
			func(t *testing.T, r fetchReq) []msg {
				var m sesMsg
				if err := json.Unmarshal([]byte(r.Body), &m); err != nil {
					t.Fatal(err)
				}
				h := map[string]string{}
				for _, x := range m.Content.Simple.Headers {
					h[x.Name] = x.Value
				}
				return []msg{{m.EmailTags[0].Value, m.Destination.ToAddresses[0], h, m.Content.Simple.Body.HTML.Data, m.Content.Simple.Body.Text.Data}}
			}},
		{"mailgun", `{` + base + `"email_provider":"mailgun","mailgun_key":"key","mailgun_domain":"mg.example.org","mailgun_region":"us"}`,
			func(fetchReq) fetchResp { return fetchResp{Status: 200, Body: `{"id":"<x>"}`} },
			func(t *testing.T, r fetchReq) []msg {
				f := parseForm(t, r)
				return []msg{{f["v:hm_send"], f["to"], map[string]string{
					"List-Unsubscribe": f["h:List-Unsubscribe"], "List-Unsubscribe-Post": f["h:List-Unsubscribe-Post"],
				}, f["html"], f["text"]}}
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, m := queueFixture(t, 3, &qprov{})
			providerFn = pickProvider
			h.settings = tc.settings
			h.answer = tc.answer
			sendTick(newBudget())
			if m.count("sent") != 3 {
				t.Fatalf("%s: %d sent (%s), logs %v", tc.name, m.count("sent"), m.states(), h.logs)
			}
			var got []msg
			for _, r := range h.reqs {
				got = append(got, tc.parse(t, r)...)
			}
			if len(got) != 3 {
				t.Fatalf("%d messages captured, want 3", len(got))
			}
			for _, g := range got {
				mm := listUnsubValue.FindStringSubmatch(g.headers["List-Unsubscribe"])
				if mm == nil {
					t.Fatalf("List-Unsubscribe %q", g.headers["List-Unsubscribe"])
				}
				if g.headers["List-Unsubscribe-Post"] != "List-Unsubscribe=One-Click" {
					t.Errorf("List-Unsubscribe-Post %q", g.headers["List-Unsubscribe-Post"])
				}
				if code, ok := verifyTok(unsubKey(), kindListUnsub, mm[1]); !ok || code != g.code {
					t.Errorf("the token is not the signed token of send %s", g.code)
				}
				for part, body := range map[string]string{"html": g.html, "text": g.text} {
					if !strings.Contains(body, "1 Main St") || !strings.Contains(body, "/p/members/unsubscribe?t="+mm[1]) {
						t.Errorf("%s part: no postal address or unsubscribe link", part)
					}
				}
			}
		})
	}

	t.Run("site", func(t *testing.T) {
		h, m := queueFixture(t, 3, &qprov{})
		providerFn = pickProvider
		h.settings = `{"postal_address":"1 Main St"}`
		h.quota = 1200
		sendTick(newBudget())
		if m.count("sent") != 3 || len(h.mails) != 3 || len(h.reqs) != 0 {
			t.Fatalf("%d sent, %d mails, %d requests", m.count("sent"), len(h.mails), len(h.reqs))
		}
		for i, mail := range h.mails {
			code := fmt.Sprintf("%032x", i+1)
			want := "https://example.org/p/members/unsubscribe?t=" + signTok(unsubKey(), kindListUnsub, code)
			for _, part := range []string{"html", "text"} {
				body, _ := mail[part].(string)
				if !strings.Contains(body, want) || !strings.Contains(body, "1 Main St") {
					t.Errorf("mail %d %s: no unsubscribe link or postal address", i, part)
				}
			}
		}
	})
}
