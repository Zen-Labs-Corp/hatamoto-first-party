package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestUnchangedRefusals(t *testing.T) {
	pf := newPageFlow(t, nil)
	pf.prior = priorJSON

	bad := post(routeUnchanged, url.Values{qToken: {testTok}, pGo: {goSame}})
	bad.Headers = map[string]string{"Content-Type": "text/plain"}
	if res, _ := serve(bad); res.Status != http.StatusUnsupportedMediaType {
		t.Errorf("wrong content type = %d", res.Status)
	}

	res, _ := serve(post(routeUnchanged, url.Values{qToken: {strings.Repeat("z", 43)}, pGo: {goSame}}))
	if res.Status != http.StatusNotFound || !strings.Contains(res.Body, "This link is not valid") {
		t.Errorf("unknown token = %d", res.Status)
	}

	res, _ = serve(post(routeUnchanged, url.Values{qToken: {testTok}, pGo: {"other"}}))
	if got := location(t, res); got != "/intake?t="+testTok {
		t.Errorf("go=other redirects to %q", got)
	}
	res, _ = serve(post(routeUnchanged, url.Values{qToken: {testTok}}))
	if got := location(t, res); got != "/intake?t="+testTok {
		t.Errorf("no go redirects to %q", got)
	}

	pf.prior = ""
	res, _ = serve(post(routeUnchanged, url.Values{qToken: {testTok}, pGo: {goSame}}))
	if got := location(t, res); got != "/intake?step=1&t="+testTok {
		t.Errorf("no eligible prior redirects to %q", got)
	}
	for _, c := range pf.h.calls {
		if strings.Contains(c.sql, "UPDATE pti_responses") {
			t.Error("a refused post wrote")
		}
	}
}
