package main

import (
	"encoding/json"
	"html"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const (
	// welcomeQueuePerTick is how many members one tick adds to the welcome queue.
	welcomeQueuePerTick = 50
	defaultWelcomeText  = "Thanks for confirming your email address. You are on the list."
)

const (
	// sqlWelcomeCandidates are members who confirmed through the signup form
	// after the plugin got its newsletter tables and have no welcome yet. Members
	// added by an admin or imported, and members confirmed earlier, get none.
	// Students added by a course enrolment get it only when they joined a list.
	sqlWelcomeCandidates = `SELECT coalesce(jsonb_agg(x.id ORDER BY x.id), '[]'::jsonb) FROM (SELECT m.id FROM members m ` +
		`WHERE m.status = 'active' AND m.added_by = 'form' ` +
		`AND (m.source <> 'enrol' OR EXISTS (SELECT 1 FROM member_segments ms JOIN segments g ON g.id = ms.segment_id ` +
		`WHERE ms.member_id = m.id AND g.kind = 'list')) ` +
		`AND m.confirmed_at >= (SELECT value::timestamptz FROM newsletter_meta WHERE key = 'welcome_since') ` +
		`AND NOT EXISTS (SELECT 1 FROM welcomes w WHERE w.member_id = m.id) ORDER BY m.id LIMIT $1::int) x`
	sqlWelcomeInsert = `INSERT INTO welcomes (member_id, code, state) SELECT (x->>'m')::bigint, x->>'c', 'queued' ` +
		`FROM jsonb_array_elements($1::jsonb) x ON CONFLICT DO NOTHING`
	sqlWelcomeQueued = `SELECT coalesce(jsonb_agg(jsonb_build_object('member_id', x.member_id, 'code', x.code, 'email', x.email, ` +
		`'status', x.status, 'consent_at', x.confirmed_at) ORDER BY x.member_id), '[]'::jsonb) FROM (SELECT w.member_id, w.code, m.email, m.status, m.confirmed_at ` +
		`FROM welcomes w JOIN members m ON m.id = w.member_id WHERE w.state = 'queued' ORDER BY w.member_id LIMIT $1::int) x`
	sqlWelcomeSettle = `UPDATE welcomes SET state = $2 WHERE member_id = $1::bigint AND state = 'queued'`
)

type welcomeRow struct {
	MemberID  int64      `json:"member_id"`
	Code      string     `json:"code"`
	Email     string     `json:"email"`
	Status    string     `json:"status"`
	ConsentAt *time.Time `json:"consent_at"`
}

// sendWelcomes mails the welcome of members who just confirmed. It draws from
// the tick's site mail budget first (D26); the send tick gets what is left. It
// never returns an error: a failed step is logged by name and host code.
func sendWelcomes(b *budget) {
	s, err := loadNL()
	if err != nil {
		logWarn("welcome: settings " + hostCode(err))
		return
	}
	if !s.welcomeOn() {
		return
	}
	var cands []int64
	if err := dbJSON(sqlWelcomeCandidates, &cands, welcomeQueuePerTick); err != nil {
		logWarn("welcome: candidates " + hostCode(err))
		return
	}
	if len(cands) > 0 {
		type pair struct {
			M int64  `json:"m"`
			C string `json:"c"`
		}
		var pairs []pair
		for _, id := range cands {
			code, err := newCode()
			if err != nil {
				logWarn("welcome: code")
				return
			}
			pairs = append(pairs, pair{id, code})
		}
		raw, _ := json.Marshal(pairs)
		if err := dbExec(sqlWelcomeInsert, string(raw)); err != nil {
			logWarn("welcome: queue " + hostCode(err))
			return
		}
	}
	limit := siteBudget(mailQuota()) - b.siteUsed
	if limit < 1 {
		return
	}
	var rows []welcomeRow
	if err := dbJSON(sqlWelcomeQueued, &rows, limit); err != nil {
		logWarn("welcome: queued " + hostCode(err))
		return
	}
	if len(rows) == 0 {
		return
	}
	key, err := nlKey()
	if err != nil {
		logWarn("welcome: key " + hostCode(err))
		return
	}
	origin, err := siteBase()
	if err != nil {
		logWarn("welcome: site address unknown")
		return
	}
	hashes := make([]string, len(rows))
	for i, r := range rows {
		hashes[i] = suppressHash(key, r.Email)
	}
	hj, _ := json.Marshal(hashes)
	var supp []suppRow
	if err := dbJSON(sqlSuppressionsFor, &supp, string(hj)); err != nil {
		logWarn("welcome: suppressions " + hostCode(err))
		return
	}
	suppressed := map[string]suppRow{}
	for _, sr := range supp {
		suppressed[sr.Hash] = sr
	}
	for i, r := range rows {
		state := "sent"
		sr, hit := suppressed[hashes[i]]
		switch {
		case r.Status != "active":
			state = "failed"
		case hit && !ignoredSuppression(sr, r.ConsentAt):
			state = "failed"
			logWarn("welcome: skipped a suppressed address")
		default:
			subject, text, htmlPart := welcomeMail(s, origin+"/p/members/unsubscribe?t="+signTok(key, kindListUnsub, r.Code))
			b.siteUsed++
			err := callHost(sdk.FnMailSend, map[string]any{"to": []string{r.Email}, "subject": subject, "text": text, "html": htmlPart}, nil)
			if err != nil {
				code := hostCode(err)
				if code == sdk.ErrRateLimited || code == sdk.ErrUnavailable {
					return
				}
				logWarn("welcome: mail " + code)
				state = "failed"
			}
		}
		if err := dbExec(sqlWelcomeSettle, r.MemberID, state); err != nil {
			logWarn("welcome: settle " + hostCode(err))
			return
		}
	}
}

// welcomeMail is the welcome: the owner's text, the postal address and the
// unsubscribe link.
func welcomeMail(s nlSettings, unsubURL string) (subject, text, htmlPart string) {
	subject = truncateBytes(oneLine(s.WelcomeSubject), maxSubjectBytes)
	if subject == "" {
		subject = "Welcome"
	}
	body := strings.TrimSpace(s.WelcomeText)
	if body == "" {
		body = defaultWelcomeText
	}
	address := strings.TrimSpace(s.PostalAddress)
	text = body + "\n\n--\n"
	htmlPart = "<p>" + brLines(body) + "</p>\n<hr>\n"
	if address != "" {
		text += address + "\n"
		htmlPart += "<p><small>" + brLines(address) + "</small></p>\n"
	}
	text += "Unsubscribe: " + unsubURL + "\n"
	htmlPart += `<p><small><a href="` + html.EscapeString(unsubURL) + `">Unsubscribe</a></small></p>`
	return subject, text, htmlPart
}
