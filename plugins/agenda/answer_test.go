package main

import (
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"
)

func answerBody(extra map[string]string) string {
	v := url.Values{"token": {routeToken}, "action": {"confirm"}, "ft": {tokenIssuedAgo(time.Minute)}}
	for k, x := range extra {
		v.Set(k, x)
	}
	return v.Encode()
}

var confirmPage = "/cfp-confirm?cfp=%s&token=" + routeToken

func TestAnswerConfirm(t *testing.T) {
	inCall(t)
	h := newRouteHost(t)
	wantLocation(t, answer(t, post("/cfp/answer", answerBody(nil), nil)), strings.Replace(confirmPage, "%s", "confirmed", 1))
	if len(h.writes) != 1 || h.writes[0] != "answer" {
		t.Fatalf("writes = %v", h.writes)
	}
	a := h.answerArgs
	if len(a) != 3 || a[0] != tokenHashHex(routeToken) || a[2] != "confirmed" {
		t.Errorf("args = %v", a)
	}
	for _, v := range a {
		if v == routeToken {
			t.Error("raw token reached the database")
		}
	}
}

func TestAnswerDecline(t *testing.T) {
	inCall(t)
	h := newRouteHost(t)
	wantLocation(t, answer(t, post("/cfp/answer", answerBody(map[string]string{"action": "decline"}), nil)), strings.Replace(confirmPage, "%s", "declined", 1))
	if len(h.answerArgs) != 3 || h.answerArgs[2] != "declined" {
		t.Errorf("args = %v", h.answerArgs)
	}
}

func TestAnswerSecondIsAnswered(t *testing.T) {
	inCall(t)
	h := newRouteHost(t)
	h.answerRes, h.answerState = "false", "true"
	wantLocation(t, answer(t, post("/cfp/answer", answerBody(nil), nil)), strings.Replace(confirmPage, "%s", "answered", 1))
}

func TestAnswerExpired(t *testing.T) {
	inCall(t)
	h := newRouteHost(t)
	h.answerRes = "false"
	wantLocation(t, answer(t, post("/cfp/answer", answerBody(nil), nil)), strings.Replace(confirmPage, "%s", "expired", 1))
	if len(h.tokenOps) == 0 || h.tokenOps[len(h.tokenOps)-1] == "release" {
		t.Errorf("form token ops = %v: a refused answer keeps the token spent", h.tokenOps)
	}
}

func TestAnswerBadTokenNoSQL(t *testing.T) {
	inCall(t)
	h := newRouteHost(t)
	wantLocation(t, answer(t, post("/cfp/answer", answerBody(map[string]string{"token": "x"}), nil)), "/cfp-confirm?cfp=expired")
	if len(h.writes) != 0 {
		t.Errorf("writes = %v", h.writes)
	}
	if res := answer(t, post("/cfp/answer", answerBody(map[string]string{"action": "other"}), nil)); res.Status != 400 {
		t.Errorf("bad action = %d", res.Status)
	}
	if len(h.writes) != 0 {
		t.Errorf("writes = %v", h.writes)
	}
}

func TestAnswerCallClosedStillWorks(t *testing.T) {
	fixedClock(t, time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)) // long after the call closed
	h := newRouteHost(t)
	wantLocation(t, answer(t, post("/cfp/answer", answerBody(nil), nil)), strings.Replace(confirmPage, "%s", "confirmed", 1))
	if len(h.writes) != 1 {
		t.Errorf("writes = %v", h.writes)
	}
	h = newRouteHost(t)
	wantLocation(t, answer(t, post("/cfp/withdraw", editBody(nil), nil)), "/cfp-edit?cfp=closed&token="+routeToken)
}

func TestAnswerHoneypotStoresNothing(t *testing.T) {
	inCall(t)
	for name, body := range map[string]string{
		"honeypot": answerBody(map[string]string{"website": "x"}),
		"forged":   answerBody(map[string]string{"ft": "1.deadbeef"}),
	} {
		h := newRouteHost(t)
		wantLocation(t, answer(t, post("/cfp/answer", body, nil)), "/cfp-confirm?token="+routeToken)
		if len(h.writes) != 0 || len(h.tokenOps) != 0 {
			t.Errorf("%s: writes %v, token ops %v", name, h.writes, h.tokenOps)
		}
	}
}

func TestAnswerEarlyAnswersEarly(t *testing.T) {
	inCall(t)
	h := newRouteHost(t)
	wantLocation(t, answer(t, post("/cfp/answer", answerBody(map[string]string{"ft": tokenIssuedAgo(time.Second)}), nil)), "/cfp-confirm?cfp=early&token="+routeToken)
	if len(h.writes) != 0 || len(h.tokenOps) != 0 {
		t.Errorf("writes %v, token ops %v", h.writes, h.tokenOps)
	}
}

func TestAnswerMissingFormToken(t *testing.T) {
	inCall(t)
	h := newRouteHost(t)
	wantLocation(t, answer(t, post("/cfp/answer", answerBody(map[string]string{"ft": ""}), nil)), "/cfp-confirm?token="+routeToken)
	if len(h.writes) != 0 {
		t.Errorf("writes = %v", h.writes)
	}
}

func TestAnswerHostErrorRefundsToken(t *testing.T) {
	inCall(t)
	h := newRouteHost(t)
	h.answerRes = "false"
	inner := callHost
	callHost = func(fn string, args, out any) error {
		if fn == "db.query" && strings.Contains(args.(map[string]any)["sql"].(string), "SET used_at") {
			return errors.New("pq: secret relation")
		}
		return inner(fn, args, out)
	}
	res := answer(t, post("/cfp/answer", answerBody(nil), nil))
	wantLocation(t, res, strings.Replace(confirmPage, "%s", "error", 1))
	if strings.Contains(res.Headers["Location"], "secret") || h.tokenOps[len(h.tokenOps)-1] != "release" {
		t.Errorf("location %q, token ops %v", res.Headers["Location"], h.tokenOps)
	}
}
