package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const twoDue = `[{"quote_id":7,"version":2,"day":3,"ref":"Q-1042","name":"Priya Shah","email":"priya@example.com","mailed_at":"2027-01-01T10:00:00Z","valid_until":"2027-01-21"},` +
	`{"quote_id":8,"version":1,"day":3,"ref":"Q-1043","name":"Sam Lee","email":"sam@example.com","mailed_at":"2027-01-01T11:00:00Z","valid_until":"2027-01-21"}]`

func maintainHost(t *testing.T) *fakeHost {
	t.Helper()
	h := newFakeHost(t)
	h.settings = `{}`
	h.siteInfo = `{"title":"Test site","time_zone":"Europe/London"}`
	fixedNow(t, time.Date(2027, 1, 4, 11, 0, 0, 0, time.UTC))
	return h
}

func TestMaintainFollowupArgsAndClaims(t *testing.T) {
	h := maintainHost(t)
	h.answer = func(c call) (string, error) {
		if c.sql == dueFollowupsSQL {
			return twoDue, nil
		}
		return "[]", nil
	}
	if err := onCronMaintain(sdk.CronEvent{Name: "maintain"}); err != nil {
		t.Fatal(err)
	}
	var list *call
	claims := 0
	for _, c := range h.dbCalls() {
		switch c.sql {
		case dueFollowupsSQL:
			list = &c
		case claimFollowupSQL:
			claims++
		}
	}
	if list == nil || list.args[0] != "[3,7]" || list.args[1] != now() || list.args[2] != "Europe/London" {
		t.Fatalf("follow-up list call = %+v", list)
	}
	if claims != 2 || len(h.mails) != 2 {
		t.Fatalf("claims %d, mails %d, want 2 and 2", claims, len(h.mails))
	}
	if subj, _ := h.mails[0]["subject"].(string); subj != "Your quote Q-1042 is waiting" {
		t.Errorf("subject = %q", subj)
	}
	text, _ := h.mails[0]["text"].(string)
	if !strings.Contains(text, "sent on 1 January 2027") || strings.Contains(text, "/quote") || strings.Contains(text, "http") {
		t.Errorf("mail text = %q", text)
	}
}

func TestMaintainClaimLostSendsNothing(t *testing.T) {
	h := maintainHost(t)
	h.answer = func(c call) (string, error) {
		if c.sql == dueFollowupsSQL {
			return twoDue, nil
		}
		return "[]", nil
	}
	h.affected = func(call) int64 { return 0 }
	if err := onCronMaintain(sdk.CronEvent{}); err != nil || len(h.mails) != 0 {
		t.Errorf("claim lost: err %v, mails %d", err, len(h.mails))
	}
}

func TestMaintainMailFailureDoesNotStopTheRest(t *testing.T) {
	h := maintainHost(t)
	h.mailErr = &sdk.HostError{Code: sdk.ErrRateLimited, Message: "limit"}
	h.answer = func(c call) (string, error) {
		if c.sql == dueFollowupsSQL {
			return twoDue, nil
		}
		return "[]", nil
	}
	if err := onCronMaintain(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if len(h.mails) != 2 {
		t.Errorf("mail attempts = %d, want 2", len(h.mails))
	}
	logs := strings.Join(h.logs, "\n")
	if strings.Count(logs, "follow-up mail not sent") != 2 || strings.Contains(logs, "priya") || strings.Contains(logs, "Priya") {
		t.Errorf("logs = %q", logs)
	}
}

func TestMaintainExpiry(t *testing.T) {
	h := maintainHost(t)
	h.answer = func(c call) (string, error) {
		if c.sql == dueExpirySQL {
			return `[{"quote_id":7,"request_id":5,"version":2,"ref":"Q-1042","name":"Priya Shah","email":"priya@example.com","valid_until":"2027-01-03"},` +
				`{"quote_id":8,"request_id":6,"version":1,"ref":"Q-1043","name":"Sam Lee","email":"","valid_until":"2027-01-03"}]`, nil
		}
		return "[]", nil
	}
	if err := onCronMaintain(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	var expire []call
	for _, c := range h.dbCalls() {
		if c.sql == expireSQL {
			expire = append(expire, c)
		}
	}
	if len(expire) != 2 || expire[0].args[0] != int64(5) || expire[0].args[1] != int64(7) || expire[0].args[2] != 2 || expire[0].args[3] != now() {
		t.Fatalf("expire calls = %+v", expire)
	}
	// The customer without an email gets no mail.
	if len(h.mails) != 1 {
		t.Fatalf("mails = %d, want 1", len(h.mails))
	}
	if subj, _ := h.mails[0]["subject"].(string); subj != "Your quote Q-1042 has expired" {
		t.Errorf("subject = %q", subj)
	}
}

func TestMaintainSettingsErrorMakesNoDBCalls(t *testing.T) {
	h := maintainHost(t)
	h.settings = ""
	if err := onCronMaintain(sdk.CronEvent{}); err != nil {
		t.Errorf("err = %v, want nil", err)
	}
	if len(h.dbCalls()) != 0 {
		t.Errorf("db calls = %d", len(h.dbCalls()))
	}
}

func TestMaintainListErrorsAreLoggedNotReturned(t *testing.T) {
	h := maintainHost(t)
	h.answer = func(call) (string, error) { return "", errors.New("boom") }
	if err := onCronMaintain(sdk.CronEvent{}); err != nil {
		t.Errorf("err = %v, want nil", err)
	}
	if len(h.mails) != 0 || len(h.logs) < 2 {
		t.Errorf("mails %d, logs %v", len(h.mails), h.logs)
	}
}

func TestMaintainNoFollowupDaysSkipsTheQuery(t *testing.T) {
	h := maintainHost(t)
	h.settings = `{"follow_up_days":[]}`
	_ = onCronMaintain(sdk.CronEvent{})
	for _, c := range h.dbCalls() {
		if c.sql == dueFollowupsSQL {
			t.Error("the follow-up query ran with no days")
		}
	}
}

func TestMaintainSQLGuardWords(t *testing.T) {
	for _, q := range []string{dueExpirySQL, expireSQL, dueFollowupsSQL, claimFollowupSQL, dueReviewsSQL, claimReviewSQL} {
		assertGuardWords(t, q)
	}
}

const twoReviews = `[{"request_id":11,"name":"Priya Shah","email":"priya@example.com"},{"request_id":12,"name":"Sam Lee","email":"sam@example.com"}]`

func reviewHost(t *testing.T, settings string) *fakeHost {
	h := maintainHost(t)
	h.settings = settings
	h.entity = func(map[string]any) (string, error) { return `{"url":"https://example.com/quote"}`, nil }
	h.answer = func(c call) (string, error) {
		if c.sql == dueReviewsSQL {
			return twoReviews, nil
		}
		return "[]", nil
	}
	return h
}

func reviewCalls(h *fakeHost) (lists, claims []call) {
	for _, c := range h.dbCalls() {
		switch c.sql {
		case dueReviewsSQL:
			lists = append(lists, c)
		case claimReviewSQL:
			claims = append(claims, c)
		}
	}
	return lists, claims
}

func TestMaintainReviewMails(t *testing.T) {
	h := reviewHost(t, `{"review_link":"https://g.page/r/x"}`)
	if err := onCronMaintain(sdk.CronEvent{Name: "maintain"}); err != nil {
		t.Fatal(err)
	}
	lists, claims := reviewCalls(h)
	if len(lists) != 1 || lists[0].args[0] != now().Add(-7*24*time.Hour) {
		t.Fatalf("list calls = %+v", lists)
	}
	if len(claims) != 2 || len(h.mails) != 2 {
		t.Fatalf("claims %d, mails %d, want 2 and 2", len(claims), len(h.mails))
	}
	for i, c := range claims {
		hash, _ := c.args[1].(string)
		if len(hash) != 64 || c.args[2] != now() {
			t.Errorf("claim args = %v", c.args)
		}
		text, _ := h.mails[i]["text"].(string)
		_, tok, ok := strings.Cut(text, "https://example.com/p/quotes/optout?t=")
		if !ok || hashToken(tok[:tokenLen]) != hash {
			t.Errorf("the mail link does not match the claim: %q", text)
		}
		hd, _ := h.mails[i]["headers"].(map[string]string)
		if hd[sdk.HeaderListUnsubscribePost] != sdk.ListUnsubscribeOneClick || hd[sdk.HeaderListUnsubscribe] == "" {
			t.Errorf("headers = %v", h.mails[i]["headers"])
		}
		if u := hd[sdk.HeaderListUnsubscribe]; !strings.HasSuffix(u, "&h=1>") || strings.Contains(text, "&h=1") {
			t.Errorf("header URL %q or body link marked wrongly", u)
		}
		if subj, _ := h.mails[i]["subject"].(string); subj != "How did we do?" {
			t.Errorf("subject = %q", subj)
		}
	}
}

func TestMaintainReviewClaimLostSendsNothing(t *testing.T) {
	h := reviewHost(t, `{"review_link":"https://g.page/r/x"}`)
	h.affected = func(call) int64 { return 0 }
	if err := onCronMaintain(sdk.CronEvent{}); err != nil || len(h.mails) != 0 {
		t.Errorf("claim lost: err %v, mails %d", err, len(h.mails))
	}
}

func TestMaintainReviewOffOrNoLink(t *testing.T) {
	for _, settings := range []string{`{"review_link":"https://g.page/r/x","review_request":false}`, `{}`, `{"review_link":"ftp://x"}`} {
		h := reviewHost(t, settings)
		if err := onCronMaintain(sdk.CronEvent{}); err != nil {
			t.Fatal(err)
		}
		if lists, _ := reviewCalls(h); len(lists) != 0 || len(h.mails) != 0 {
			t.Errorf("%s: review step ran", settings)
		}
	}
}

func TestMaintainReviewUnknownOrigin(t *testing.T) {
	h := reviewHost(t, `{"review_link":"https://g.page/r/x"}`)
	h.entity = nil
	if err := onCronMaintain(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	lists, claims := reviewCalls(h)
	if len(lists) != 0 || len(claims) != 0 || len(h.mails) != 0 {
		t.Error("the review step ran without a site origin")
	}
	warned := false
	for _, l := range h.logs {
		warned = warned || strings.Contains(l, "site address is unknown")
	}
	if !warned {
		t.Errorf("no warning: %v", h.logs)
	}
}

func TestMaintainReviewMailRefusedReleasesClaim(t *testing.T) {
	cases := []struct {
		err     error
		release bool
	}{
		{&sdk.HostError{Code: sdk.ErrRateLimited}, true},
		{&sdk.HostError{Code: sdk.ErrUnavailable}, true},
		{&sdk.HostError{Code: sdk.ErrInternal}, false},
		{errors.New("boom"), false},
	}
	for _, c := range cases {
		h := reviewHost(t, `{"review_link":"https://g.page/r/x"}`)
		h.mailErr = c.err
		if err := onCronMaintain(sdk.CronEvent{}); err != nil {
			t.Fatal(err)
		}
		released := 0
		for _, call := range h.dbCalls() {
			if call.sql == releaseReviewSQL {
				released++
			}
		}
		want := 0
		if c.release {
			want = 2
		}
		if released != want {
			t.Errorf("%v: released %d claims, want %d", c.err, released, want)
		}
	}
}
