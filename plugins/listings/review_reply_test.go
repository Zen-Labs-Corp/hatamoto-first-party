package main

import (
	"net/url"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

func replyReq(review string, v url.Values, key []byte) sdk.HTTPRequest {
	v.Set("b", signBack(key, back{P: "/account"}))
	v.Set("c", csrfFor(key, tokenHash(reportSID)))
	return sdk.HTTPRequest{Method: "POST", Pattern: "/c/reply/{review}", PathValues: map[string]string{"review": review}, Body: v.Encode(),
		Cookies: map[string]string{"sid": reportSID}, Headers: map[string]string{"origin": "https://shop.example"}}
}

func replyAnswer(t *testing.T, key []byte, r sdk.HTTPResponse) string {
	t.Helper()
	_, v := viewOf(t, key, location(t, r))
	return v.M
}

// replyHost knows the dashboard page and a signed-in contributor.
func replyHost(t *testing.T) *mailHost {
	h := manageHost(t, "/account")
	h.answer = func(c call) (string, error) {
		if strings.Contains(c.sql, "FROM lst_sessions") {
			return `{"id":3,"email":"mgr@example.com"}`, nil
		}
		return "null", nil
	}
	return h
}

func TestReplyRefusesAReplyWithALinkOrWithoutText(t *testing.T) {
	for name, text := range map[string]string{
		"link":  "Thanks, see www.example.com for more.",
		"empty": "   ",
		"long":  strings.Repeat("x", 2001),
	} {
		h := replyHost(t)
		key, _ := hmacSecret()
		r := serveSessionPost(replyReq("7", url.Values{"text": {text}}, key), replyAction("7"))
		if got := replyAnswer(t, key, r); got != "reply_invalid" {
			t.Errorf("%s: answer %q", name, got)
		}
		if countStmts(h, "INSERT INTO lst_review_replies") != 0 {
			t.Errorf("%s: wrote", name)
		}
	}
}

func TestReplyWithoutAnApprovedClaimIsNotAllowed(t *testing.T) {
	h := replyHost(t)
	key, _ := hmacSecret()
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if a, _ := args.(map[string]any); fn == sdk.FnDBExec && strings.Contains(a["sql"].(string), "lst_review_replies") && out != nil {
			inner(fn, args, nil) // record the call
			return jsonInto(`{"rows_affected":0}`, out)
		}
		return inner(fn, args, out)
	}
	t.Cleanup(func() { callHost = inner })
	r := serveSessionPost(replyReq("7", url.Values{"text": {"Thank you."}}, key), replyAction("7"))
	if got := replyAnswer(t, key, r); got != "not_allowed" {
		t.Errorf("answer %q", got)
	}
	var guarded bool
	for _, c := range h.dbCalls() {
		guarded = guarded || (strings.Contains(c.sql, "INSERT INTO lst_review_replies") && strings.Contains(c.sql, "k.status = 'approved'") && strings.Contains(c.sql, "x.status = 'published'"))
	}
	if !guarded {
		t.Error("the write is not guarded by the claim and the published status")
	}
	if r := serveSessionPost(replyReq("x", url.Values{"text": {"Thank you."}}, key), replyAction("x")); replyAnswer(t, key, r) != "not_allowed" {
		t.Error("a bad review id is allowed")
	}
}

func TestReplyRouteNeedsTheCSRFField(t *testing.T) {
	h := replyHost(t)
	key, _ := hmacSecret()
	req := replyReq("7", url.Values{"text": {"Thank you."}}, key)
	req.Body = strings.Replace(req.Body, "c="+csrfFor(key, tokenHash(reportSID)), "c=wrong", 1)
	r, ok := serveContributors(req)
	if !ok || r.Status != 400 {
		t.Fatalf("ok %v status %d, want 400", ok, r.Status)
	}
	if countStmts(h, "INSERT INTO lst_review_replies") != 0 {
		t.Error("wrote without a valid c")
	}
}

func TestDashboardReviewItemsCarryTheFormsAndNoRemoveControl(t *testing.T) {
	rows := `[{"status":"approved","name":"Entry One","path":"/e/one","rating_avg":4.0,"rating_count":2,"messages":0,"reviews":[
{"id":11,"stars":5,"name":"Sam","month":"2026-11","body":"Lovely visit.","reply":""},
{"id":12,"stars":2,"name":"Pat","month":"2026-10","body":"Slow.","reply":"We are sorry."}]}]`
	dashHost(t, true, rows, "null", nil)
	out, _ := searchPage(dashCtx("", true, dashBlock("")))
	html := renderSection(t, "contributor_dashboard", out.Blocks[0].Content)
	for _, want := range []string{`action="/p/listings/c/reply/11"`, `action="/p/listings/c/reply/12"`, `action="/p/listings/r/report"`, "★★★★★", "★★☆☆☆",
		`value="We are sorry."`, ">Reply</button>", ">Save reply</button>", "Report this review", `name="review" value="11"`, `name="target" value="review"`,
		"only the site owner removes reviews"} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	for _, banned := range []string{"/remove", "/hide", "Remove", "Hide"} {
		if strings.Contains(html, banned) {
			t.Errorf("html offers %q", banned)
		}
	}
}
