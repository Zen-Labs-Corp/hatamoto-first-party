package main

import (
	"sync"
	"testing"
)

// giftHash is the code hash of a seeded card.
func giftHash(t *testing.T, e *pgEnvT, id int64) string {
	t.Helper()
	var h string
	if err := dbJSON(`SELECT to_jsonb(code_hash) FROM tb_gift_cards WHERE id = $1`, &h, id); err != nil {
		t.Fatal(err)
	}
	return h
}

// seedIssued stores an active card with its issue line, as a paid purchase
// leaves it, and returns the id and the code hash.
func seedIssued(t *testing.T, e *pgEnvT, kind string, cents int64) (int64, string) {
	t.Helper()
	id := seedGiftCard(t, e, kind, cents)
	seed(t, e, `INSERT INTO tb_gift_ledger (card_id, kind, amount_cents, uses_delta, balance_after, by_role)
		SELECT id, 'issue', balance_cents, uses_left, balance_cents, 'system' FROM tb_gift_cards WHERE id = $1`, id)
	return id, giftHash(t, e, id)
}

// ledgerSum is the sum of the card's ledger amounts and its balance.
func ledgerSum(t *testing.T, e *pgEnvT, id int64) (sum, balance int64) {
	t.Helper()
	return count(t, e, `SELECT COALESCE(SUM(amount_cents), 0) FROM tb_gift_ledger WHERE card_id = $1`, id),
		count(t, e, `SELECT balance_cents FROM tb_gift_cards WHERE id = $1`, id)
}

func TestRedeemRaceNeverOverdrawsPG(t *testing.T) {
	e := openPG(t)
	id, hash := seedIssued(t, e, "money", 5000)
	const tries = 20
	oks := make([]bool, tries)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range tries {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, ok, err := redeem(hash, 1000, 0, "editor", "u1")
			if err != nil {
				t.Errorf("redeem %d: %v", i, err)
			}
			oks[i] = ok
		}()
	}
	close(start)
	wg.Wait()
	won := 0
	for _, ok := range oks {
		if ok {
			won++
		}
	}
	if won != 5 {
		t.Errorf("%d of %d redemptions succeeded, want 5", won, tries)
	}
	sum, balance := ledgerSum(t, e, id)
	if balance != 0 || sum != 0 {
		t.Errorf("balance = %d, ledger sum = %d, want 0 and 0", balance, sum)
	}
	if n := count(t, e, `SELECT -SUM(amount_cents) FROM tb_gift_ledger WHERE card_id = $1 AND kind = 'redeem'`, id); n != 5000 {
		t.Errorf("redeem lines add up to -%d, want -5000", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_cards WHERE id = $1 AND closed_at IS NOT NULL`, id); n != 1 {
		t.Error("an emptied card is not closed")
	}
}

func TestLedgerMatchesBalancePG(t *testing.T) {
	e := openPG(t)
	id, hash := seedIssued(t, e, "money", 5000)
	check := func(step string, wantBalance int64) {
		t.Helper()
		sum, balance := ledgerSum(t, e, id)
		if balance != wantBalance || sum != balance {
			t.Errorf("%s: balance = %d (want %d), ledger sum = %d", step, balance, wantBalance, sum)
		}
	}
	check("issue", 5000)
	if left, ok, err := redeem(hash, 1200, 0, "owner", "o1"); err != nil || !ok || left != 3800 {
		t.Fatalf("redeem = %d, %v, %v", left, ok, err)
	}
	check("redeem", 3800)
	if left, ok, err := adjust(id, 700, "goodwill", "owner", "o1"); err != nil || !ok || left != 4500 {
		t.Fatalf("adjust = %d, %v, %v", left, ok, err)
	}
	check("adjust", 4500)
	if left, ok, err := redeem(hash, 400, 41, "guest", ""); err != nil || !ok || left != 4100 {
		t.Fatalf("online redeem = %d, %v, %v", left, ok, err)
	}
	check("online redeem", 4100)
	if ok, err := void(id, "lost card", "owner", "o1"); err != nil || !ok {
		t.Fatalf("void = %v, %v", ok, err)
	}
	check("void", 0)
	if n := count(t, e, `SELECT count(*) FROM tb_gift_ledger WHERE card_id = $1`, id); n != 5 {
		t.Errorf("ledger lines = %d, want 5", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_ledger WHERE card_id = $1 AND reason <> '' AND kind IN ('adjust', 'void')`, id); n != 2 {
		t.Errorf("adjust and void lines with a reason = %d, want 2", n)
	}
}

func TestRedeemOverBalanceWritesNothingPG(t *testing.T) {
	e := openPG(t)
	id, hash := seedIssued(t, e, "money", 5000)
	if _, ok, err := redeem(hash, 5001, 0, "editor", "u1"); err != nil || ok {
		t.Fatalf("redeem over the balance = %v, %v", ok, err)
	}
	if _, ok, _ := redeem(hash, 0, 0, "editor", "u1"); ok {
		t.Error("a zero redemption worked")
	}
	if _, ok, _ := redeem(hash, -100, 0, "editor", "u1"); ok {
		t.Error("a negative redemption worked")
	}
	if _, ok, _ := redeem("unknown", 100, 0, "editor", "u1"); ok {
		t.Error("an unknown code worked")
	}
	if sum, balance := ledgerSum(t, e, id); balance != 5000 || sum != 5000 {
		t.Errorf("balance = %d, ledger sum = %d after refusals", balance, sum)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_ledger WHERE card_id = $1`, id); n != 1 {
		t.Errorf("ledger lines = %d, want only the issue line", n)
	}
}

func TestExpiredRefusedPG(t *testing.T) {
	e := openPG(t)
	id, hash := seedIssued(t, e, "money", 5000)
	_, xhash := seedIssued(t, e, "experience", 9000)
	seed(t, e, `UPDATE tb_gift_cards SET valid_until = now() - interval '1 second'`)
	if _, ok, err := redeem(hash, 100, 0, "editor", "u1"); err != nil || ok {
		t.Errorf("redeem on an expired card = %v, %v", ok, err)
	}
	if _, _, ok, err := useCard(xhash, 0, "editor", "u1"); err != nil || ok {
		t.Errorf("use of an expired card = %v, %v", ok, err)
	}
	if _, ok, err := adjust(id, 100, "late", "owner", "o1"); err != nil || ok {
		t.Errorf("adjust of an expired card = %v, %v", ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_ledger WHERE kind <> 'issue'`); n != 0 {
		t.Errorf("%d ledger lines written for expired cards", n)
	}
	if c, err := cardByCode(hash); err != nil || c == nil || !c.Expired(now()) {
		t.Errorf("cardByCode on an expired card = %+v, %v", c, err)
	}
}

func TestVoidThenRedeemRefusedPG(t *testing.T) {
	e := openPG(t)
	id, hash := seedIssued(t, e, "money", 5000)
	if ok, err := void(id, "", "owner", "o1"); err != nil || ok {
		t.Fatalf("void without a reason = %v, %v", ok, err)
	}
	if ok, err := void(id, "chargeback", "owner", "o1"); err != nil || !ok {
		t.Fatalf("void = %v, %v", ok, err)
	}
	if ok, err := void(id, "again", "owner", "o1"); err != nil || ok {
		t.Errorf("second void = %v, %v", ok, err)
	}
	if _, ok, err := redeem(hash, 100, 0, "editor", "u1"); err != nil || ok {
		t.Errorf("redeem on a void card = %v, %v", ok, err)
	}
	if _, ok, _ := adjust(id, 100, "x", "owner", "o1"); ok {
		t.Error("adjust on a void card worked")
	}
	c, err := cardByCode(hash)
	if err != nil || c == nil || c.State != "void" || c.Balance != 0 {
		t.Errorf("cardByCode = %+v, %v", c, err)
	}
	if got := count(t, e, `SELECT amount_cents FROM tb_gift_ledger WHERE card_id = $1 AND kind = 'void'`, id); got != -5000 {
		t.Errorf("void line amount = %d, want -5000", got)
	}
}

func TestAdjustBelowZeroRefusedPG(t *testing.T) {
	e := openPG(t)
	id, hash := seedIssued(t, e, "money", 5000)
	if _, ok, err := adjust(id, -5001, "too much", "owner", "o1"); err != nil || ok {
		t.Errorf("adjust below zero = %v, %v", ok, err)
	}
	if _, ok, _ := adjust(id, 0, "nothing", "owner", "o1"); ok {
		t.Error("a zero adjustment worked")
	}
	if _, ok, _ := adjust(id, 100, "", "owner", "o1"); ok {
		t.Error("an adjustment without a reason worked")
	}
	if left, ok, err := adjust(id, -5000, "cash out", "owner", "o1"); err != nil || !ok || left != 0 {
		t.Fatalf("adjust to zero = %d, %v, %v", left, ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_cards WHERE id = $1 AND closed_at IS NOT NULL`, id); n != 1 {
		t.Error("a card adjusted to zero is not closed")
	}
	if left, ok, _ := adjust(id, 2000, "top up", "owner", "o1"); !ok || left != 2000 {
		t.Errorf("top up after zero = %d, %v", left, ok)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_cards WHERE id = $1 AND closed_at IS NULL`, id); n != 1 {
		t.Error("a topped up card stays closed")
	}
	if sum, balance := ledgerSum(t, e, id); sum != balance || balance != 2000 {
		t.Errorf("balance = %d, ledger sum = %d", balance, sum)
	}
	if _, ok, _ := redeem(hash, 2000, 0, "editor", "u1"); !ok {
		t.Error("redeeming the topped up value failed")
	}
}

func TestUseExperienceCardOncePG(t *testing.T) {
	e := openPG(t)
	id, hash := seedIssued(t, e, "experience", 9000)
	if _, _, ok, _ := useCard(hash, 0, "editor", "u1"); !ok {
		t.Fatal("first use refused")
	}
	if _, _, ok, err := useCard(hash, 0, "editor", "u1"); err != nil || ok {
		t.Errorf("second use = %v, %v", ok, err)
	}
	if _, ok, _ := redeem(hash, 100, 0, "editor", "u1"); ok {
		t.Error("an experience card redeemed as money")
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_ledger WHERE card_id = $1 AND kind = 'use' AND uses_delta = -1`, id); n != 1 {
		t.Errorf("use lines = %d, want 1", n)
	}
}

func TestUseReturnsPartyAndExperiencePG(t *testing.T) {
	e := openPG(t)
	_, hash := seedIssued(t, e, "experience", 9000)
	party, exp, ok, err := useCard(hash, 7, "guest", "")
	if err != nil || !ok || party != 2 || exp != "tasting" {
		t.Errorf("useCard = %d %q %v %v", party, exp, ok, err)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_ledger WHERE booking_id = 7 AND kind = 'use'`); n != 1 {
		t.Error("the use line does not name the booking")
	}
}

func TestOnlineRedeemOncePerBookingPG(t *testing.T) {
	e := openPG(t)
	id, hash := seedIssued(t, e, "money", 5000)
	if _, ok, err := redeem(hash, 1000, 9, "guest", ""); err != nil || !ok {
		t.Fatalf("first redeem = %v, %v", ok, err)
	}
	if _, ok, err := redeem(hash, 1000, 9, "guest", ""); err == nil && ok {
		t.Error("a second debit for one booking worked")
	}
	if sum, balance := ledgerSum(t, e, id); sum != balance || balance != 4000 {
		t.Errorf("balance = %d, ledger sum = %d", balance, sum)
	}
}

func TestCardByCodeShowsNoPersonalDataPG(t *testing.T) {
	e := openPG(t)
	id, hash := seedIssued(t, e, "money", 5000)
	seed(t, e, `UPDATE tb_gift_cards SET buyer_email = 'ada@example.com', recipient_name = 'Grace', message = 'Happy birthday' WHERE id = $1`, id)
	var raw map[string]any
	if err := dbJSON(cardByCodeSQL, &raw, hash); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"buyer_email", "recipient_name", "message", "buyer_name", "recipient_email"} {
		if _, ok := raw[k]; ok {
			t.Errorf("cardByCode answers %s", k)
		}
	}
	if c, err := cardByCode("nope"); err != nil || c != nil {
		t.Errorf("unknown code = %+v, %v", c, err)
	}
	if c, _ := cardByCode(hash); c == nil || c.Balance != 5000 || c.Tail != "ABCD" || c.Currency != "EUR" || c.Kind != "money" {
		t.Errorf("card = %+v", c)
	}
}
