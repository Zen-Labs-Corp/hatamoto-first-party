package main

import (
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// With less than minCall left no request is made and the code is budget; with
// more, the timeout is explicit and cut to the budget.
func TestFetchBudgetCut(t *testing.T) {
	h := useNLHost(t)
	useClock(t, clock0)
	h.resp = []fetchResp{{Status: 200}, {Status: 200}}
	b := &budget{end: now().Add(minCall - time.Millisecond)}
	if r := doFetch(fetchReq{Method: "POST", URL: "https://x.example"}, b); r.Code != budgetCode || len(h.reqs) != 0 {
		t.Fatalf("resp %+v, %d requests", r, len(h.reqs))
	}
	if o, _, _ := classify(fetchResp{Code: budgetCode}); o != outRetry {
		t.Errorf("budget outcome %q", o)
	}
	if r := doFetch(fetchReq{Method: "POST", URL: "https://x.example"}, testBudget(t)); r.Status != 200 {
		t.Fatalf("resp %+v", r)
	}
	if h.reqs[0].TimeoutMS != int(callTimeout.Milliseconds()) {
		t.Errorf("timeout_ms %d", h.reqs[0].TimeoutMS)
	}
	b = &budget{end: now().Add(3 * time.Second)}
	doFetch(fetchReq{Method: "POST", URL: "https://x.example"}, b)
	if h.reqs[1].TimeoutMS != 2800 {
		t.Errorf("cut timeout_ms %d, want 2800", h.reqs[1].TimeoutMS)
	}
}

func TestHostCodeMapping(t *testing.T) {
	cases := []struct {
		r   fetchResp
		out string
	}{
		{fetchResp{Code: sdk.ErrRateLimited}, outRetry},
		{fetchResp{Code: sdk.ErrUnavailable}, outRetry},
		{fetchResp{Code: budgetCode}, outRetry},
		{fetchResp{Code: sdk.ErrTimeout}, outUnknown},
		{fetchResp{Code: sdk.ErrBlocked}, outFailed},
		{fetchResp{Code: sdk.ErrCapabilityDenied}, outFailed},
		{fetchResp{Code: sdk.ErrInvalidArgument}, outFailed},
		{fetchResp{Status: 429}, outRetry},
		{fetchResp{Status: 503}, outRetry},
		{fetchResp{Status: 400}, outFailed},
		{fetchResp{Status: 401}, outBlocked},
		{fetchResp{Status: 403}, outBlocked},
		{fetchResp{Status: 200}, ""},
	}
	for _, c := range cases {
		out, _, ok := classify(c.r)
		if out != c.out || ok != (c.out == "") {
			t.Errorf("%+v -> %q ok=%v, want %q", c.r, out, ok, c.out)
		}
	}
}
