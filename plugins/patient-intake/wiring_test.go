package main

import (
	"encoding/json"
	"net/http"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

// noHost fails the test on any host call: the stubs must make none.
func noHost(t *testing.T) {
	t.Helper()
	callHost = func(fn string, _, _ any) error {
		t.Fatalf("unexpected host call %q", fn)
		return nil
	}
}

func TestPageFilterIgnoresOtherPaths(t *testing.T) {
	noHost(t)
	in := sdk.PageContext{Path: "/other", Blocks: []sdk.Block{{ID: "b"}}}
	out, err := pageFilter(in)
	if err != nil || out.Path != "/other" || len(out.Blocks) != 1 {
		t.Fatalf("out %+v err %v", out, err)
	}
}

func TestPageFilterRegistered(t *testing.T) {
	newFakeHost(t) // answers null rows: the page shows the invalid-link notice
	in, _ := json.Marshal(sdk.PageContext{Path: pathIntake})
	out, err := guest.Handle(sdk.RenderPage.Export(), in)
	if err != nil {
		t.Fatal(err)
	}
	var c sdk.PageContext
	if err := json.Unmarshal(out, &c); err != nil || c.Path != pathIntake || len(c.Blocks) != 1 || c.Blocks[0].Type != secNotice {
		t.Fatalf("out %s err %v", out, err)
	}
}

func TestUpkeepRegistered(t *testing.T) {
	h := newFakeHost(t)
	seen := map[string]bool{}
	fake := callHost
	callHost = func(fn string, args, out any) error {
		seen[fn] = true
		return fake(fn, args, out)
	}
	in, _ := json.Marshal(sdk.CronEvent{})
	if _, err := guest.Handle(guest.CronExport(cronUpkeep), in); err != nil {
		t.Fatalf("upkeep: %v", err)
	}
	for fn := range seen {
		if fn != sdk.FnDBQuery && fn != sdk.FnDBExec && fn != sdk.FnMailSend && fn != sdk.FnLog {
			t.Errorf("upkeep called %q", fn)
		}
	}
	if !seen[sdk.FnDBQuery] || !seen[sdk.FnDBExec] || len(h.mails) != 0 {
		t.Errorf("upkeep calls %v, mails %d", seen, len(h.mails))
	}
}

func TestUnknownRouteIs404(t *testing.T) {
	noHost(t)
	res, err := serve(sdk.HTTPRequest{Method: "GET", Path: "/nothing"})
	if err != nil || res.Status != http.StatusNotFound {
		t.Fatalf("res %+v err %v", res, err)
	}
}
