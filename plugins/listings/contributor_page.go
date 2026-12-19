package main

import (
	"fmt"
	"maps"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

const (
	dashType = "contributor_dashboard"
	dashBase = "/p/listings/c"

	editViewTTL = 30 * time.Minute
)

// dashText are the words of the contributor_dashboard section; the text prop
// overrides each one. The status words match the message keys the /c routes
// put in a view token.
var dashText = map[string]string{
	"signin_title": "Sign in", "signin_note": "We email you a link. It works once, for 15 minutes.", "email": "Email", "send": "Send link",
	"finish_title": "Finish signing in", "finish": "Finish signing in",
	"signed_in_as": "Signed in as", "signout": "Sign out", "signout_all": "Sign out everywhere",
	"delete": "Delete my account", "delete_confirm": "I understand this deletes my account and my claims",
	"account": "Your account", "claimed": "claimed", "new_messages": "%d new messages", "reviews": "%s (%d reviews)",
	"no_claims": "You manage no entry yet.", "state_pending": "Enter your code", "state_waiting": "Waiting for the site owner",
	"claim_title": "Claim %s", "how": "How should we check you manage this entry?",
	"via_domain": "Send a code to %s (an address at the website's domain)", "via_listed": "Send a code to the email on this listing %s",
	"via_manual": "Ask for a manual check", "note": "Tell us your role", "send_code": "Send code",
	"code_title": "Enter the code", "code_note": "We emailed a six-digit code. It works for %d minutes; %d tries.", "code": "Code", "confirm": "Confirm",
	"verified_text": "You now manage %s", "fairness": "Claiming does not change the position in results or the reviews.",
	"waiting_text": "The site owner checks your request.", "locked_text": "Too many tries. Try again tomorrow.",
	// One word per status key of the /c routes.
	"sent": "Check your inbox. The link works once.", "signed_in": "You are signed in.", "signed_out": "Sign in to continue.",
	"deleted": "Your account was deleted.", "code_sent": "We emailed you a code.", "no_listed": "This entry shows no email we can use.",
	"no_domain": "Your address is not at this entry's website domain.", "already": "You already have a request for this entry.",
	"busy": "Too many requests are open for this entry. Try again later.", "bad_code": "Enter the six digits of the code.",
	"expired": "That did not work. Ask for a new code.", "gone": "This entry is not available.", "limit": "Too many tries. Try again tomorrow.",
	"signin_limit": "You asked for too many sign-in links today. Use the last link we sent, or try again tomorrow.",
	"locked":       "Too many tries. Try again tomorrow.", "mail_failed": "We could not send the email. Try again later.",
	"no_claim": "Start a claim first.", "note_needed": "Tell us your role.", "unavailable": "This is not available right now.",
	"verified": "You now manage this entry.", "wait": "A code was sent a moment ago. Use it, or try again later.", "waiting": "The site owner checks your request.",
	"full":      "This entry has no free manager slot.",
	"edit_sent": "Thanks. Your changes go live after the site owner checks them.", "no_change": "Nothing changed.",
	"edit": "Edit details", "edit_title": "Edit %s", "edit_send": "Send changes for checking",
	"edit_note":   "Changes go live after the site team checks them.",
	"edits_off":   "Online review of changes is off on this site; the site owner applies your changes by hand.",
	"submit_sent": "Thanks. We check every new place before it appears.", "duplicate": "Possible duplicate: %s",
	"claim_instead": "Claim it instead", "missing": "Fill in the name, the postcode and a category.", "bad_category": "Choose a category from the list.",
	"too_long": "That is too long. Shorten the text and send again.", "not_manager": "Only a manager of this entry can suggest changes.",
	// The review box (opened from the manage link of a review) and the words of the review routes' messages.
	"review_title": "Your review of %s", "review_status": "Status", "review_unconfirmed": "waiting for your confirmation",
	"review_held": "waiting for a check by a person", "review_published": "published", "your_rating": "Your rating", "stars_label": "%d of 5",
	"review_text": "Your review", "review_month": "Month of your visit", "review_name": "Name shown with your review",
	"review_save": "Save changes", "review_delete": "Delete my review",
	"review_saved": "Your review is saved.", "review_deleted": "Your review was deleted.", "review_gone": "This review is no longer here.",
	"review_invalid": "Check your review and try again.", "report_sent": "We received your report.", "reply_saved": "Your reply is saved.",
	"reply_invalid": "Check your reply and try again.", "not_allowed": "You cannot do that.",
	// The manager's review list: reply and report forms.
	"recent_reviews": "Recent reviews", "visited": "Visited %s", "reply_label": "Your reply", "reply_send": "Reply", "reply_save": "Save reply",
	"report_open": "Report this review", "report_reason": "Reason", "report_details": "Details", "report_send": "Send report",
	"reason_fake": "Not a real visitor", "reason_conflict": "Conflict of interest", "reason_offensive": "Offensive",
	"reason_personal_data": "Personal data", "reason_illegal": "Illegal content", "reason_other": "Other",
	"reply_fairness": "Businesses can reply and report; only the site owner removes reviews.",
	// The entries table of a contributor who posted.
	"entries_title": "Your entries", "col_entry": "Entry", "col_status": "Status", "col_days": "Days left", "col_responses": "Responses", "col_clicks": "Clicks",
	"st_live": "Live", "st_closed": "Closed", "st_review": "In review", "st_draft": "Draft", "st_rejected": "Not accepted", "st_change": "Change waiting",
	"act_edit": "Edit", "act_close": "Close", "act_renew": "Renew", "act_feature": "Feature",
	"entry_closing": "Closing. This takes a few minutes.", "entry_renewing": "Renewing. This takes a few minutes.",
	"entry_featuring": "Featuring. This takes a few minutes.", "no_feature_credit": "You have no featured credit. Buy one first.",
	"no_allowance": "You have nothing left to renew with.", "page_changed": "This form changed. Reload the page and try again.",
	"post_queued": "Thanks. Your entry goes live in a few minutes.", "post_held": "Thanks. Your entry goes live after the site owner checks it.",
	"image_markup":        "Your entry has image code in it (for example <img or ![...]). Images cannot be posted here. Remove it and send again.",
	"post_held_link":      "Thanks. Your entry has a link to another site, so it goes live after the site owner checks it.",
	"field_missing":       "Fill in %s.",
	"delete_entries_note": "Your live entries stay until they expire.",
	// The responses view of one entry and the words of its actions.
	"resp_title": "Responses · %s", "resp_col_name": "Name", "resp_col_applied": "Received", "resp_col_stage": "Stage",
	"resp_today": "today", "resp_days": "%d days", "resp_unknown": "Response from %s", "resp_file": "Download file", "resp_note": "Note",
	"resp_save": "Save", "resp_decline": "Decline", "resp_export": "Export CSV", "resp_digest": "Email me", "resp_instant": "each response",
	"resp_daily": "a daily summary", "resp_hour": "at", "resp_back": "Back", "resp_empty": "No responses yet.", "resp_declined": "Declined",
	"stage_saved": "The stage is saved.", "note_saved": "The note is saved.", "declined_sent": "The decline was sent.",
	"no_file": "This response has no file.", "digest_saved": "Your email setting is saved.",
}

// dashWords is dashText with the block's text prop applied.
func dashWords(b sdk.Block) map[string]string {
	words := maps.Clone(dashText)
	if m, ok := b.Content["text"].(map[string]any); ok {
		for k := range dashText {
			if v, ok := m[k].(string); ok && label(v) != "" {
				words[k] = label(v)
			}
		}
	}
	return words
}

// fillDashboard sets the view model of the first visible contributor_dashboard
// block. It only reads: it never sets a cookie or changes a row, and a failure
// leaves the block as it was.
func fillDashboard(p sdk.PageContext, blocks []sdk.Block, s settings) {
	for i, b := range blocks {
		if b.Type != dashType || b.Hidden {
			continue
		}
		rememberDashPath(p.Path)
		if nb, ok := dashPage(p, b, s); ok {
			blocks[i] = nb
		}
		return
	}
}

// dashPage builds the block: sign-in (or the finish step of a link), the
// dashboard of a signed-in contributor, or the claim steps of one entry.
func dashPage(p sdk.PageContext, b sdk.Block, s settings) (sdk.Block, bool) {
	key, err := hmacSecret()
	if err != nil {
		return b, false
	}
	words := dashWords(b)
	mode, _ := b.Content["mode"].(string)
	if mode != "signin" && mode != "claim" {
		mode = "dashboard"
	}
	var v view
	var target string
	if t := p.Query["t"]; t != "" {
		if sv, ok := readView(key, t); ok {
			v = sv
			if sv.K == "claim" || sv.K == "edit" {
				target = sv.E
			}
		} else if mode == "claim" && entryIDRe.MatchString(t) {
			target = t
		}
	}
	me := sessionOf(p.Cookies)
	if me == nil {
		target = ""
	}
	bk := signBack(key, back{P: p.Path, E: target})
	if bk == "" {
		return b, false
	}
	lst := map[string]any{"base": dashBase, "mode": mode, "b": bk, "e": target}
	if v.K == "rmanage" {
		if box := reviewBox(key, v, s, words); box != nil {
			lst["review"] = box
		}
	}
	if w, ok := words[v.M]; ok && v.M != "" && (v.K == "msg" || v.K == "claim" || v.K == "responses") {
		lst["message"] = w
	}
	if me == nil {
		lst["signin"] = map[string]any{"title": words["signin_title"], "note": words["signin_note"], "email_label": words["email"], "send": words["send"]}
		if v.K == "link" {
			lst["finish"] = map[string]any{"title": words["finish_title"], "button": words["finish"], "t": p.Query["t"]}
		}
	} else {
		lst["c"] = csrfFor(key, me.SidHash)
		lst["me"] = map[string]any{
			"label": words["signed_in_as"], "email": maskAddr(me.Email), "signout": words["signout"], "signout_all": words["signout_all"],
			"delete": words["delete"], "delete_confirm": words["delete_confirm"],
		}
		var ok bool
		if mode == "claim" {
			ok = claimView(lst, s, me, target, v, words)
		} else if v.K == "edit" {
			ok = editView(lst, s, me, target, words)
		} else if v.K == "responses" {
			ok = responsesView(lst, s, me, v.E, words, dashStages(b.Content), p.Path)
		} else {
			ok = dashView(lst, key, p.Path, me, words)
			if ok {
				entriesView(lst, key, me, words, dashSubmitPath(b), p.Path)
			}
		}
		if !ok {
			return b, false
		}
	}
	c := maps.Clone(b.Content)
	if c == nil {
		c = map[string]any{}
	}
	c["lst"] = lst
	b.Content = c
	return b, true
}

// dashClaim is one row of the dashboard query.
type dashClaim struct {
	EntityID    string       `json:"entity_id"`
	Schema      string       `json:"schema"`
	Status      string       `json:"status"`
	Name        string       `json:"name"`
	Path        string       `json:"path"`
	RatingAvg   *float64     `json:"rating_avg"`
	RatingCount int          `json:"rating_count"`
	Messages    int          `json:"messages"`
	Reviews     []dashReview `json:"reviews"`
}

// dashReview is one published review shown to a manager of its entry.
type dashReview struct {
	ID    int64  `json:"id"`
	Stars int    `json:"stars"`
	Name  string `json:"name"`
	Month string `json:"month"`
	Body  string `json:"body"`
	Reply string `json:"reply"`
}

const (
	dashReviewsPerEntry = 10
	dashReviewChars     = 300
	reviewReportPath    = "/p/listings/r/report"
)

// dashView lists the contributor's open claims, approved first, in one query.
// The slots after each row are left to later sections.
func dashView(lst map[string]any, key []byte, path string, me *contributor, words map[string]string) bool {
	var rows []dashClaim
	err := dbJSON(`SELECT COALESCE(jsonb_agg(jsonb_build_object('status', cl.status, 'entity_id', cl.entity_id, 'schema', COALESCE(e.schema_slug, ''), 'name', COALESCE(e.name, ''), 'path', COALESCE(e.path, ''),
 'rating_avg', e.rating_avg, 'rating_count', COALESCE(e.rating_count, 0),
 'messages', (SELECT count(*) FROM lst_enquiries q WHERE q.entity_id = cl.entity_id AND q.status = 'new' AND q.routed = 'contributors'),
 'reviews', CASE WHEN cl.status = 'approved' THEN COALESCE((SELECT jsonb_agg(jsonb_build_object('id', q.id, 'stars', q.stars, 'name', q.public_name,
   'month', q.visit_month, 'body', left(q.body, 300), 'reply', COALESCE(q.reply, '')) ORDER BY q.published_at DESC, q.id DESC)
  FROM (SELECT x.*, p.body AS reply FROM lst_reviews x LEFT JOIN lst_review_replies p ON p.review_id = x.id
   WHERE x.entity_id = cl.entity_id AND x.status = 'published' ORDER BY x.published_at DESC, x.id DESC LIMIT 10) q), '[]'::jsonb) ELSE '[]'::jsonb END)
 ORDER BY (cl.status = 'approved') DESC, cl.created_at, cl.id), '[]'::jsonb)
FROM lst_claims cl LEFT JOIN lst_entries e ON e.entity_id = cl.entity_id
WHERE cl.contributor_id = $1::bigint AND cl.status IN ('pending', 'waiting', 'approved')
 AND NOT EXISTS (SELECT 1 FROM lst_entry_expiry x WHERE x.entity_id = cl.entity_id)`, &rows, me.ID)
	if err != nil {
		return false
	}
	items := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		it := map[string]any{"name": plainText(r.Name, false), "href": sitePath(r.Path)}
		switch r.Status {
		case "approved":
			it["state"] = words["claimed"]
			it["messages"] = fmt.Sprintf(words["new_messages"], r.Messages)
			if r.Schema == suggestSchema && r.EntityID != "" && len(suggestKeys(loadSettings())) > 0 {
				it["edit"] = map[string]any{"href": path + "?t=" + signView(key, view{K: "edit", E: r.EntityID, X: now().Add(editViewTTL).Unix()}), "label": words["edit"]}
			}
			if r.RatingAvg != nil {
				it["rating"] = fmt.Sprintf(words["reviews"], fmt.Sprintf("%.1f", *r.RatingAvg), r.RatingCount)
			}
			if len(r.Reviews) > 0 {
				it["reviews"] = dashReviewItems(r.Reviews, words)
			}
		case "waiting":
			it["state"] = words["state_waiting"]
		default:
			it["state"] = words["state_pending"]
		}
		items = append(items, it)
	}
	lst["dash"] = map[string]any{"title": words["account"], "claims": items, "empty": words["no_claims"],
		"reviews_title": words["recent_reviews"], "reply_label": words["reply_label"], "report_open": words["report_open"],
		"report_reason": words["report_reason"], "report_details": words["report_details"], "report_send": words["report_send"],
		"fairness": words["reply_fairness"]}
	return true
}

// dashReviewItems is the view model of the reviews of one claimed entry: the
// text, the reply so far and the paths of the reply and report forms.
func dashReviewItems(rows []dashReview, words map[string]string) []map[string]any {
	reasons := make([]map[string]any, 0, len(reportReasons))
	for _, k := range reportReasons {
		reasons = append(reasons, map[string]any{"v": k, "l": words["reason_"+k]})
	}
	out := make([]map[string]any, 0, len(rows))
	for _, q := range rows {
		id := strconv.FormatInt(q.ID, 10)
		send := words["reply_send"]
		if q.Reply != "" {
			send = words["reply_save"]
		}
		out = append(out, map[string]any{
			"id": id, "stars": starsText(float64(q.Stars)), "name": plainText(q.Name, false), "visited": fmt.Sprintf(words["visited"], q.Month),
			"body": plainText(q.Body, true), "reply": q.Reply, "reply_action": dashBase + "/reply/" + id, "send": send,
			"report_action": reviewReportPath, "reasons": reasons,
		})
	}
	return out
}

// claimView shows the step of the signed-in contributor's claim on the target
// entry: the method choice, the code form, or its outcome.
func claimView(lst map[string]any, s settings, me *contributor, target string, v view, words map[string]string) bool {
	if target == "" {
		return true
	}
	e := resolveEntryID(s, target)
	if e == nil {
		lst["message"] = words["gone"]
		return true
	}
	var cl struct {
		Status string `json:"status"`
		Locked bool   `json:"locked"`
	}
	err := dbJSON(`SELECT jsonb_build_object('status', status, 'locked', coalesce(locked_until > now(), false)) FROM lst_claims
WHERE contributor_id = $1::bigint AND entity_id = $2::text AND status IN ('pending', 'waiting', 'approved')`, &cl, me.ID, e.ID)
	if err != nil && err != errNoRows {
		return false
	}
	name := plainText(e.Name, false)
	box := map[string]any{"title": fmt.Sprintf(words["claim_title"], name), "fairness": words["fairness"]}
	switch cl.Status {
	case "approved":
		box["done"] = fmt.Sprintf(words["verified_text"], name)
	case "waiting":
		box["done"] = words["waiting_text"]
	case "pending":
		if cl.Locked {
			box["done"] = words["locked_text"]
			break
		}
		box["code"] = map[string]any{"title": words["code_title"], "label": words["code"], "confirm": words["confirm"],
			"note": fmt.Sprintf(words["code_note"], s.ClaimCodeMinutes, s.ClaimCodeTries)}
	default:
		methods := []map[string]any{}
		if to, msg := claimTarget(s, e, me, "domain"); msg == "" {
			methods = append(methods, map[string]any{"v": "domain", "l": fmt.Sprintf(words["via_domain"], maskAddr(to))})
		}
		if to, msg := claimTarget(s, e, me, "listed"); msg == "" {
			methods = append(methods, map[string]any{"v": "listed", "l": fmt.Sprintf(words["via_listed"], maskAddr(to))})
		}
		methods = append(methods, map[string]any{"v": "manual", "l": words["via_manual"]})
		methods[0]["on"] = true
		box["how"] = words["how"]
		box["methods"] = methods
		box["note_label"] = words["note"]
		box["send"] = words["send_code"]
	}
	lst["claim"] = box
	return true
}
