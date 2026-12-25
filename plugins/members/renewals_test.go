package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

// reminderRig answers the renewals queries from one list of due members and
// records the claims the way the table's primary key would.
type reminderRig struct {
	h       *fakeHost
	due     string
	claimed map[string]bool
	queries [][]any
	pruned  int
}

func newReminderRig(t *testing.T, settingsJSON, due string) *reminderRig {
	h := newFakeHost(t)
	withSite(h)
	h.settings = settingsJSON
	r := &reminderRig{h: h, due: due, claimed: map[string]bool{}}
	h.db[sqlDueReminders] = func(a []any) (string, int64, error) {
		r.queries = append(r.queries, a)
		var kept []string
		for _, row := range splitRows(r.due) {
			if !r.claimed[rowKey(row)] {
				kept = append(kept, row)
			}
		}
		return "[" + strings.Join(kept, ",") + "]", 0, nil
	}
	h.db[sqlClaimReminder] = func(a []any) (string, int64, error) {
		k := argStr(a, 0) + "|" + argStr(a, 1)
		if r.claimed[k] {
			return "null", 0, nil
		}
		r.claimed[k] = true
		return "null", 1, nil
	}
	h.db[sqlUnclaimReminder] = func(a []any) (string, int64, error) {
		delete(r.claimed, argStr(a, 0)+"|"+argStr(a, 1))
		return "null", 1, nil
	}
	h.db[sqlPruneReminders] = func(a []any) (string, int64, error) {
		r.pruned++
		return "null", 0, nil
	}
	return r
}

// The fixtures are one-line objects, so a row is its text.
func splitRows(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func rowKey(row string) string {
	id := strings.TrimPrefix(row[strings.Index(row, `"id":`):], `"id":`)
	id = id[:strings.Index(id, ",")]
	end := row[strings.Index(row, `"end":"`)+len(`"end":"`):]
	return id + "|" + end[:strings.Index(end, `"`)]
}

const (
	dueInvoiceRow = `{"id":1,"email":"ada@example.com","tier":"Full","end":"2027-04-01T00:00:00Z","invoice":true}`
	dueCardRow    = `{"id":2,"email":"bob@example.com","tier":"Full","end":"2027-04-02T00:00:00Z","invoice":false}`
)

func TestRenewalReminderOnce(t *testing.T) {
	useClock(t, time.Date(2027, 3, 10, 12, 0, 0, 0, time.UTC))
	r := newReminderRig(t, `{"renewal_reminder_days":30}`, dueInvoiceRow)
	for i := 0; i < 2; i++ {
		if err := onRenewals(sdk.CronEvent{}); err != nil {
			t.Fatal(err)
		}
	}
	if len(r.h.mails) != 1 {
		t.Fatalf("want one mail over two runs, got %d", len(r.h.mails))
	}
	text, _ := r.h.mails[0]["text"].(string)
	if !strings.Contains(text, "1 April 2027") || !strings.Contains(text, "invoice") {
		t.Errorf("mail text:\n%s", text)
	}
	if r.pruned != 2 {
		t.Errorf("cleanup ran %d times, want 2", r.pruned)
	}
	q := r.queries[0]
	if argInt(q, 1) != 30 || argBool(q, 2) {
		t.Errorf("query args days=%v card=%v", q[1], q[2])
	}
}

func TestRenewalReminderCardSetting(t *testing.T) {
	useClock(t, time.Date(2027, 3, 10, 12, 0, 0, 0, time.UTC))
	r := newReminderRig(t, `{"renewal_reminder_card":true}`, dueCardRow)
	if err := onRenewals(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if len(r.h.mails) != 1 || !argBool(r.queries[0], 2) {
		t.Fatalf("mails %d, card arg %v", len(r.h.mails), r.queries[0][2])
	}
	if text, _ := r.h.mails[0]["text"].(string); !strings.Contains(text, "card is charged") {
		t.Errorf("mail text:\n%s", text)
	}
}

func TestRenewalReminderOff(t *testing.T) {
	useClock(t, time.Date(2027, 3, 10, 12, 0, 0, 0, time.UTC))
	r := newReminderRig(t, `{"renewal_reminder_days":0}`, dueInvoiceRow)
	if err := onRenewals(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if len(r.queries) != 0 || len(r.h.mails) != 0 {
		t.Errorf("queries %d mails %d, want none", len(r.queries), len(r.h.mails))
	}
	if r.pruned != 1 {
		t.Errorf("cleanup ran %d times, want 1", r.pruned)
	}
}

func TestRenewalReminderMailErrorReleasesRow(t *testing.T) {
	useClock(t, time.Date(2027, 3, 10, 12, 0, 0, 0, time.UTC))
	r := newReminderRig(t, `{}`, dueInvoiceRow)
	r.h.mailErr = func(map[string]any) error { return errors.New("mail down") }
	if err := onRenewals(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if len(r.claimed) != 0 || len(r.h.mails) != 0 {
		t.Fatalf("claimed %v mails %d: the row must be released", r.claimed, len(r.h.mails))
	}
	if len(r.queries) != 1 {
		t.Errorf("a mail error must end the run, got %d queries", len(r.queries))
	}
	r.h.mailErr = nil
	if err := onRenewals(sdk.CronEvent{}); err != nil {
		t.Fatal(err)
	}
	if len(r.h.mails) != 1 {
		t.Errorf("the next run must retry, got %d mails", len(r.h.mails))
	}
	assertNoSecrets(t, r.h.logs)
}
