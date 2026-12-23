package main

import (
	"net/url"
	"sync"
	"testing"
)

// paidOrder holds and sells one line and returns the order id and its token.
func paidOrder(t *testing.T, e *pgEnvT) (int64, string) {
	t.Helper()
	e.settings = `{"shop_country":"DE"}`
	seedStock(t, e, "p1", "", 5)
	o := orderFor(t, line("p1", "", 1))
	id, err := reserveOrder(o)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := sellOrder(paidIn{OrderID: id, Intent: "pi_1", Amount: 1000, Email: "a@example.org"}); err != nil || got != outcomeSold {
		t.Fatalf("sell = %q %v", got, err)
	}
	return id, o.Token
}

func withdrawForm(token string) url.Values {
	return url.Values{"t": {token}, "line": {"1"}}
}

func TestPGWithdrawOnce(t *testing.T) {
	e := openPG(t)
	id, token := paidOrder(t, e)
	for range 2 {
		if res := withdraw(withdrawForm(token)); res.Headers["Location"] != orderURL(token, wDone) {
			t.Fatalf("answer = %d %v", res.Status, res.Headers)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM withdrawals WHERE order_id = $1 AND status = 'received' AND lines = '[{"pos":1,"qty":1}]'::jsonb`, id); n != 1 {
		t.Errorf("withdrawals = %d, want 1", n)
	}
	for _, kind := range []string{mailOwnerWithdrawal, mailWithdrawalReceived} {
		if n := count(t, e, `SELECT count(*) FROM mail_queue WHERE order_id = $1 AND kind = $2`, id, kind); n != 1 {
			t.Errorf("%s mails = %d, want 1", kind, n)
		}
	}
	// A repeat after the owner mail was sent (its queue row is gone) still stores nothing.
	seed(t, e, `DELETE FROM mail_queue WHERE kind = $1`, mailOwnerWithdrawal)
	withdraw(withdrawForm(token))
	if n := count(t, e, `SELECT count(*) FROM withdrawals WHERE order_id = $1`, id); n != 1 {
		t.Errorf("withdrawals after a late repeat = %d, want 1", n)
	}
}

// Concurrent repeats: the unique dedupe of the owner mail row makes the second
// statement wait and then do nothing.
func TestPGWithdrawConcurrent(t *testing.T) {
	e := openPG(t)
	id, token := paidOrder(t, e)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			// Straight to the statement: the route's own pre-checks would
			// serialise most of the twins.
			var res struct {
				ID *int64 `json:"id"`
			}
			if err := dbJSON(sqlWithdraw, &res, id, stamp(now()), `[{"pos":1,"qty":1}]`); err != nil {
				t.Error(err)
			}
		}()
	}
	close(start)
	wg.Wait()
	if n := count(t, e, `SELECT count(*) FROM withdrawals WHERE order_id = $1`, id); n != 1 {
		t.Errorf("withdrawals = %d, want 1", n)
	}
	if n := count(t, e, `SELECT count(*) FROM mail_queue WHERE order_id = $1 AND kind IN ($2, $3)`, id, mailOwnerWithdrawal, mailWithdrawalReceived); n != 2 {
		t.Errorf("mail rows = %d, want 2", n)
	}
	_ = token
}

func TestPGWithdrawRefusedStatus(t *testing.T) {
	e := openPG(t)
	id, token := paidOrder(t, e)
	seed(t, e, `UPDATE orders SET status = 'refunded' WHERE id = $1`, id)
	withdraw(withdrawForm(token))
	if n := count(t, e, `SELECT count(*) FROM withdrawals`); n != 0 {
		t.Errorf("withdrawals = %d, want 0", n)
	}
	// The statement itself refuses too, whatever the route checked.
	if err := dbJSON(sqlWithdraw, &struct{}{}, id, stamp(now()), `[{"pos":1,"qty":1}]`); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM withdrawals`) + count(t, e, `SELECT count(*) FROM mail_queue WHERE kind LIKE '%withdrawal%'`); n != 0 {
		t.Errorf("rows written for a refunded order: %d", n)
	}
}

// A withdrawn digital line has its downloads closed by the same statement, so
// a click after it gets no link.
func TestPGWithdrawClosesDownloads(t *testing.T) {
	e := openPG(t)
	e.media = &fakeMedia{items: map[string]fakeItem{fileA: {Filename: "guide.pdf"}}}
	e.settings = `{"shop_country":"DE"}`
	seedDigital(t, e, "pd", "v", `["`+fileA+`"]`)
	id, tok := paidDigitalToken(t)
	path := dlPathPrefix + dlToken(tok, 1, fileA)
	withdraw(withdrawForm(tok))
	if n := count(t, e, `SELECT count(*) FROM withdrawals WHERE order_id = $1`, id); n != 1 {
		t.Fatalf("withdrawals = %d, want 1", n)
	}
	if r := clickAll(1, path)[0]; r.Status != 410 || e.media.signs != 0 {
		t.Errorf("click after the withdrawal = %d, %d signs", r.Status, e.media.signs)
	}
	if n := usedOf(t, e, id); n != 0 {
		t.Errorf("used = %d, want 0", n)
	}
}

// The statement re-checks the downloads itself: a line whose download started
// since the page was read is not withdrawn.
func TestPGWithdrawRefusesStartedDownload(t *testing.T) {
	e := openPG(t)
	seedDigital(t, e, "pd", "v", `["`+fileA+`"]`)
	id := paidDigital(t, e)
	dlRow(t, e, id, 1, "1 minute")
	if err := dbJSON(sqlWithdraw, &struct{}{}, id, stamp(now()), `[{"pos":1,"qty":1}]`); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM withdrawals`) + count(t, e, `SELECT count(*) FROM mail_queue WHERE kind LIKE '%withdrawal%'`); n != 0 {
		t.Errorf("rows written for a started download: %d", n)
	}
}

// A download that started ends the right of withdrawal for good: the owner's
// reset gives the uses back, and the line is still refused.
func TestPGWithdrawRefusedAfterDownloadAndReset(t *testing.T) {
	e := openPG(t)
	e.media = &fakeMedia{items: map[string]fakeItem{fileA: {Filename: "guide.pdf"}}}
	e.settings = `{"shop_country":"DE"}`
	seedDigital(t, e, "pd", "v", `["`+fileA+`"]`)
	id, tok := paidDigitalToken(t)
	if r := clickAll(1, dlPathPrefix+dlToken(tok, 1, fileA))[0]; r.Status != 303 {
		t.Fatalf("click = %d", r.Status)
	}
	seed(t, e, `UPDATE downloads SET used = 0, counted_at = NULL WHERE order_id = $1`, id) // what sqlDownloadsReset does
	o, err := loadOrderByToken(tok)
	if err != nil || o == nil {
		t.Fatal(err)
	}
	if len(withdrawableLines(o)) != 0 {
		t.Error("the line is withdrawable after a reset")
	}
	if err := dbJSON(sqlWithdraw, &struct{}{}, id, stamp(now()), `[{"pos":1,"qty":1}]`); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e, `SELECT count(*) FROM withdrawals`); n != 0 {
		t.Errorf("withdrawals = %d, want 0", n)
	}
}
