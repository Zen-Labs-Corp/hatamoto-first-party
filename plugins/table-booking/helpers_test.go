package main

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func jsonInto(raw string, out any) error { return json.Unmarshal([]byte(raw), out) }

// call is one recorded host call.
type call struct {
	fn   string
	sql  string
	args []any
}

// fakeHost fakes the host API. answer returns the single jsonb cell a db
// call yields (for db.exec it is ignored and rows_affected is 1). settings is
// the settings.get answer.
type fakeHost struct {
	t        *testing.T
	calls    []call
	answer   func(c call) (string, error)
	settings string
	// entities answers entities.list and entities.get; nil fails them as an
	// unavailable host. entityCalls records them.
	entities    func(fn string, args map[string]any) (string, error)
	entityCalls []call
	// logs holds the message of each log call.
	logs []string
	// mails holds each mail.send that succeeded; mailTries counts every
	// attempt and mailErr(n) fails the n-th attempt (1-based) when it returns
	// an error.
	mails     []mailOut
	mailTries int
	mailErr   func(n int) error
	// sealOff answers data.seal and data.open as unavailable; seals records
	// each data.seal call.
	sealOff bool
	seals   []sdk.DataSealArgs
	// fetch answers http.fetch (see withFakeStripeHost); nil fails it as an
	// unavailable host.
	fetch func(args any, out any) error
}

// mailOut is one mail.send call.
type mailOut struct {
	To            []string
	Subject, Text string
	HTML          string
}

// fakeSeal answers data.seal and data.open: the sealed text is
// "S(<ctx>):<plain>", and open refuses a context that does not match.
func fakeSeal(fn string, args, out any, off bool) error {
	if off {
		return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "sealing is not set up"}
	}
	if fn == sdk.FnDataSeal {
		a := args.(sdk.DataSealArgs)
		*(out.(*sdk.DataSealResult)) = sdk.DataSealResult{Sealed: "S(" + a.Context + "):" + a.Plaintext}
		return nil
	}
	a := args.(sdk.DataOpenArgs)
	prefix := "S(" + a.Context + "):"
	if !strings.HasPrefix(a.Sealed, prefix) {
		return &sdk.HostError{Code: sdk.ErrInvalidArgument, Message: "cannot open"}
	}
	*(out.(*sdk.DataOpenResult)) = sdk.DataOpenResult{Plaintext: strings.TrimPrefix(a.Sealed, prefix)}
	return nil
}

// mailArgs reads the mail.send arguments the plugin builds.
func mailArgs(args any) mailOut {
	a, _ := args.(map[string]any)
	m := mailOut{}
	m.To, _ = a["to"].([]string)
	m.Subject, _ = a["subject"].(string)
	m.Text, _ = a["text"].(string)
	m.HTML, _ = a["html"].(string)
	return m
}

// setNow moves the engine clock for the test.
func setNow(t *testing.T, at time.Time) {
	t.Helper()
	orig := now
	now = func() time.Time { return at }
	t.Cleanup(func() { now = orig })
}

// testSite is the install id of tests that run on the fake host.
const testSite = "00112233445566778899aabbccddeeff"

func newFakeHost(t *testing.T) *fakeHost {
	h := &fakeHost{t: t, settings: "{}"}
	orig := callHost
	keyCache = nil
	installCache = testSite
	t.Cleanup(func() { callHost = orig; keyCache = nil; installCache = "" })
	callHost = func(fn string, args, out any) error {
		a, _ := args.(map[string]any)
		sql, _ := a["sql"].(string)
		ar, _ := a["args"].([]any)
		switch fn {
		case sdk.FnSettingsGet:
			return jsonInto(h.settings, out)
		case sdk.FnEntitiesList, sdk.FnEntitiesGet:
			h.entityCalls = append(h.entityCalls, call{fn: fn})
			if h.entities == nil {
				return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "host unavailable"}
			}
			cell, err := h.entities(fn, a)
			if err != nil {
				return err
			}
			return jsonInto(cell, out)
		case sdk.FnHTTPFetch:
			if h.fetch == nil {
				return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "host unavailable"}
			}
			return h.fetch(args, out)
		case sdk.FnLog:
			msg, _ := a["message"].(string)
			h.logs = append(h.logs, msg)
			return nil
		case sdk.FnDataSeal, sdk.FnDataOpen:
			if sa, ok := args.(sdk.DataSealArgs); ok {
				h.seals = append(h.seals, sa)
			}
			return fakeSeal(fn, args, out, h.sealOff)
		case sdk.FnMailSend:
			h.mailTries++
			if h.mailErr != nil {
				if err := h.mailErr(h.mailTries); err != nil {
					return err
				}
			}
			h.mails = append(h.mails, mailArgs(args))
			return nil
		case sdk.FnDBQuery, sdk.FnDBExec:
			c := call{fn, sql, ar}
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
		t.Errorf("unexpected host call %q", fn)
		return nil
	}
	return h
}

// guardWords are refused by core's SQL guard anywhere in a statement.
var guardWords = map[string]bool{
	"public": true, "set_config": true, "current_setting": true, "copy": true,
	"information_schema": true, "session_user": true,
}

var guardWord = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)

// assertGuardWords fails when sql holds a word the host's SQL guard refuses.
func assertGuardWords(t *testing.T, sql string) {
	t.Helper()
	for _, w := range guardWord.FindAllString(strings.ToLower(sql), -1) {
		if guardWords[w] || strings.HasPrefix(w, "pg_") || strings.HasPrefix(w, "dblink") {
			t.Errorf("SQL holds the refused word %q: %.80q", w, sql)
		}
	}
}
