package main

import (
	"time"

	"hatamoto.dev/sdk"
)

// budgetCode is the fetchResp code of a request that was not started because
// the tick budget is spent. It is not a host error code.
const budgetCode = "budget"

type fetchReq struct {
	Method    string            `json:"method"`
	URL       string            `json:"url"`
	Headers   map[string]string `json:"headers,omitempty"`
	Body      string            `json:"body,omitempty"`
	TimeoutMS int               `json:"timeout_ms"`
}

// fetchResp is an HTTP answer (any status) or, when Code is set, the host
// error code of a call that gave none. Request data is never kept in it.
type fetchResp struct {
	Status int
	Body   string
	Code   string
}

// fetchFn is the provider request seam; tests swap it.
var fetchFn = doFetch

// doFetch calls the host's http.fetch with an explicit timeout cut to what the
// budget leaves, and starts nothing when less than minCall is left.
func doFetch(r fetchReq, b *budget) fetchResp {
	timeout := callTimeout
	if b != nil {
		left := b.left()
		if left < minCall {
			return fetchResp{Code: budgetCode}
		}
		timeout = min(timeout, left-200*time.Millisecond)
	}
	r.TimeoutMS = int(timeout / time.Millisecond)
	var res struct {
		Status int    `json:"status"`
		Body   string `json:"body"`
	}
	if err := callHost(sdk.FnHTTPFetch, r, &res); err != nil {
		return fetchResp{Code: hostCode(err)}
	}
	return fetchResp{Status: res.Status, Body: res.Body}
}
