package main

import (
	"testing"
)

// seedListCard stores a card in any state; kind money or experience.
func seedListCard(t *testing.T, e *pgEnvT, kind, state string, amount, balance int64, uses int, validUntil, sendAt, recipient string) int64 {
	t.Helper()
	code, party := "NULL", 0
	if kind == "experience" {
		code, party = "'tasting'", 2
	}
	seed(t, e, `INSERT INTO tb_gift_cards (kind, state, currency, amount_cents, balance_cents, uses_left, experience_code, experience_name, party, prefix, code_tail,
		code_hash, token_hash, recipient_name, send_at, sent_at, valid_until)
		VALUES ($1, $2, 'EUR', $3, $4, $5, `+code+`, CASE WHEN $1 = 'experience' THEN 'Tasting' ELSE '' END, $6, 'GC', 'ABCD', md5(random()::text), md5(random()::text), NULLIF($9, ''),
		$8::timestamptz, CASE WHEN $2 = 'pending' THEN NULL WHEN $8::timestamptz > now() THEN NULL ELSE $8::timestamptz END, NULLIF($7, '')::timestamptz)`,
		kind, state, amount, balance, uses, party, validUntil, sendAt, recipient)
	var id int64
	if err := dbJSON(`SELECT to_jsonb(max(id)) FROM tb_gift_cards`, &id); err != nil {
		t.Fatal(err)
	}
	return id
}

const (
	past   = "2020-01-01T00:00:00Z"
	future = "2090-01-01T00:00:00Z"
)

func TestLiabilityPG(t *testing.T) {
	e := openPG(t)
	seedListCard(t, e, "money", "active", 5000, 1150, 0, future, past, "")                   // counts 1150
	seedListCard(t, e, "experience", "active", 9000, 0, 1, future, past, "")                 // counts 9000
	seedListCard(t, e, "money", "active", 5000, 0, 0, future, past, "")                      // spent
	seedListCard(t, e, "experience", "active", 9000, 0, 0, future, past, "")                 // used up
	seedListCard(t, e, "money", "active", 5000, 4000, 0, past, past, "")                     // expired
	seedListCard(t, e, "experience", "active", 9000, 0, 1, past, past, "")                   // expired
	seedListCard(t, e, "money", "void", 5000, 0, 0, future, past, "")                        // void
	seedListCard(t, e, "money", "pending", 5000, 0, 0, "", future, "")                       // pending
	seedListCard(t, e, "money", "active", 1000, 1000, 0, future, "2091-01-01T00:00:00Z", "") // scheduled still counts: 1000
	got, err := liability()
	if err != nil {
		t.Fatal(err)
	}
	if got != 1150+9000+1000 {
		t.Errorf("liability = %d, want 11150", got)
	}
}

func TestLiabilityEmptyPG(t *testing.T) {
	openPG(t)
	if got, err := liability(); err != nil || got != 0 {
		t.Errorf("liability of no cards = %d, %v", got, err)
	}
}

func TestDerivedStatesPG(t *testing.T) {
	e := openPG(t)
	ids := map[string]int64{
		"active":    seedListCard(t, e, "money", "active", 5000, 100, 0, future, past, "Ann"),
		"spent":     seedListCard(t, e, "money", "active", 5000, 0, 0, future, past, "Bob"),
		"spentexp":  seedListCard(t, e, "experience", "active", 9000, 0, 0, future, past, "Cy"),
		"expired":   seedListCard(t, e, "money", "active", 5000, 100, 0, past, past, "Di"),
		"void":      seedListCard(t, e, "money", "void", 5000, 0, 0, future, past, "Ed"),
		"pending":   seedListCard(t, e, "money", "pending", 5000, 0, 0, "", past, "Flo"),
		"scheduled": seedListCard(t, e, "money", "active", 5000, 5000, 0, future, "2091-01-01T00:00:00Z", "Gus"),
	}
	rows, err := giftList(200, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(ids) {
		t.Fatalf("%d rows, want %d", len(rows), len(ids))
	}
	got := map[int64]string{}
	for _, r := range rows {
		got[r.ID] = r.State
	}
	want := map[string]string{"active": "active", "spent": "spent", "spentexp": "spent", "expired": "expired", "void": "void", "pending": "pending", "scheduled": "scheduled"}
	for k, id := range ids {
		if got[id] != want[k] {
			t.Errorf("%s card state = %q, want %q", k, got[id], want[k])
		}
	}
	if rows[0].ID != ids["scheduled"] {
		t.Errorf("newest first: got id %d first, want %d", rows[0].ID, ids["scheduled"])
	}
	if rows, _ := giftList(200, "", false); len(rows) != len(ids)-1 {
		t.Errorf("without pending: %d rows, want %d", len(rows), len(ids)-1)
	}
	if rows, _ := giftList(3, "", true); len(rows) != 3 {
		t.Errorf("limit 3 gave %d rows", len(rows))
	}
}

func TestGiftListFilterPG(t *testing.T) {
	e := openPG(t)
	seedListCard(t, e, "money", "active", 5000, 100, 0, future, past, "Ada Lovelace")
	seedListCard(t, e, "money", "active", 5000, 100, 0, future, past, "Grace Hopper")
	seed(t, e, `UPDATE tb_gift_cards SET code_tail = '7Q4K' WHERE recipient_name = 'Grace Hopper'`)
	for q, want := range map[string]int{"": 2, "love": 1, "LOVE": 1, "abcd": 1, "7q4k": 1, "nobody": 0, "%": 0, "_": 0} {
		rows, err := giftList(200, q, true)
		if err != nil || len(rows) != want {
			t.Errorf("filter %q: %d rows, %v; want %d", q, len(rows), err, want)
		}
	}
	rows, _ := giftList(200, "grace", true)
	if len(rows) != 1 || rows[0].To != "Grace Hopper" || rows[0].Tail != "7Q4K" || rows[0].Amount != 5000 || rows[0].Left != 100 {
		t.Errorf("row = %+v", rows)
	}
}
