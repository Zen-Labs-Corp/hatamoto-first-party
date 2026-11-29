package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

// checkinHost fakes the host for the check-in tests: settings, db, sealing,
// mail, logs and the /book entity. The fake seal text is opaque and never
// contains the plaintext.
type checkinHost struct {
	t        *testing.T
	calls    []call
	sealed   map[string][2]string // sealed text -> {context, plaintext}
	settings string
	db       func(c call) (string, error)
	mails    []map[string]any
	logs     []string
	sealErr  error
	openErr  error
	origin   string
	opened   []string // contexts passed to data.open
	// affected answers rows_affected of a db.exec; nil means 1.
	affected func(c call) int64
}

func newCheckinHost(t *testing.T) *checkinHost {
	h := &checkinHost{t: t, sealed: map[string][2]string{}, settings: "{}", origin: "https://casa-albero.example"}
	orig := callHost
	t.Cleanup(func() { callHost = orig })
	callHost = h.call
	return h
}

func fakeSealText(ctx, plain string) string {
	sum := sha256.Sum256([]byte(ctx + "\x00" + plain))
	return "fake-seal:" + hex.EncodeToString(sum[:])[:40]
}

func (h *checkinHost) call(fn string, args, out any) error {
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
		h.calls = append(h.calls, call{fn: fn, args: []any{msg}})
		return nil
	case sdk.FnEntitiesGet:
		h.calls = append(h.calls, call{fn: fn})
		return jsonInto(`{"url":"`+h.origin+`/book"}`, out)
	case sdk.FnEntitiesList:
		h.calls = append(h.calls, call{fn: fn})
		return jsonInto(`{"items":[{"id":"double","slug":"courtyard-double","name":"Courtyard Double","status":"published","attributes":{}}]}`, out)
	case sdk.FnMailSend:
		h.calls = append(h.calls, call{fn: fn, args: []any{args}})
		b, _ := json.Marshal(args)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		h.mails = append(h.mails, m)
		return nil
	case sdk.FnDataSeal:
		h.calls = append(h.calls, call{fn: fn, args: []any{args}})
		if h.sealErr != nil {
			return h.sealErr
		}
		sa := args.(sdk.DataSealArgs)
		text := fakeSealText(sa.Context, sa.Plaintext)
		h.sealed[text] = [2]string{sa.Context, sa.Plaintext}
		return jsonInto(`{"sealed":"`+text+`"}`, out)
	case sdk.FnDataOpen:
		h.calls = append(h.calls, call{fn: fn, args: []any{args}})
		oa := args.(sdk.DataOpenArgs)
		h.opened = append(h.opened, oa.Context)
		if h.openErr != nil {
			return h.openErr
		}
		e, ok := h.sealed[oa.Sealed]
		if !ok || e[0] != oa.Context {
			return &sdk.HostError{Code: sdk.ErrUnavailable, Message: "cannot open"}
		}
		b, _ := json.Marshal(map[string]string{"plaintext": e[1]})
		return jsonInto(string(b), out)
	case sdk.FnDBQuery, sdk.FnDBExec:
		h.calls = append(h.calls, c)
		cell := "null"
		if h.db != nil {
			var err error
			if cell, err = h.db(c); err != nil {
				return err
			}
		}
		if out == nil {
			return nil
		}
		if fn == sdk.FnDBExec {
			n := int64(1)
			if h.affected != nil {
				n = h.affected(c)
			}
			return jsonInto(`{"rows_affected":`+strconv.FormatInt(n, 10)+`}`, out)
		}
		return jsonInto(`{"rows":[[`+cell+`]]}`, out)
	}
	h.t.Errorf("unexpected host call %q", fn)
	return nil
}

// callsOf returns the recorded calls of one host function.
func (h *checkinHost) callsOf(fn string) []call {
	var out []call
	for _, c := range h.calls {
		if c.fn == fn {
			out = append(out, c)
		}
	}
	return out
}

// scanForSecrets fails when any secret appears in a recorded host call (its
// function, SQL, arguments), a log line or a mail, except in the argument of a
// db call whose SQL contains allowSQL (the fields_sealed upsert).
func scanForSecrets(t *testing.T, h *checkinHost, allowSQL string, secrets ...string) {
	t.Helper()
	for _, c := range h.calls {
		if c.fn == sdk.FnDataSeal || c.fn == sdk.FnDataOpen {
			continue // the plaintext goes to the host by design
		}
		if allowSQL != "" && strings.Contains(c.sql, allowSQL) {
			continue
		}
		b, _ := json.Marshal(c.args)
		whole := c.fn + " " + c.sql + " " + string(b)
		for _, s := range secrets {
			if strings.Contains(whole, s) {
				t.Errorf("%s leaks a secret: %.100s", c.fn, whole)
			}
		}
	}
	for _, l := range h.logs {
		for _, s := range secrets {
			if strings.Contains(l, s) {
				t.Errorf("log leaks a secret: %q", l)
			}
		}
	}
}

// Fixtures shared by the check-in tests: the signing key is route_hold_test.go's
// testKeyHex, the booking secret is testSecret.
const (
	testSecret = "0123456789abcdef0123456789abcdef"
)

// tokenOfKind is the link token of the test booking for a token kind.
func tokenOfKind(kind string) string { return signCode(testKeyBytes(), kind, testSecret) }

// bookingDB answers the signing-key reads and the view query with doc (a JSON
// document in the shape of checkinViewSQL); anything else answers null.
func bookingDB(doc string) func(c call) (string, error) {
	return func(c call) (string, error) {
		switch {
		case strings.Contains(c.sql, "FROM stay_meta"):
			return `"` + testKeyHex + `"`, nil
		case strings.Contains(c.sql, "FROM stay_bookings b"):
			return doc, nil
		}
		return "null", nil
	}
}

// bookingDoc is a confirmed two-adult booking of 12 to 15 June 2027.
func bookingDoc(status string) string {
	return `{"b":{"id":42,"code":"CA-4K7Q","status":"` + status + `","guest_name":"Marta Lindqvist","guest_email":"marta@example.com",
"check_in":"2027-06-12","check_out":"2027-06-15","adults":2,"currency":"EUR","balance_cents":600,"city_tax_cents":600,
"arrival_time":"after 6pm","site_origin":"https://casa-albero.example"},
"room":"Courtyard Double","unit":"104","c":null,"g":[]}`
}
