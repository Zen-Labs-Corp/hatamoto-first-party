package main

import (
	"errors"
	"strings"
	"testing"
	"time"
)

type storeCall struct {
	sql  string
	args []any
}

// storeHost fakes db.query: each call takes the next reply (a JSON cell).
func storeHost(t *testing.T, replies ...string) *[]storeCall {
	t.Helper()
	var calls []storeCall
	callHost = func(fn string, args, out any) error {
		if fn != "db.query" {
			t.Fatalf("unexpected host call %q", fn)
		}
		a := args.(map[string]any)
		calls = append(calls, storeCall{a["sql"].(string), a["args"].([]any)})
		if len(calls) > len(replies) {
			t.Fatalf("db.query call %d has no reply", len(calls))
		}
		return fakeCell(out, replies[len(calls)-1])
	}
	return &calls
}

var storeNow = time.Date(2027, 2, 1, 12, 0, 0, 0, time.UTC)

func sampleInput() proposalInput {
	return proposalInput{Title: "T", Abstract: "A", Name: "Ada Example", Email: "ada@example.org", Links: []string{"https://example.org"}}
}

func TestInsertProposalStatement(t *testing.T) {
	calls := storeHost(t, `{"id":7,"slot":2}`)
	id, err := insertProposal(sampleInput(), 3, storeNow)
	if err != nil || id != 7 || len(*calls) != 1 {
		t.Fatalf("id = %d, err = %v, calls = %d", id, err, len(*calls))
	}
	c := (*calls)[0]
	for _, want := range []string{"ON CONFLICT DO NOTHING", "generate_series", "DO UPDATE SET email = EXCLUDED.email", "'proposal-received'"} {
		if !strings.Contains(c.sql, want) {
			t.Errorf("statement lacks %q", want)
		}
	}
	if strings.Contains(c.sql, "now()") {
		t.Error("statement uses SQL now()")
	}
	if c.args[0] != "ada@example.org" || c.args[4] != 3 || c.args[3] != `["https://example.org"]` || c.args[11] != "2027-02-01T12:00:00Z" {
		t.Errorf("args = %v", c.args)
	}
}

func TestInsertProposalLimit(t *testing.T) {
	storeHost(t, `{"id":0,"slot":null}`)
	if _, err := insertProposal(sampleInput(), 3, storeNow); !errors.Is(err, errLimit) {
		t.Errorf("err = %v, want errLimit", err)
	}
}

func TestInsertProposalLostRace(t *testing.T) {
	calls := storeHost(t, `{"id":0,"slot":3}`, `{"id":0,"slot":3}`)
	if _, err := insertProposal(sampleInput(), 3, storeNow); !errors.Is(err, errBusy) || len(*calls) != 2 {
		t.Errorf("err = %v after %d calls, want errBusy after 2", err, len(*calls))
	}
	calls = storeHost(t, `{"id":0,"slot":3}`, `{"id":9,"slot":3}`)
	if id, err := insertProposal(sampleInput(), 3, storeNow); err != nil || id != 9 || len(*calls) != 2 {
		t.Errorf("retry: id = %d, err = %v after %d calls", id, err, len(*calls))
	}
}

func TestInsertProposalHostError(t *testing.T) {
	callHost = func(string, any, any) error { return errors.New("down") }
	if _, err := insertProposal(sampleInput(), 3, storeNow); err == nil || errors.Is(err, errLimit) || errors.Is(err, errBusy) {
		t.Errorf("err = %v, want the host error", err)
	}
}

func TestRecentMails(t *testing.T) {
	calls := storeHost(t, `4`)
	n, err := recentMails("ada@example.org", storeNow)
	if err != nil || n != 4 || (*calls)[0].args[0] != "ada@example.org" || (*calls)[0].args[1] != "2027-02-01T12:00:00Z" {
		t.Errorf("n = %d, err = %v, args = %v", n, err, (*calls)[0].args)
	}
}

func TestTokenStatementsCarryHashAndPredicate(t *testing.T) {
	const raw = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	hash := tokenHashHex(raw)
	calls := storeHost(t,
		`{"id":5,"title":"T","abstract":"A","format":"","level":"","track":"","notes":"","email":"ada@example.org","name":"Ada Example","bio":"","links":["https://example.org"]}`,
		`true`, `true`)
	v, err := loadEditable(hash, storeNow)
	if err != nil || v == nil || v.ID != 5 || v.Email != "ada@example.org" || len(v.Links) != 1 {
		t.Fatalf("view = %+v, err = %v", v, err)
	}
	if ok, err := updateProposal(hash, sampleInput(), storeNow); err != nil || !ok {
		t.Fatalf("update = %v, %v", ok, err)
	}
	if ok, err := withdrawProposal(hash, storeNow); err != nil || !ok {
		t.Fatalf("withdraw = %v, %v", ok, err)
	}
	if len(*calls) != 3 {
		t.Fatalf("calls = %d, want one per operation", len(*calls))
	}
	for i, c := range *calls {
		if c.args[0] != hash || c.args[1] != "2027-02-01T12:00:00Z" {
			t.Errorf("call %d args = %v", i, c.args[:2])
		}
		for _, a := range c.args {
			if a == raw {
				t.Errorf("call %d carries the raw token", i)
			}
		}
		for _, want := range []string{"decode($1, 'hex')", "t.purpose = 'edit'", "t.expires_at > $2::timestamptz", "p.status = 'submitted'"} {
			if !strings.Contains(c.sql, want) {
				t.Errorf("call %d lacks %q", i, want)
			}
		}
		if strings.Contains(c.sql, "now()") {
			t.Errorf("call %d uses SQL now()", i)
		}
	}
	if !strings.Contains((*calls)[1].sql, "'proposal-edited'") || !strings.Contains((*calls)[2].sql, "DELETE FROM tokens") ||
		!strings.Contains((*calls)[2].sql, "'withdrawn'") {
		t.Error("update/withdraw statements miss the mail or the token delete")
	}
}

func TestLoadEditableNoToken(t *testing.T) {
	storeHost(t, `null`)
	if v, err := loadEditable("00", storeNow); err != nil || v != nil {
		t.Errorf("view = %v, err = %v, want nil", v, err)
	}
	storeHost(t, `false`, `false`)
	if ok, err := updateProposal("00", sampleInput(), storeNow); err != nil || ok {
		t.Errorf("update = %v, %v", ok, err)
	}
	if ok, err := withdrawProposal("00", storeNow); err != nil || ok {
		t.Errorf("withdraw = %v, %v", ok, err)
	}
}

func TestInsertProposalCountsTheSiteCapInTheStatement(t *testing.T) {
	calls := storeHost(t, `{"id":7,"slot":2,"full":false}`)
	if _, err := insertProposal(sampleInput(), 3, storeNow); err != nil {
		t.Fatal(err)
	}
	c := (*calls)[0]
	if !strings.Contains(c.sql, "FROM proposals WHERE created_at > $12::timestamptz - interval '1 hour') >= $13::int") ||
		!strings.Contains(c.sql, "WHERE NOT (SELECT site_full FROM cap)") {
		t.Errorf("the insert does not count the site cap:\n%s", c.sql)
	}
	if c.args[12] != cfpNewPerHour {
		t.Errorf("cap arg = %v", c.args[12])
	}
	calls = storeHost(t, `{"id":0,"slot":2,"full":true}`)
	if _, err := insertProposal(sampleInput(), 3, storeNow); !errors.Is(err, errFull) || len(*calls) != 1 {
		t.Errorf("err = %v after %d calls, want errFull after 1", err, len(*calls))
	}
}
