package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"

	"hatamoto.dev/sdk"
)

// sqlFindLimit claims the find mail slot of an address hash in one atomic
// upsert: it changes 1 row for the single post that wins the hour and 0 rows
// when a mail went out in the last hour, even under concurrent posts. $1 recipient hash.
const sqlFindLimit = `INSERT INTO cg_find_limits (recipient_hash) VALUES ($1::text)
ON CONFLICT (recipient_hash) DO UPDATE SET sent_at = now()
WHERE cg_find_limits.sent_at < now() - interval '1 hour'`

// sqlFindGalleries lists the open galleries of an address with an absolute
// entry address (relative ones would not work in a mail). $1 lower-case
// address, $2 today (UTC). Newest gallery date first, at most 20.
const sqlFindGalleries = `SELECT coalesce(jsonb_agg(jsonb_build_object('title', t.title, 'entry_url', t.entry_url,
  'closes_on', to_char(t.closes_on, 'YYYY-MM-DD')) ORDER BY t.gallery_date DESC NULLS LAST, t.id), '[]'::jsonb)
FROM (SELECT g.id, g.title, g.entry_url, g.closes_on, g.gallery_date FROM cg_galleries g
  WHERE g.entry_id IS NOT NULL AND g.closed_at IS NULL AND (g.closes_on IS NULL OR g.closes_on >= $2::date)
    AND g.entry_url ~ '^https?://'
    AND (lower(g.client_email) = $1::text OR EXISTS (SELECT 1 FROM cg_visitors v WHERE v.gallery_id = g.id AND v.email = $1::text))
  ORDER BY g.gallery_date DESC NULLS LAST, g.id LIMIT 20) t`

// foundGallery is one row of sqlFindGalleries.
type foundGallery struct {
	Title    string  `json:"title"`
	EntryURL string  `json:"entry_url"`
	ClosesOn *string `json:"closes_on"`
}

// serveFind answers POST /find. Whatever the address is (known, unknown,
// malformed, limited, mail failing) the answer is the same redirect, so the
// reply tells nothing about which addresses have galleries.
func serveFind(r sdk.HTTPRequest) sdk.HTTPResponse {
	reply := see303("/galleries", url.Values{"view": {"sent"}})
	form, status := parseForm(r)
	if status != 0 {
		return plain(status, "bad request")
	}
	email := strings.ToLower(formValue(form, "email"))
	if !looksLikeEmail(email) {
		return reply
	}
	sum := sha256.Sum256([]byte(email))
	n, err := dbExecN(sqlFindLimit, hex.EncodeToString(sum[:]))
	if err != nil || n == 0 {
		return reply
	}
	var list []foundGallery
	if err := dbJSON(sqlFindGalleries, &list, email, today()); err != nil || len(list) == 0 {
		return reply
	}
	err = callHost(sdk.FnMailSend, sdk.MailSendArgs{To: []string{email}, Subject: "Your gallery links", Text: findMailText(list, loadSettings().OwnerEmail)}, nil)
	if err != nil {
		_ = callHost(sdk.FnLog, map[string]any{"level": "warn", "message": "client-gallery find mail failed: " + hostCode(err)}, nil)
	}
	return reply
}

// findMailText lists each gallery as "title - link (open until date)".
func findMailText(list []foundGallery, ownerEmail string) string {
	var b strings.Builder
	b.WriteString("Here are your gallery links:\n\n")
	for _, g := range list {
		fmt.Fprintf(&b, "%s - %s", g.Title, g.EntryURL)
		if g.ClosesOn != nil {
			fmt.Fprintf(&b, " (open until %s)", *g.ClosesOn)
		}
		b.WriteString("\n")
	}
	if ownerEmail != "" {
		fmt.Fprintf(&b, "\nQuestions? Write to %s.\n", ownerEmail)
	}
	return b.String()
}
