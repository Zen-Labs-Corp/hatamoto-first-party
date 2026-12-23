package main

import (
	"strings"
	"sync"
	"testing"

	"hatamoto.dev/sdk"
)

// TestPGFindParallelOneMail checks 50 parallel posts for one address send exactly one mail, and a later hour-old row is claimable again.
func TestPGFindParallelOneMail(t *testing.T) {
	e := openPG(t)
	e.other = func(string, map[string]any) (string, error) { return "null", nil }
	seed(t, e, `INSERT INTO cg_galleries (code, title, access, client_email, entry_id, entry_url)
VALUES ('findpar001', 'Spring', 'password', 'me@example.com', 'e1', 'https://example.test/g/findpar001')`)
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res := publicPost(t, "/find", nil, "email=Me%40Example.com", nil, "")
			if res.Status != 303 || res.Headers["Location"] != sentLoc {
				t.Errorf("answer = %+v", res)
			}
		}()
	}
	wg.Wait()
	mails := 0
	for _, fn := range e.calls {
		if fn == sdk.FnMailSend {
			mails++
		}
	}
	if mails != 1 {
		t.Fatalf("%d mails for 50 parallel posts, want 1", mails)
	}
	if n := count(t, e, `SELECT count(*) FROM cg_find_limits`); n != 1 {
		t.Errorf("limit rows = %d, want 1", n)
	}
	// An hour later the same address may get a mail again.
	seed(t, e, `UPDATE cg_find_limits SET sent_at = now() - interval '61 minutes'`)
	publicPost(t, "/find", nil, "email=me%40example.com", nil, "")
	if got := strings.Count(strings.Join(e.calls, ","), sdk.FnMailSend); got != 2 {
		t.Errorf("mails after the hour = %d, want 2", got)
	}
}
