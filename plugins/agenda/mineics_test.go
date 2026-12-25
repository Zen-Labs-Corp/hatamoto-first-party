package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"hatamoto.dev/sdk"
)

const (
	mineB = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	mineC = "99999999999999999999999999999999"
)

func mineFeedRows() string {
	rows := []publicRow{
		{EntryID: testID, Slug: "one", Title: "One", Day: "2026-06-04", StartMin: 630, EndMin: 660, Kind: "session"},
		{EntryID: mineB, Slug: "two", Title: "Two", Day: "2026-06-04", StartMin: 700, EndMin: 730, Kind: "session", Locale: "fr"},
		{EntryID: mineC, Title: "Lunch", Day: "2026-06-04", StartMin: 740, EndMin: 800, Kind: "break"},
		{EntryID: "44444444444444444444444444444444", Slug: "three", Title: "Three", Day: "2026-06-04", StartMin: 800, EndMin: 830, Kind: "session"},
	}
	b, _ := json.Marshal(rows)
	return string(b)
}

func mineReq(ids ...string) map[string][]string { return map[string][]string{"ids": ids} }

func TestMineICS(t *testing.T) {
	n := funcHost(t, mineFeedRows(), nil)
	ids := strings.ReplaceAll(testID, "-", "") + "," + strings.ToUpper(mineB) + "," + testID + ",ffffffffffffffffffffffffffffffff," + mineC
	res := serveMineICS(mineReq(ids))
	if res.Status != http.StatusOK || *n != 1 {
		t.Fatalf("status %d, queries %d", res.Status, *n)
	}
	h := res.Headers
	if h["Content-Type"] != "text/calendar; charset=utf-8" || h["Cache-Control"] != "no-store" || h["Content-Disposition"] != `inline; filename="my-agenda.ics"` {
		t.Errorf("headers = %v", h)
	}
	if got := strings.Count(res.Body, "BEGIN:VEVENT"); got != 2 {
		t.Errorf("events = %d, want 2\n%s", got, res.Body)
	}
	for _, uid := range []string{"UID:" + testID + "@agenda.hatamoto", "UID:" + mineB + "@agenda.hatamoto"} {
		if strings.Count(res.Body, uid) != 1 {
			t.Errorf("want %s once\n%s", uid, res.Body)
		}
	}
	if strings.Contains(res.Body, "Lunch") || strings.Contains(res.Body, "Three") {
		t.Errorf("break or unrequested session in the file\n%s", res.Body)
	}
}

func TestMineICSUnknownOnlyIsEmptyCalendar(t *testing.T) {
	funcHost(t, mineFeedRows(), nil)
	res := serveMineICS(mineReq("ffffffffffffffffffffffffffffffff"))
	if res.Status != http.StatusOK || strings.Contains(res.Body, "BEGIN:VEVENT") || !strings.Contains(res.Body, "BEGIN:VCALENDAR") {
		t.Errorf("status %d body %s", res.Status, res.Body)
	}
}

func TestMineICSRefusals(t *testing.T) {
	callHost = func(fn string, _, _ any) error {
		t.Errorf("host called: %s", fn)
		return errors.New("unexpected")
	}
	many := make([]string, 61)
	for i := range many {
		many[i] = fmt.Sprintf("%032x", i+1)
	}
	for name, q := range map[string]map[string][]string{
		"no ids":      {},
		"empty":       mineReq(""),
		"two values":  mineReq(strings.ReplaceAll(testID, "-", ""), strings.ReplaceAll(mineB, "-", "")),
		"malformed":   mineReq("zz"),
		"one bad":     mineReq(strings.ReplaceAll(testID, "-", "") + ",zz"),
		"empty part":  mineReq(strings.ReplaceAll(testID, "-", "") + ","),
		"61 ids":      mineReq(strings.Join(many, ",")),
		"huge":        mineReq(strings.Repeat("a", 2401)),
		"semicolon":   mineReq(strings.ReplaceAll(testID, "-", "") + ";" + strings.ReplaceAll(mineB, "-", "")),
		"dot divider": mineReq(strings.ReplaceAll(testID, "-", "") + "." + strings.ReplaceAll(mineB, "-", "")),
	} {
		res := serveMineICS(q)
		if res.Status != http.StatusBadRequest || !strings.HasPrefix(res.Headers["Content-Type"], "text/plain") {
			t.Errorf("%s: status %d headers %v", name, res.Status, res.Headers)
		}
	}
	funcHost(t, mineFeedRows(), nil)
	if res := serveMineICS(mineReq(strings.Join(many[:60], ","))); res.Status == http.StatusBadRequest {
		t.Error("60 ids were refused")
	}
}

func TestMineICSDBErrorIs503(t *testing.T) {
	funcHost(t, "", errors.New("secret host text"))
	res := serveMineICS(mineReq(strings.ReplaceAll(testID, "-", "")))
	if res.Status != http.StatusServiceUnavailable || strings.Contains(res.Body, "secret") {
		t.Errorf("status %d body %q", res.Status, res.Body)
	}
}

func TestMineICSRoute(t *testing.T) {
	funcHost(t, mineFeedRows(), nil)
	for _, method := range []string{"GET", "HEAD"} {
		res, err := serve(sdk.HTTPRequest{Method: method, Path: "/mine.ics", Pattern: "/mine.ics", Query: mineReq(testID)})
		if err != nil || res.Status != http.StatusOK || res.Headers["Cache-Control"] != "no-store" {
			t.Errorf("%s = %+v, %v", method, res, err)
		}
	}
	if res, _ := serve(sdk.HTTPRequest{Method: "POST", Path: "/mine", Pattern: "/mine"}); res.Status != http.StatusNotFound {
		t.Errorf("POST /mine = %d, want 404", res.Status)
	}
}
