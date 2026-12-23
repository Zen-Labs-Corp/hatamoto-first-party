package main

import (
	"strings"
	"testing"
)

func storeSQLs() map[string]string {
	return map[string]string{
		"create": createQuoteSQL, "idByRequest": quoteIDByRequestSQL, "load": quoteSQL, "save": saveDraftSQL,
		"freeze": freezeSQL, "sentVersion": sentVersionSQL, "rotate": rotateTokenSQL, "mailed": markMailedSQL, "byToken": quoteByTokenSQL,
	}
}

func TestStoreSQLGuardWords(t *testing.T) {
	for name, sql := range storeSQLs() {
		t.Run(name, func(t *testing.T) { assertGuardWords(t, sql) })
	}
}

// Every write to a version or its lines is guarded so a sent version stays frozen.
func TestStoreWritesAreGuarded(t *testing.T) {
	for _, name := range []string{"save", "freeze"} {
		if !strings.Contains(storeSQLs()[name], "sent_at IS NULL") {
			t.Errorf("%s SQL lacks the sent_at IS NULL guard", name)
		}
	}
	for name, sql := range storeSQLs() {
		if strings.Contains(sql, "UPDATE quote_lines") || strings.Contains(strings.ToLower(sql), "token'") {
			t.Errorf("%s SQL writes lines in place or names a raw token", name)
		}
	}
}

func TestStoreZeroRowsMeanFalse(t *testing.T) {
	h := newFakeHost(t)
	h.affected = func(call) int64 { return 0 }
	if ok, err := saveDraft(1, 3, draftInput{Lines: []quoteLine{{Description: "x", QtyH: 100}}}); err != nil || ok {
		t.Errorf("saveDraft on 0 rows = %v, %v", ok, err)
	}
	if ok, err := freezeDraft(freezeArgs{QuoteID: 1, Rev: 1, RequestStatus: "new"}); err != nil || ok {
		t.Errorf("freezeDraft on 0 rows = %v, %v", ok, err)
	}
	if ok, err := setToken(1, "h"); err != nil || ok {
		t.Errorf("setToken on 0 rows = %v, %v", ok, err)
	}
	h.affected = func(call) int64 { return 1 }
	if ok, _ := freezeDraft(freezeArgs{QuoteID: 1}); !ok {
		t.Error("freezeDraft on 1 row = false")
	}
}

func TestStoreSaveDraftArguments(t *testing.T) {
	h := newFakeHost(t)
	_, err := saveDraft(5, 2, draftInput{ValidUntil: "2027-01-07", Deposit: draftDeposit{Rule: "fixed"},
		Lines: []quoteLine{{Description: "a", QtyH: 100}, {Description: "b", QtyH: 200}}})
	if err != nil {
		t.Fatal(err)
	}
	c := h.dbCalls()[0]
	lines, _ := c.args[6].(string)
	if !strings.Contains(lines, `"position":0`) || !strings.Contains(lines, `"position":1`) || c.args[1] != 2 {
		t.Errorf("args = %v", c.args)
	}
}

func TestStoreQuoteByTokenMalformedMakesNoCall(t *testing.T) {
	h := newFakeHost(t)
	for _, tok := range []string{"short", "", strings.Repeat("!", tokenLen)} {
		if _, ok, err := quoteByToken(tok); ok || err != nil {
			t.Errorf("%q -> %v %v", tok, ok, err)
		}
	}
	if len(h.dbCalls()) != 0 {
		t.Errorf("db calls = %d, want 0", len(h.dbCalls()))
	}
	h.answer = func(c call) (string, error) { return "null", nil }
	if _, ok, err := quoteByToken(newToken()); ok || err != nil || len(h.dbCalls()) != 1 {
		t.Errorf("unknown token: %v %v calls %d", ok, err, len(h.dbCalls()))
	}
	h.answer = func(c call) (string, error) { return "42", nil }
	tok := newToken()
	if id, ok, _ := quoteByToken(tok); !ok || id != 42 {
		t.Errorf("known token = %d %v", id, ok)
	}
	if got := h.dbCalls()[1].args[0]; got != hashToken(tok) {
		t.Errorf("lookup argument = %v, want the token hash", got)
	}
}

func TestStoreLoadQuoteDecodes(t *testing.T) {
	h := newFakeHost(t)
	h.answer = func(call) (string, error) { return "null", nil }
	if q, err := loadQuote(9); err != nil || q != nil {
		t.Fatalf("missing quote = %v, %v", q, err)
	}
	h.answer = func(call) (string, error) {
		return `{"id":9,"ref":"Q-1001","request_status":"new","customer_email":"a@b.c","draft":{"version":1,"rev":2,"lines":[{"description":"x","qty_h":100}]},"latest":null,"sent":[]}`, nil
	}
	q, err := loadQuote(9)
	if err != nil || q.Ref != "Q-1001" || q.Draft == nil || q.Draft.Rev != 2 || len(q.Draft.Lines) != 1 || q.Latest != nil {
		t.Fatalf("quote = %+v, %v", q, err)
	}
}
