package main

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

func TestMailSchedule(t *testing.T) {
	london := mustLoc(t, "Europe/London")
	at := func(d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, london) }
	kick := at(12, 10, 30)
	due := dueMails(kick, london, 105, true, 2)
	if len(due) != 2 || due[0] != (mailDue{"morning", at(12, 8, 0)}) || due[1] != (mailDue{"after", at(12, 14, 15)}) {
		t.Fatalf("due = %v", due)
	}
	if got := dueMails(kick, london, 105, false, 2); len(got) != 1 || got[0].Kind != "after" {
		t.Fatalf("morning off: %v", got)
	}
	early := at(12, 7, 0)
	cases := []struct {
		name    string
		kickoff time.Time
		now     time.Time
		morning bool
		want    []string
	}{
		{"before the morning mail", kick, at(12, 7, 59), true, nil},
		{"morning due", kick, at(12, 9, 0), true, []string{"morning"}},
		{"after due drops morning", kick, at(12, 14, 30), true, []string{"after"}},
		{"after due, morning off", kick, at(12, 14, 30), false, []string{"after"}},
		{"morning off, nothing yet", kick, at(12, 9, 0), false, nil},
		{"early kick-off: morning is after kick-off", early, at(12, 8, 30), true, []string{"morning"}},
		{"early kick-off: after wins once due", early, at(12, 11, 0), true, []string{"after"}},
		{"last second of the link", kick, time.Date(2026, 12, 14, 23, 59, 58, 0, london), true, []string{"after"}},
		{"past expiry", kick, at(15, 0, 0), true, nil},
	}
	for _, c := range cases {
		if got := mailsToQueue(c.kickoff, c.now, london, 105, c.morning, 2, 2); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestMailScheduleDST(t *testing.T) {
	london := mustLoc(t, "Europe/London")
	// BST ends on 2026-10-25: 08:00 local is 07:00 UTC the day before, 08:00 UTC on the day.
	sat := dueMails(time.Date(2026, 10, 24, 14, 0, 0, 0, london), london, 105, true, 2)
	sun := dueMails(time.Date(2026, 10, 25, 14, 0, 0, 0, london), london, 105, true, 2)
	if h := sat[0].Due.UTC().Hour(); h != 7 {
		t.Errorf("Saturday morning mail at %d:00 UTC, want 7", h)
	}
	if h := sun[0].Due.UTC().Hour(); h != 8 {
		t.Errorf("Sunday morning mail at %d:00 UTC, want 8", h)
	}
	if got := sun[0].Due.In(london); got.Hour() != 8 || got.Day() != 25 {
		t.Errorf("Sunday morning mail at %v", got)
	}
	utc := dueMails(time.Date(2026, 6, 6, 18, 0, 0, 0, time.UTC), time.UTC, 90, true, 1)
	if utc[0].Due.Hour() != 8 || utc[1].Due != time.Date(2026, 6, 6, 20, 30, 0, 0, time.UTC) {
		t.Errorf("UTC schedule %v", utc)
	}
}

func settingsHost(reply string, err error) {
	fakeHost(func(fn, _ string, out any) error {
		if fn == sdk.FnSettingsGet {
			if err != nil {
				return err
			}
			return json.Unmarshal([]byte(reply), out)
		}
		return nil
	})
}

func TestResultSettingsDefaults(t *testing.T) {
	cases := []struct {
		name    string
		reply   string
		err     error
		morning bool
		after   int
		days    int
		office  string
	}{
		{"missing keys", `{}`, nil, true, 2, 2, ""},
		{"host error", ``, &sdk.HostError{Code: sdk.ErrUnavailable}, true, 2, 2, ""},
		{"set values", `{"result_mail_morning":false,"result_mail_after_hours":0,"result_link_days":5,"office_email":" office@club.example "}`, nil, false, 0, 5, "office@club.example"},
		{"negative and zero", `{"result_mail_after_hours":-1,"result_link_days":0}`, nil, true, 2, 2, ""},
		{"too large", `{"result_mail_after_hours":99,"result_link_days":99}`, nil, true, 48, 14, ""},
		{"bad office address", `{"office_email":"nobody"}`, nil, true, 2, 2, ""},
		{"office address with a space", `{"office_email":"a b@club.example"}`, nil, true, 2, 2, ""},
		{"office address with a line break", `{"office_email":"a@club.example\nBcc: x@y.example"}`, nil, true, 2, 2, ""},
	}
	for _, c := range cases {
		settingsHost(c.reply, c.err)
		m, a, d, o := loadResultSettings()
		if m != c.morning || a != c.after || d != c.days || o != c.office {
			t.Errorf("%s: got %v %d %d %q, want %v %d %d %q", c.name, m, a, d, o, c.morning, c.after, c.days, c.office)
		}
	}
}
