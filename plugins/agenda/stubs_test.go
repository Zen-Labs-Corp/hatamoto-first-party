package main

import (
	"encoding/json"
	"testing"

	"hatamoto.dev/sdk"
	"hatamoto.dev/sdk/guest"
)

func fire(t *testing.T, export string, payload any) []byte {
	t.Helper()
	in, _ := json.Marshal(payload)
	out, err := guest.Handle(export, in)
	if err != nil {
		t.Fatalf("%s returned an error: %v", export, err)
	}
	return out
}

func TestStubsPassThrough(t *testing.T) {
	callHost = func(string, any, any) error { t.Error("a stub called the host"); return nil }

	page := sdk.PageContext{Path: "/agenda"}
	var gotPage sdk.PageContext
	if err := json.Unmarshal(fire(t, sdk.RenderPage.Export(), page), &gotPage); err != nil {
		t.Fatal(err)
	}
	if gotPage.Path != "/agenda" {
		t.Errorf("render.page changed the page: %+v", gotPage)
	}

	req := sdk.BuilderDataRequest{}
	in, _ := json.Marshal(req)
	out := fire(t, sdk.BuilderData.Export(), req)
	var back sdk.BuilderDataRequest
	if err := json.Unmarshal(out, &back); err != nil {
		t.Fatal(err)
	}
	if again, _ := json.Marshal(back); string(again) != string(in) {
		t.Errorf("builder.data changed the request: %s vs %s", again, in)
	}

	fire(t, guest.CronExport("mail"), sdk.CronEvent{})
	fire(t, guest.CronExport("tidy"), sdk.CronEvent{})
}

func TestRunStepFailsNotReady(t *testing.T) {
	var reason string
	callHost = func(fn string, args, _ any) error {
		if fn == "run.fail" {
			reason = args.(sdk.RunFailArgs).Reason
		}
		return nil
	}
	fire(t, sdk.RunStepExport, sdk.RunStep{})
	if reason != "not ready" {
		t.Errorf("run.fail reason = %q, want %q", reason, "not ready")
	}
}

func TestDeclaredRoutesAnswer404(t *testing.T) {
	res, err := serve(sdk.HTTPRequest{Method: "GET", Path: "/agenda.ics"})
	if err != nil || res.Status != 404 {
		t.Errorf("serve = %+v, %v; want status 404", res, err)
	}
}
