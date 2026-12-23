package main

import (
	"encoding/json"
	"testing"

	"hatamoto.dev/sdk"
)

func jsonInto(raw string, out any) error { return json.Unmarshal([]byte(raw), out) }

// decodeMail reads the arguments of a mail.send call the way the host would:
// through JSON.
func decodeMail(args any) sdk.MailSendArgs {
	var m sdk.MailSendArgs
	raw, _ := json.Marshal(args)
	_ = json.Unmarshal(raw, &m)
	return m
}

// call is one recorded host call.
type call struct {
	fn   string
	sql  string
	args []any
}

// fakeHost fakes the host API without a database. answer returns the single
// jsonb cell a db.query yields (db.exec reports rows_affected 1). settings is
// the settings.get answer.
type fakeHost struct {
	t        *testing.T
	calls    []call
	answer   func(c call) (string, error)
	settings string
	// logs holds the message of each log call.
	logs []string
	// seal answers data.seal and data.open.
	seal *sealFake
	// mails holds the arguments of each mail.send call.
	mails []sdk.MailSendArgs
}

// newFakeHost installs a fake host as callHost until the test ends.
func newFakeHost(t *testing.T) *fakeHost {
	h := &fakeHost{t: t, settings: "{}", seal: &sealFake{}}
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = h.call
	return h
}

func (h *fakeHost) call(fn string, args, out any) error {
	a, _ := args.(map[string]any)
	sql, _ := a["sql"].(string)
	ar, _ := a["args"].([]any)
	c := call{fn, sql, ar}
	switch fn {
	case sdk.FnSettingsGet:
		return jsonInto(h.settings, out)
	case sdk.FnLog:
		msg, _ := a["message"].(string)
		h.logs = append(h.logs, msg)
		return nil
	case sdk.FnDataSeal, sdk.FnDataOpen:
		_, err := h.seal.handle(fn, args, out)
		return err
	case sdk.FnMailSend:
		m := decodeMail(args)
		h.mails = append(h.mails, m)
		return nil
	case sdk.FnSiteInfo:
		return jsonInto(`{"title":"Test site","time_zone":"UTC"}`, out)
	case sdk.FnDBQuery, sdk.FnDBExec:
		h.calls = append(h.calls, c)
		cell := "null"
		if h.answer != nil {
			var err error
			if cell, err = h.answer(c); err != nil {
				return err
			}
		}
		if out == nil {
			return nil
		}
		if fn == sdk.FnDBExec {
			return jsonInto(`{"rows_affected":1}`, out)
		}
		return jsonInto(`{"rows":[[`+cell+`]]}`, out)
	}
	return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "fake host: unsupported call " + fn}
}
