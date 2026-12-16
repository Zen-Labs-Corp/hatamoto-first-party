package main

import (
	"net/url"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// manageListSQL is the running gifts of one donor: never cancelled ones, never
// another donor's.
const manageListSQL = `SELECT COALESCE(jsonb_agg(jsonb_build_object('id', s.id, 'amount_minor', s.amount_minor, 'currency', s.currency,
 'frequency', s.frequency, 'status', s.status, 'label', g.designation_label,
 'started_at', COALESCE(extract(epoch FROM s.started_at)::bigint, 0), 'period_end', COALESCE(extract(epoch FROM s.current_period_end)::bigint, 0)) ORDER BY s.id), '[]'::jsonb)
FROM subscriptions s JOIN gifts g ON g.id = s.gift_id WHERE s.donor_id = $1::bigint AND s.status IN ('active', 'past_due')`

// kvToken is a stored manage token: whose it is.
type kvToken struct {
	Found bool `json:"found"`
	Value struct {
		DonorID int64 `json:"donor_id"`
	} `json:"value"`
}

func kvLookup(key string) (kvToken, error) {
	var got kvToken
	err := callHost(sdk.FnKVGet, map[string]any{"key": key}, &got)
	return got, err
}

// pageManage fills /donate/manage: the email form, or the donor's running
// gifts for a valid token. A mailed link token opens once and is swapped for a
// session token that the page's links carry for 30 minutes. Any trouble shows
// the same "expired" notice, so the page never fails a render and never says
// which part was wrong.
func pageManage(p sdk.PageContext, s settings) sdk.PageContext {
	t := p.Query["t"]
	if t == "" {
		return placeBlock(p, map[string]any{"view": "manage_form", "title": "Manage your gifts",
			"action": "/p/donations/manage/link", "trust": trustContent(s)})
	}
	bad := notice(p, s, "This link has expired or was already used", "Enter your email to get a new link.", pathManage, "Send me a new link")
	if !tokenRe.MatchString(t) {
		return bad
	}

	link, err := kvLookup(tokenKey("link", t))
	if err != nil {
		return bad
	}
	donorID := link.Value.DonorID
	if link.Found {
		if err := callHost(sdk.FnKVDelete, map[string]any{"key": tokenKey("link", t)}, nil); err != nil {
			return bad
		}
		sess, err := newToken()
		if err != nil {
			return bad
		}
		if err := callHost(sdk.FnKVSet, map[string]any{"key": tokenKey("sess", sess),
			"value": map[string]int64{"donor_id": donorID}, "ttl_seconds": manageTTL}, nil); err != nil {
			return bad
		}
		t = sess
	} else {
		sess, err := kvLookup(tokenKey("sess", t))
		if err != nil || !sess.Found {
			return bad
		}
		donorID = sess.Value.DonorID
	}

	var rows []struct {
		ID          int64  `json:"id"`
		AmountMinor int64  `json:"amount_minor"`
		Currency    string `json:"currency"`
		Frequency   string `json:"frequency"`
		Status      string `json:"status"`
		Label       string `json:"label"`
		StartedAt   int64  `json:"started_at"`
		PeriodEnd   int64  `json:"period_end"`
	}
	if err := dbJSON(manageListSQL, &rows, donorID); err != nil {
		return bad
	}
	gifts := []map[string]any{}
	for _, r := range rows {
		g := map[string]any{
			"text":        formatAmount(r.AmountMinor, r.Currency) + " " + r.Frequency + " to " + plainText(r.Label),
			"failed":      r.Status == "past_due",
			"portal_href": "/p/donations/manage/portal?" + url.Values{"t": {t}, "s": {strconv.FormatInt(r.ID, 10)}}.Encode(),
		}
		if r.StartedAt > 0 {
			g["since"] = time.Unix(r.StartedAt, 0).UTC().Format(dateLayout)
		}
		if r.PeriodEnd > 0 {
			g["next"] = time.Unix(r.PeriodEnd, 0).UTC().Format(dateLayout)
		}
		gifts = append(gifts, g)
	}
	return placeBlock(p, map[string]any{"view": "manage_list", "title": "Your gifts", "gifts": gifts, "trust": trustContent(s)})
}
