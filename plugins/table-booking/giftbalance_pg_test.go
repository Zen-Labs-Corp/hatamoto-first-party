package main

import (
	"strings"
	"testing"
)

// seedCoded stores an active money card whose code body is ABCD2345.
func seedCoded(t *testing.T, e *pgEnvT, cents int64) int64 {
	t.Helper()
	id := seedGiftCard(t, e, "money", cents)
	key, err := hmacKey()
	if err != nil {
		t.Fatal(err)
	}
	seed(t, e, `UPDATE tb_gift_cards SET code_hash = $2, code_tail = '2345' WHERE id = $1`, id, codeHash(key, "ABCD2345"))
	return id
}

func balancePGPost(t *testing.T, code string) (string, string) {
	t.Helper()
	path, q := location(t, publicPost(t, "/gift-cards/balance", "code", code))
	return path, q.Get("step") + "|" + q.Get("t")
}

func TestBalanceFlowPG(t *testing.T) {
	e := openPG(t)
	seedCoded(t, e, 4250)
	path, rest := balancePGPost(t, "gc-abcd-2345")
	tok := strings.TrimPrefix(rest, "|")
	if path != "/gift-cards/balance" || len(tok) != 32 {
		t.Fatalf("%s %q", path, rest)
	}
	// The view token opens the balance page, and the plain token is not stored.
	out, _ := pageFilter(pageIn("/gift-cards/balance", map[string]string{"t": tok}))
	if html := renderSection(t, "tb_gift_balance", placed(t, out, "tb_gift_balance").Content); !strings.Contains(html, "Balance €42.50") {
		t.Errorf("page: %s", markup(html))
	}
	if n := count(t, e, `SELECT count(*) FROM tb_meta WHERE value = $1 OR key LIKE '%' || $1 || '%'`, tok); n != 0 {
		t.Error("the view token is stored in plain text")
	}
	for _, in := range []string{"GC-ZZZZ-2345", "ABCD234"} {
		if _, rest := balancePGPost(t, in); rest != "notfound|" {
			t.Errorf("%q -> %q", in, rest)
		}
	}
}

func TestBalanceRateLimitPG(t *testing.T) {
	e := openPG(t)
	seedCoded(t, e, 4250)
	for i := 1; i <= balanceLimit; i++ {
		if _, rest := balancePGPost(t, "GC-ZZZZ-9999"); rest != "notfound|" {
			t.Fatalf("lookup %d: %q", i, rest)
		}
	}
	// The 31st is refused, even for the right code, and does no lookup.
	if _, rest := balancePGPost(t, "GC-ABCD-2345"); rest != "limit|" {
		t.Errorf("31st: %q", rest)
	}
	if n := count(t, e, `SELECT count(*) FROM tb_meta WHERE key LIKE 'gv:%'`); n != 0 {
		t.Errorf("%d view tokens after the limit", n)
	}
	if n := count(t, e, `SELECT sum((value)::int) FROM tb_meta WHERE key LIKE 'gl:%'`); n != balanceLimit+1 {
		t.Errorf("window count %d", n)
	}
}

func TestBalanceViewTokenExpiresPG(t *testing.T) {
	e := openPG(t)
	seedCoded(t, e, 4250)
	_, rest := balancePGPost(t, "GC-ABCD-2345")
	tok := strings.TrimPrefix(rest, "|")
	if n := count(t, e, `SELECT count(*) FROM tb_meta WHERE key LIKE 'gv:%' AND expires_at BETWEEN now() + interval '9 minutes' AND now() + interval '10 minutes 1 second'`); n != 1 {
		t.Fatal("the view token does not live for ten minutes")
	}
	seed(t, e, `UPDATE tb_meta SET expires_at = now() - interval '1 second' WHERE key LIKE 'gv:%'`)
	out, _ := pageFilter(pageIn("/gift-cards/balance", map[string]string{"t": tok}))
	b := placed(t, out, "tb_gift_balance")
	if b.Content["result"] != nil || b.Content["message"] != giftBalanceText["gone"] {
		t.Errorf("an expired token still shows: %v", b.Content)
	}
}

// A voided or unpaid card gives the same answer as an unknown code.
func TestBalanceNotFoundUniformPG(t *testing.T) {
	e := openPG(t)
	id := seedCoded(t, e, 4250)
	for _, state := range []string{"pending", "void"} {
		seed(t, e, `UPDATE tb_gift_cards SET state = $2 WHERE id = $1`, id, state)
		if path, rest := balancePGPost(t, "GC-ABCD-2345"); path != "/gift-cards/balance" || rest != "notfound|" {
			t.Errorf("%s: %s %q", state, path, rest)
		}
	}
}
