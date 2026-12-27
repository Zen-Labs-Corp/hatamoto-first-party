package main

// Site sign-in: with signin_mode "site" the customer is whoever the site's
// access provider says the visitor is (access.visitor). No cookie, token or
// session row of this plugin is involved.

// siteCustomerSQL finds or makes the customer of a provider subject. $1 subject,
// $2 verified email (lower case; empty looks the subject up only), $3 email key.
//
//	bs   the row of this subject
//	bm   with no such row, the row of the same address, to be linked once: the
//	     subject is overwritten (a provider that changed its subject keeps its
//	     customer); an exact address only, never the looser email key
//	ins  with neither, a new row; signed_in_at is set so the retention prune
//	     never takes it for an abandoned sign-in
//
// An anonymised row is never found. The insert yields nothing when a parallel
// request won the race; the caller reads again.
const siteCustomerSQL = `WITH bs AS (SELECT id, email, name FROM cb_customers WHERE access_subject = $1::text AND anonymised_at IS NULL), ` +
	`touch AS (UPDATE cb_customers SET last_seen_at = now() WHERE id IN (SELECT id FROM bs) AND last_seen_at < now() - interval '1 hour'), ` +
	`bm AS (SELECT id FROM cb_customers WHERE $2::text <> '' AND NOT EXISTS (SELECT 1 FROM bs) AND anonymised_at IS NULL AND lower(email) = $2::text ORDER BY id LIMIT 1), ` +
	`rl AS (UPDATE cb_customers SET access_subject = $1::text, signed_in_at = COALESCE(signed_in_at, now()), last_seen_at = now() ` +
	`WHERE id IN (SELECT id FROM bm) RETURNING id, email, name), ` +
	`ins AS (INSERT INTO cb_customers (email, email_key, access_subject, signed_in_at) SELECT $2::text, $3::text, $1::text, now() ` +
	`WHERE $2::text <> '' AND NOT EXISTS (SELECT 1 FROM bs) AND NOT EXISTS (SELECT 1 FROM bm) ON CONFLICT DO NOTHING RETURNING id, email, name) ` +
	`SELECT (SELECT to_jsonb(r) FROM (SELECT id, email, name FROM bs UNION ALL SELECT id, email, name FROM rl UNION ALL SELECT id, email, name FROM ins LIMIT 1) r)`

// siteSession is the customer session of an identified visitor: nil for an
// anonymous one, and for a subject that has no customer yet and no verified
// email to make one with. ID is 0 and the CSRF value is derived from the
// subject, so a form of one visitor never passes as another's.
func siteSession(v visitor, key []byte) (*customerSession, error) {
	if !v.identified() {
		return nil, nil
	}
	ek := ""
	if v.Email != "" {
		ek = emailKey(key, v.Email)
	}
	var row *struct {
		ID    int64  `json:"id"`
		Email string `json:"email"`
		Name  string `json:"name"`
	}
	for try := 0; try < 2 && row == nil; try++ {
		if err := dbJSON(siteCustomerSQL, &row, v.Subject, v.Email, ek); err != nil {
			return nil, err
		}
	}
	if row == nil {
		return nil, nil
	}
	return &customerSession{CustomerID: row.ID, Email: row.Email, Name: row.Name, CSRF: csrfFor(key, "site:"+mac(key, v.Subject)), Level: v.Level, Tiers: v.Tiers}, nil
}
