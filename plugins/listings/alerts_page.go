package main

import (
	"maps"
	"strings"

	"hatamoto.dev/sdk"
)

const alertsSectionType = "listing_alerts"

// alertsText are the words of the listing_alerts section; the text prop
// overrides them, like the search section's.
var alertsText = map[string]string{
	"alert": "Email me new matches", "alert_email": "Your email", "alert_daily": "Daily", "alert_instant": "Instant", "alert_frequency": "How often",
	"alert_create": "Create alert", "alert_note": "Check your inbox to confirm. Nothing is sent until you do.",
	"alert_all": "All listings", "weekly": "Weekly", "manage": "Your alerts", "change": "Change", "confirm": "Confirm", "renew": "Keep this alert",
	"pending": "Waiting for your confirmation", "delete": "Delete", "delete_all": "Delete all my alerts",
	"sent": "Check your inbox. Nothing is sent until you confirm.", "limit": "Too many alerts were created from here today. Try again tomorrow.",
	"gone": "Your alert was deleted.", "unavailable": "Alerts are not available right now.",
	"expired":     "This link has expired. Open the link in your latest alert email again.",
	"confirmed":   "Your alert is on. Every alert email has links to change or stop it.",
	"no_address":  "Email alerts cannot start yet because the site address is not set. Please let the site owner know.",
	"unsubscribe": "Unsubscribe", "unsubscribe_q": "Stop emails for this alert?", "manage_link": "Change this alert instead",
}

var alertsSentinels = []string{"sent", "limit", "gone", "unavailable", "confirmed", "no_address", "expired"}

// stopPrefix starts the t of the one-button unsubscribe view: stop-<view token>.
const stopPrefix = "stop-"

// confirmPrefix starts the t of the one-button confirm view: confirm-<view token>.
const confirmPrefix = "confirm-"

// manageRow is one alert in the manage view.
type manageRow struct {
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	Frequency string `json:"frequency"`
	Status    string `json:"status"`
	Renewal   bool   `json:"renewal"`
}

// alertsPage fills a listing_alerts block: a status message for a sentinel t,
// the manage view for a view token, otherwise an "all entries" sign-up form. It
// never fails the render: ok is false and the block stays as it was. key
// returns the signing key, nil when unavailable.
func alertsPage(b sdk.Block, t string, s settings, key func() []byte) (sdk.Block, bool) {
	words := maps.Clone(alertsText)
	if m, ok := b.Content["text"].(map[string]any); ok {
		for k := range alertsText {
			if v, ok := m[k].(string); ok && label(v) != "" {
				words[k] = label(v)
			}
		}
	}
	view := map[string]any{}
	switch {
	case t == "":
		k := key()
		if k == nil {
			return b, false
		}
		a := alertView(k, "", searchSpec{Text: words}, searchQuery{}, nil, s)
		if a == nil {
			return b, false
		}
		view["alert"] = a
	case isSentinel(t):
		view["message"] = words[t]
	case strings.HasPrefix(t, stopPrefix):
		v := strings.TrimPrefix(t, stopPrefix)
		if !tokenRe.MatchString(v) {
			view["message"] = words["expired"]
			break
		}
		var row manageRow
		err := dbJSON(`SELECT jsonb_build_object('id', id, 'title', COALESCE(filters->>'title', '')) FROM lst_alerts WHERE view_token_hash = $1 AND view_expires_at > now()`, &row, tokenHash(v))
		switch {
		case err == errNoRows:
			view["message"] = words["expired"]
		case err != nil:
			return b, false
		default:
			title := plainText(row.Title, false)
			if title == "" {
				title = words["alert_all"]
			}
			view["stop"] = map[string]any{"t": v, "id": row.ID, "title": title, "question": words["unsubscribe_q"],
				"button": words["unsubscribe"], "base": alertRoute,
				"manage_href": alertsPathOf(s) + "?t=" + v, "manage_text": words["manage_link"]}
		}
	case strings.HasPrefix(t, confirmPrefix):
		v := strings.TrimPrefix(t, confirmPrefix)
		if !tokenRe.MatchString(v) {
			view["message"] = words["expired"]
			break
		}
		var row struct {
			ID      int64  `json:"id"`
			Title   string `json:"title"`
			Pending bool   `json:"pending"`
		}
		err := dbJSON(`SELECT jsonb_build_object('id', id, 'title', COALESCE(filters->>'title', ''), 'pending', status = 'pending') FROM lst_alerts WHERE view_token_hash = $1 AND view_expires_at > now()`, &row, tokenHash(v))
		switch {
		case err == errNoRows:
			view["message"] = words["expired"]
		case err != nil:
			return b, false
		case !row.Pending:
			view["message"] = words["confirmed"]
		default:
			title := plainText(row.Title, false)
			if title == "" {
				title = words["alert_all"]
			}
			view["confirm"] = map[string]any{"t": v, "id": row.ID, "title": title, "question": words["pending"],
				"button": words["confirm"], "base": alertRoute}
		}
	case !tokenRe.MatchString(t):
		view["message"] = words["expired"]
	default:
		rows, email, err := manageRows(t)
		if err != nil {
			return b, false
		}
		if len(rows) == 0 {
			view["message"] = words["expired"]
			break
		}
		view["manage"] = manageView(t, email, rows, words)
	}
	c := maps.Clone(b.Content)
	if c == nil {
		c = map[string]any{}
	}
	c["lst"] = view
	b.Content = c
	return b, true
}

func isSentinel(t string) bool {
	for _, s := range alertsSentinels {
		if t == s {
			return true
		}
	}
	return false
}

// manageRows reads the alerts of the mailbox a view token proves: none when
// the token is unknown or expired.
func manageRows(view string) ([]manageRow, string, error) {
	var res struct {
		Email  string      `json:"email"`
		Alerts []manageRow `json:"alerts"`
	}
	err := dbJSON(`SELECT jsonb_build_object('email', min(a.email), 'alerts', COALESCE(jsonb_agg(jsonb_build_object(
 'id', a.id, 'title', COALESCE(a.filters->>'title', ''), 'frequency', a.frequency, 'status', a.status,
 'renewal', a.status = 'active' AND a.renewal_sent_at IS NOT NULL) ORDER BY a.created_at, a.id), '[]'::jsonb))
 FROM lst_alerts a WHERE a.email_hash = (SELECT email_hash FROM lst_alerts WHERE view_token_hash = $1 AND view_expires_at > now())`, &res, tokenHash(view))
	if err != nil {
		return nil, "", err
	}
	return res.Alerts, res.Email, nil
}

// manageView is the content key "manage": the masked address and a form per
// alert. The view token appears only in hidden fields.
func manageView(t, email string, rows []manageRow, w map[string]string) map[string]any {
	items := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		title := plainText(r.Title, false)
		if title == "" {
			title = w["alert_all"]
		}
		confirmLabel := w["confirm"]
		if r.Renewal {
			confirmLabel = w["renew"]
		}
		items = append(items, map[string]any{
			"id": r.ID, "title": title, "pending": r.Status == "pending", "confirm_label": confirmLabel,
			"can_confirm": r.Status == "pending" || r.Renewal,
			"freqs": []map[string]any{
				{"v": "daily", "l": w["alert_daily"], "sel": r.Frequency == "daily"},
				{"v": "instant", "l": w["alert_instant"], "sel": r.Frequency == "instant"},
				{"v": "weekly", "l": w["weekly"], "sel": r.Frequency == "weekly"},
			},
		})
	}
	return map[string]any{
		"t": t, "email": maskEmail(email), "freq_label": w["alert_frequency"], "title": w["manage"], "alerts": items, "base": alertRoute,
		"pending_text": w["pending"], "change": w["change"], "delete": w["delete"], "delete_all": w["delete_all"],
	}
}
