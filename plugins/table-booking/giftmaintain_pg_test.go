package main

import "testing"

// seedAged stores a card of the given state with its dates as SQL
// expressions and one ledger line, and returns its id.
func seedAged(t *testing.T, e *pgEnvT, state, validUntil, closedAt, createdAt string) int64 {
	t.Helper()
	seed(t, e, `INSERT INTO tb_gift_cards (kind, state, currency, amount_cents, balance_cents, prefix, code_tail, code_hash, token_hash, send_at, valid_until, closed_at, created_at)
		VALUES ('money', $1, 'EUR', 5000, 0, 'GC', 'ABCD', md5(random()::text), md5(random()::text), now(), `+validUntil+`, `+closedAt+`, `+createdAt+`)`, state)
	id := count(t, e, `SELECT max(id) FROM tb_gift_cards`)
	seed(t, e, `INSERT INTO tb_gift_ledger (card_id, kind, amount_cents, balance_after, by_role) VALUES ($1, 'issue', 5000, 5000, 'system')`, id)
	return id
}

func giftExists(t *testing.T, e *pgEnvT, id int64) bool {
	t.Helper()
	return count(t, e, `SELECT count(*) FROM tb_gift_cards WHERE id = $1`, id) == 1
}

func TestRetentionPurgePG(t *testing.T) {
	e := openPG(t)
	old := seedAged(t, e, "active", "now() - interval '7 years'", "NULL", "now() - interval '8 years'")
	recent := seedAged(t, e, "active", "now() - interval '5 years'", "NULL", "now() - interval '6 years'")
	spent := seedAged(t, e, "active", "now() - interval '6 years 6 months'", "now() - interval '7 years'", "now() - interval '8 years'")
	void := seedAged(t, e, "void", "now() + interval '1 year'", "now() - interval '2 years'", "now() - interval '3 years'")
	live := seedAged(t, e, "active", "now() + interval '1 year'", "NULL", "now() - interval '9 years'")
	batches("giftretention", purgeGiftsSQL, 6, batchSize)
	for id, want := range map[int64]bool{old: false, spent: false, recent: true, void: true, live: true} {
		if got := giftExists(t, e, id); got != want {
			t.Errorf("card %d exists = %v, want %v", id, got, want)
		}
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_ledger WHERE card_id IN ($1, $2)`, old, spent); n != 0 {
		t.Errorf("%d ledger lines of purged cards remain", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_gift_ledger WHERE card_id IN ($1, $2, $3)`, recent, void, live); n != 3 {
		t.Errorf("%d ledger lines of kept cards, want 3", n)
	}
}

func TestPendingSweepPG(t *testing.T) {
	e := openPG(t)
	stale := seedAged(t, e, "pending", "NULL", "NULL", "now() - interval '5 days'")
	fresh := seedAged(t, e, "pending", "NULL", "NULL", "now() - interval '1 day'")
	retry := seedAged(t, e, "pending", "NULL", "NULL", "now() - interval '3 days'")
	flagged := seedAged(t, e, "pending", "NULL", "now() - interval '5 days'", "now() - interval '9 days'")
	active := seedAged(t, e, "active", "now() + interval '1 year'", "NULL", "now() - interval '3 days'")
	batches("giftpending", dropPendingGiftsSQL, batchSize)
	for id, want := range map[int64]bool{stale: false, fresh: true, retry: true, flagged: true, active: true} {
		if got := giftExists(t, e, id); got != want {
			t.Errorf("card %d exists = %v, want %v", id, got, want)
		}
	}
}

func TestGiftMetaSweepPG(t *testing.T) {
	e := openPG(t)
	seed(t, e, `INSERT INTO tb_meta (key, value, expires_at) VALUES
		('gl:1', '1', now() - interval '1 hour'), ('gv:old', '1', now() - interval '1 hour'),
		('gl:2', '1', now() + interval '1 hour'), ('gv:new', '1', now() + interval '1 hour'),
		('ft:old', '1', now() - interval '1 hour'), ('other', '1', now() - interval '1 hour')`)
	batches("giftmeta", dropGiftMetaSQL, batchSize)
	if n := count(t, e, `SELECT count(*) FROM tb_meta WHERE key IN ('gl:1', 'gv:old')`); n != 0 {
		t.Errorf("%d expired gift keys remain", n)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_meta WHERE key IN ('gl:2', 'gv:new', 'ft:old', 'other')`); n != 4 {
		t.Errorf("%d other keys remain, want 4", n)
	}
}
