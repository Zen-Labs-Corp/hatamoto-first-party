package main

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const (
	// leaseTime is how long a claimed row is held: well past one tick.
	leaseTime = 2 * time.Minute
	// maxCallsPerTick bounds the claim rounds of one tick.
	maxCallsPerTick = 20
	// maxFanoutPages bounds the fan-out pages per issue and tick, so sending
	// is not starved by a large audience.
	maxFanoutPages = 3
	// maxAttempts is the calls a message gets before it is given up.
	maxAttempts = 5
	// renderWindow is the rendered bytes (html and text) held at once: a batch
	// is built, sent and dropped before the next is rendered. The plugin's
	// memory is 16 MiB; the window, its encoded copy and one request body
	// (Postmark: pmMaxBytes) stay well under 1 MiB together.
	renderWindow = 128 << 10
	// sharedWindow bounds the tokens of the shared messages held at once: they
	// hold no body, so the window is larger than renderWindow.
	sharedWindow = 384 << 10
)

// retryDelays are the waits before attempt 2, 3, 4 and 5.
var retryDelays = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour}

// providerFn picks the adapter; tests swap it.
var providerFn = pickProvider

// A row is claimed (lease), marked sending in one UPDATE before its provider
// call, and settled after it. A row still sending when its lease ends is
// unknown: the provider may have accepted it, so it is never sent again.
const (
	sqlExpireLeases = `UPDATE sends SET state = 'unknown', reason = 'lease_expired', lease_until = '-infinity'::timestamptz ` +
		`WHERE state = 'sending' AND lease_until < $1::timestamptz`
	issueColumns = `jsonb_build_object('id', id, 'entity_id', entity_id, 'subject', subject, 'audience', audience, ` +
		`'mode', mode, 'state', state, 'provider', provider, 'fanout_after', fanout_after, 'blocked_reason', blocked_reason, 'access', access)`
	// Paused issues sort last, so they cannot crowd out one that can send.
	sqlActiveIssues = `SELECT coalesce(jsonb_agg(` + issueColumns + ` ORDER BY id), '[]'::jsonb) ` +
		`FROM (SELECT * FROM issues WHERE state IN ('started', 'sending') ORDER BY (blocked_reason <> ''), id LIMIT 10) i`
	// sqlPlannedIssues are the "send when published" issues the tick checks for
	// a dropped publish event; a query of their own, so the active issues never
	// starve them.
	sqlPlannedIssues = `SELECT coalesce(jsonb_agg(` + issueColumns + ` ORDER BY id), '[]'::jsonb) ` +
		`FROM (SELECT * FROM issues WHERE state = 'planned' AND mode = 'on_publish' ORDER BY id LIMIT 10) i`
	sqlClaim = `WITH c AS (SELECT s.id FROM sends s WHERE s.state = 'queued' AND s.next_attempt_at <= $1::timestamptz ` +
		`AND s.lease_until <= $1::timestamptz AND s.issue_id IN (SELECT x::bigint FROM jsonb_array_elements_text($4::jsonb) x) ` +
		`AND EXISTS (SELECT 1 FROM issues i WHERE i.id = s.issue_id AND i.state IN ('started', 'sending')) ` +
		`ORDER BY s.issue_id, s.id LIMIT $3::int FOR UPDATE SKIP LOCKED), ` +
		`u AS (UPDATE sends t SET lease_until = $2::timestamptz FROM c WHERE t.id = c.id ` +
		`RETURNING t.id, t.issue_id, t.member_id, t.code, t.variant, t.attempts) ` +
		`SELECT coalesce(jsonb_agg(jsonb_build_object('id', u.id, 'issue_id', u.issue_id, 'code', u.code, 'variant', u.variant, ` +
		`'attempts', u.attempts, 'email', m.email, 'status', m.status, ` +
		`'consent_at', (SELECT max(c2.confirmed_at) FROM consents c2 WHERE c2.member_id = u.member_id AND c2.confirmed)) ORDER BY u.id), '[]'::jsonb) ` +
		`FROM u JOIN members m ON m.id = u.member_id`
	sqlMarkSending = `WITH u AS (UPDATE sends SET state = 'sending', lease_until = $2::timestamptz ` +
		`WHERE id IN (SELECT x::bigint FROM jsonb_array_elements_text($1::jsonb) x) AND state = 'queued' ` +
		`AND EXISTS (SELECT 1 FROM issues i WHERE i.id = sends.issue_id AND i.state IN ('started', 'sending')) RETURNING id) ` +
		`SELECT coalesce(jsonb_agg(id ORDER BY id), '[]'::jsonb) FROM u`
	sqlSettle = `UPDATE sends s SET state = x.st, reason = x.r, provider_message_id = x.p, attempts = s.attempts + x.a, ` +
		`next_attempt_at = coalesce(nullif(x.n, '')::timestamptz, s.next_attempt_at), ` +
		`sent_at = CASE WHEN x.st = 'sent' THEN $3::timestamptz ELSE s.sent_at END, lease_until = '-infinity'::timestamptz ` +
		`FROM jsonb_to_recordset($1::jsonb) AS x(i bigint, st text, r text, p text, a int, n text) ` +
		`WHERE s.id = x.i AND s.state = $2`
	sqlRelease = `UPDATE sends SET lease_until = '-infinity'::timestamptz ` +
		`WHERE id IN (SELECT x::bigint FROM jsonb_array_elements_text($1::jsonb) x) AND state = 'queued'`
	sqlLinksInsert = `INSERT INTO issue_links (issue_id, idx, path) SELECT $1::bigint, (x->>'i')::int, x->>'p' ` +
		`FROM jsonb_array_elements($2::jsonb) x ON CONFLICT (issue_id, idx) DO NOTHING`
	sqlLinksSelect    = `SELECT coalesce(jsonb_agg(jsonb_build_object('i', idx, 'p', path)), '[]'::jsonb) FROM issue_links WHERE issue_id = $1::bigint`
	sqlFreezeAccess   = `UPDATE issues SET access = $2::jsonb WHERE id = $1::bigint AND access IS NULL`
	sqlBounceSuppress = `INSERT INTO suppressions (hash, reason) VALUES ($1, $2) ON CONFLICT (hash) DO NOTHING`
	sqlStartSending   = `UPDATE issues SET state = 'sending' WHERE id = $1::bigint AND state = 'started'`
	sqlCloseIssues    = `UPDATE issues SET state = 'done', finished_at = $1::timestamptz WHERE state = 'sending' ` +
		`AND NOT EXISTS (SELECT 1 FROM sends WHERE issue_id = issues.id AND state IN ('queued', 'sending')) ` +
		`AND NOT EXISTS (SELECT 1 FROM sends WHERE issue_id = issues.id AND state = 'unknown' AND check_after IS NOT NULL)`
	sqlSetBlock = `UPDATE issues SET blocked_reason = $2 WHERE id IN (SELECT x::bigint FROM jsonb_array_elements_text($1::jsonb) x) AND state IN ('started', 'sending')`
)

// queueRow is a claimed send with what the message needs.
type queueRow struct {
	ID        int64      `json:"id"`
	IssueID   int64      `json:"issue_id"`
	Code      string     `json:"code"`
	Variant   string     `json:"variant"`
	Attempts  int        `json:"attempts"`
	Email     string     `json:"email"`
	Status    string     `json:"status"`
	ConsentAt *time.Time `json:"consent_at"`
}

// update is one row's settled state.
type update struct {
	ID    int64  `json:"i"`
	State string `json:"st"`
	Why   string `json:"r"`
	Msg   string `json:"p"`
	Tries int    `json:"a"`
	Next  string `json:"n"`
}

// issueCtx is an issue ready to send: its settings-independent body.
type issueCtx struct {
	is   issue
	body issueBody
}

func ids(rows []queueRow) []int64 {
	out := make([]int64, len(rows))
	for i, r := range rows {
		out[i] = r.ID
	}
	return out
}

func idsJSON(v []int64) string {
	if v == nil {
		v = []int64{}
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// sendTick is one run of the send cron: expire leases, fan out started issues,
// send what is due within the budget, close finished issues. It never returns
// an error: a failed step is logged by name and host code and the next tick
// goes on.
func sendTick(b *budget) {
	s, err := loadNL()
	if err != nil {
		logWarn("send: settings " + hostCode(err))
		return
	}
	key, err := nlKey()
	if err != nil {
		logWarn("send: key " + hostCode(err))
		return
	}
	p, perr := providerFn(s)
	if perr != nil {
		logWarn("send: provider " + perr.Error())
	}
	lk, canLook := p.(looker)
	t := now()
	if n, err := dbExecN(sqlExpireLeases, timeArg(t)); err != nil {
		logWarn("send: leases " + hostCode(err))
	} else if n > 0 {
		tail := " are not sent again"
		if canLook {
			tail = " are checked with the provider"
		}
		logWarn("send: " + strconv.FormatInt(n, 10) + " messages have an unknown outcome and" + tail)
	}

	var active []issue
	if err := dbJSON(sqlActiveIssues, &active); err != nil {
		logWarn("send: issues " + hostCode(err))
		return
	}
	var planned []issue
	if err := dbJSON(sqlPlannedIssues, &planned); err != nil {
		logWarn("send: planned issues " + hostCode(err))
	}
	for _, is := range planned {
		promotePlanned(is)
	}
	var ready []issueCtx
	for _, is := range active {
		if c, ok := readyIssue(is, s); ok {
			ready = append(ready, c)
		}
	}
	for _, c := range ready {
		if c.is.State == "started" {
			fanOut(c, key, b)
		}
	}

	if canLook {
		recoverUnknown(lk, sliceBudget(b, recoverSlice))
	}
	if perr == nil && len(ready) > 0 {
		var elig []int64
		bodies := map[int64]issueBody{}
		subjects := map[int64]string{}
		for _, c := range ready {
			elig = append(elig, c.is.ID)
			bodies[c.is.ID] = c.body
			subjects[c.is.ID] = c.is.Subject
		}
		blocked, sent := drain(p, s, key, elig, bodies, subjects, b)
		setBlock(ready, blocked, sent)
	}
	switch {
	case canLook:
		recoverUnknown(lk, b)
		armChecks()
	case perr == nil:
		giveUpChecks()
	}
	if err := dbExec(sqlCloseIssues, timeArg(now())); err != nil {
		logWarn("send: close " + hostCode(err))
	}
	if c, ok := p.(cleaner); ok && perr == nil {
		c.cleanup(b)
	}
}

// sliceBudget is the part of b that ends within d.
func sliceBudget(b *budget, d time.Duration) *budget {
	return &budget{end: minTime(b.end, now().Add(d)), siteUsed: b.siteUsed}
}

func minTime(a, c time.Time) time.Time {
	if c.Before(a) {
		return c
	}
	return a
}

// promotePlanned starts a "send when published" issue whose post is published,
// for the case the publish event was dropped. It uses the hook's conditional
// UPDATE, so an issue starts once however the two meet.
func promotePlanned(is issue) {
	var e nlEntity
	if err := callHost(sdk.FnEntitiesGet, map[string]string{"id": is.EntityID}, &e); err != nil {
		return
	}
	if e.Status != "published" {
		return
	}
	if err := handleEntityPublished(sdk.EntityEvent{ID: is.EntityID, Status: e.Status}); err != nil {
		logWarn("send: promote " + hostCode(err))
	}
}

// accessChangedReason is shown while the post's access level is not the one
// the issue started with.
const accessChangedReason = "Sending is paused: the post's access level changed after sending started. Set it back to continue."

// accessKey names an access level and its tiers, in a form that compares.
func accessKey(level string, tiers []string) string {
	t := slices.Clone(tiers)
	slices.Sort(t)
	return level + "|" + strings.Join(t, ",")
}

// freezeIssue records the click targets and the access level of an issue the
// first time it is read. The level goes last: a failed step is redone.
func freezeIssue(id int64, level string, links []string) bool {
	if len(links) > 0 {
		ls := make([]map[string]any, len(links))
		for i, p := range links {
			ls[i] = map[string]any{"i": i, "p": p}
		}
		b, _ := json.Marshal(ls)
		if err := dbExec(sqlLinksInsert, id, string(b)); err != nil {
			logWarn("send: links " + hostCode(err))
			return false
		}
	}
	lv, _ := json.Marshal(level)
	if err := dbExec(sqlFreezeAccess, id, string(lv)); err != nil {
		logWarn("send: freeze " + hostCode(err))
		return false
	}
	return true
}

// pausedReason is shown while a started issue cannot read its post.
const pausedReason = "Sending is paused: the post is not published, is too large, or its body cannot be read. It goes on when the post can be sent again."

// readyIssue builds the issue's body and checks it may still send. An issue
// that has started finishes (D16): when its post is gone, unpublished, too
// large or withheld it is paused with a reason, never cancelled, so the post
// cannot be planned again and sent twice to the readers who got it. One that is
// blocked or hit a host error waits for the next tick.
func readyIssue(is issue, s nlSettings) (issueCtx, bool) {
	body, err := buildIssueBody(is.EntityID, s)
	switch {
	case err == nil:
	case errors.Is(err, errWithheld), errors.Is(err, errNotSendable), errors.Is(err, errTooLarge):
		logWarn("send: issue " + strconv.FormatInt(is.ID, 10) + " paused: " + err.Error())
		if is.Blocked != pausedReason {
			if err := dbExec(sqlSetBlock, idsJSON([]int64{is.ID}), pausedReason); err != nil {
				logWarn("send: pause " + hostCode(err))
			}
		}
		return issueCtx{}, false
	default:
		logWarn("send: issue " + strconv.FormatInt(is.ID, 10) + " waits: " + errCode(err))
		return issueCtx{}, false
	}
	if msg := s.blockReason(body.PostURL); msg != "" {
		logWarn("send: issue " + strconv.FormatInt(is.ID, 10) + " blocked: " + msg)
		return issueCtx{}, false
	}
	// What the first tick saw is frozen: the access level and the click map.
	// A later edit of the post cannot send its body to readers the level did
	// not give it to, nor point a link at another page.
	level := accessKey(body.Level, body.Tiers)
	if len(is.Access) == 0 || string(is.Access) == "null" {
		if !freezeIssue(is.ID, level, body.Links) {
			return issueCtx{}, false
		}
	} else {
		var frozen string
		_ = json.Unmarshal(is.Access, &frozen)
		if frozen != level {
			logWarn("send: issue " + strconv.FormatInt(is.ID, 10) + " paused: access level changed")
			if is.Blocked != accessChangedReason {
				if err := dbExec(sqlSetBlock, idsJSON([]int64{is.ID}), accessChangedReason); err != nil {
					logWarn("send: pause " + hostCode(err))
				}
			}
			return issueCtx{}, false
		}
	}
	if len(body.Links) > 0 {
		var stored []struct {
			Idx  int    `json:"i"`
			Path string `json:"p"`
		}
		if err := dbJSON(sqlLinksSelect, &stored, is.ID); err != nil {
			logWarn("send: links " + hostCode(err))
			return issueCtx{}, false
		}
		// Click index of each link of the body as it is now; -1 is a link the
		// first tick did not see, written plain.
		body.ClickIdx = make([]int, len(body.Links))
		for i, p := range body.Links {
			body.ClickIdx[i] = -1
			for _, x := range stored {
				if x.Path == p {
					body.ClickIdx[i] = x.Idx
					break
				}
			}
		}
	}
	return issueCtx{is: is, body: body}, true
}

func errCode(err error) string {
	if errors.Is(err, errNoOrigin) {
		return "no origin"
	}
	return hostCode(err)
}

// fanOut writes the sends of a started issue, a few pages a tick, and moves it
// to sending when the audience is done.
func fanOut(c issueCtx, key []byte, b *budget) {
	is := c.is
	for range maxFanoutPages {
		if !b.ok() {
			return
		}
		done, err := fanoutPage(&is, key, postAccess{Level: c.body.Level, Tiers: c.body.Tiers})
		if err != nil {
			logWarn("send: fan-out " + errCode(err))
			return
		}
		if done {
			if err := dbExec(sqlStartSending, is.ID); err != nil {
				logWarn("send: start " + hostCode(err))
			}
			return
		}
	}
}

// setBlock records why the tick stopped on a provider answer about the account
// (blocked), or clears the reason of issues that sent again (sent > 0), so the
// Emails tab shows it while it holds and not after.
func setBlock(ready []issueCtx, blocked string, sent int) {
	var set []int64
	for _, c := range ready {
		if (blocked != "" && c.is.Blocked != blocked) || (blocked == "" && sent > 0 && c.is.Blocked != "") {
			set = append(set, c.is.ID)
		}
	}
	if len(set) == 0 {
		return
	}
	if err := dbExec(sqlSetBlock, idsJSON(set), blocked); err != nil {
		logWarn("send: block " + hostCode(err))
	}
}

// drain claims and sends rows, at most maxCallsPerTick claim rounds, until the
// budget is spent, a round makes no progress or the provider refuses the
// account. It returns the block reason (or "") and how many rows were sent.
func drain(p provider, s nlSettings, key []byte, elig []int64, bodies map[int64]issueBody, subjects map[int64]string, b *budget) (blocked string, sent int) {
	for range maxCallsPerTick {
		if !b.ok() {
			return
		}
		var rows []queueRow
		err := dbJSON(sqlClaim, &rows, timeArg(now()), timeArg(now().Add(leaseTime)), p.maxClaim(), idsJSON(elig))
		if err != nil {
			logWarn("send: claim " + hostCode(err))
			return
		}
		if len(rows) == 0 {
			return
		}
		progress, n, why := processClaim(p, s, key, rows, bodies, subjects, b)
		sent += n
		if why != "" {
			return why, sent
		}
		if progress == 0 {
			return
		}
	}
	return
}

// processClaim re-checks the suppression list (second check, D9), sends what
// is left in the provider's batches and settles every row. It returns how many
// rows reached a final or retry state, how many were sent, and the block
// reason when the provider refused the account (the claim then stops).
func processClaim(p provider, s nlSettings, key []byte, rows []queueRow, bodies map[int64]issueBody, subjects map[int64]string, b *budget) (progress, sent int, blocked string) {
	hashes := make([]string, len(rows))
	for i, r := range rows {
		hashes[i] = suppressHash(key, r.Email)
	}
	hb, _ := json.Marshal(hashes)
	var supp []suppRow
	if err := dbJSON(sqlSuppressionsFor, &supp, string(hb)); err != nil {
		// Never send without the list.
		logWarn("send: suppressions " + hostCode(err))
		release(rows)
		return 0, 0, ""
	}
	byHash := make(map[string]suppRow, len(supp))
	for _, x := range supp {
		byHash[x.Hash] = x
	}

	var skip []update
	var cands []queueRow
	byID := map[int64]queueRow{}
	for i, r := range rows {
		byID[r.ID] = r
		if x, ok := byHash[hashes[i]]; ok && !ignoredSuppression(x, r.ConsentAt) {
			skip = append(skip, update{ID: r.ID, State: "suppressed", Why: x.Reason})
			continue
		}
		if r.Status != "active" {
			skip = append(skip, update{ID: r.ID, State: "cancelled", Why: "member_" + r.Status})
			continue
		}
		cands = append(cands, r)
	}
	progress = settle("queued", skip)

	// Rows are rendered a window at a time and the window is sent and settled
	// before the next one is rendered, so the live set stays within the
	// guest's memory however large the post or the claim is.
	handled := map[int64]bool{}
	sp, canShare := p.(sharer)
	type shareKey struct {
		issue   int64
		variant string
	}
	type shareVal struct {
		sb    sharedBody
		alias string
		ok    bool
	}
	shares := map[shareKey]shareVal{}
	sharedFor := func(r queueRow) shareVal {
		k := shareKey{r.IssueID, r.Variant}
		if v, seen := shares[k]; seen {
			return v
		}
		var v shareVal
		if canShare {
			if sb, ok := bodies[r.IssueID].shared(subjects[r.IssueID], r.Variant, s.trackOpens(), s); ok {
				if alias, ok := sp.share(r.IssueID, r.Variant, sb, b); ok {
					v = shareVal{sb, alias, true}
				}
			}
		}
		shares[k] = v
		return v
	}
	aliasOf := map[int64]shareKey{} // send id -> the template it was sent with
	for next := 0; next < len(cands) && b.ok(); {
		var msgs []outMsg
		for size, sharedSize := 0, 0; next < len(cands) && (len(msgs) == 0 || (size < renderWindow && sharedSize < sharedWindow)); next++ {
			r := cands[next]
			if v := sharedFor(r); v.ok {
				model := sharedModel(key, r.Code, s.trackOpens(), v.sb)
				unsub := bodies[r.IssueID].Origin + "/p/members/unsubscribe?t=" + r.Code + "." + model["u"]
				msgs = append(msgs, outMsg{
					SendID: r.ID, Code: r.Code, To: r.Email, Variant: r.Variant, Subject: subjects[r.IssueID],
					Shared: v.alias, Model: model, Headers: listUnsubHeaders(unsub),
				})
				aliasOf[r.ID] = shareKey{r.IssueID, r.Variant}
				sharedSize += modelBytes(model) + 512
				continue
			}
			pers := newPersonal(key, bodies[r.IssueID].Origin, r.Code, s.trackOpens())
			h, t := bodies[r.IssueID].render(r.Variant, pers, s)
			size += len(h) + len(t)
			msgs = append(msgs, outMsg{
				SendID: r.ID, Code: r.Code, To: r.Email, Variant: r.Variant, Subject: subjects[r.IssueID],
				HTML: h, Text: t, Headers: listUnsubHeaders(pers.UnsubURL),
			})
		}
		stop := false
		for _, batch := range p.chunk(msgs) {
			if !b.ok() {
				stop = true
				break
			}
			marked, err := markSending(batch)
			if err != nil {
				logWarn("send: mark " + hostCode(err))
				stop = true
				break
			}
			if len(marked) == 0 {
				continue
			}
			results := p.send(marked, b)
			var ups []update
			for _, res := range results {
				r, ok := byID[res.SendID]
				if !ok {
					continue
				}
				handled[res.SendID] = true
				if res.Reason == "postmark_template" {
					// Postmark failed a send with the template (gone, or a model it
					// refuses): this issue goes plain from now on, so the rows do
					// not burn attempts on a template that keeps failing.
					if k, ok := aliasOf[res.SendID]; ok && shares[k].ok {
						sp.refuse(k.issue, shares[k].alias)
						shares[k] = shareVal{}
					}
				}
				switch res.Outcome {
				case outBlocked:
					blocked = res.Reason
				case outSent:
					sent++
				}
				ups = append(ups, resultUpdate(res, r))
				if res.Suppress != "" {
					if err := dbExec(sqlBounceSuppress, suppressHash(key, r.Email), res.Suppress); err != nil {
						logWarn("send: suppress " + hostCode(err))
					}
				}
			}
			progress += settle("sending", ups)
			// Marked but not attempted: the call never started, so the row goes
			// back to the queue.
			var back []update
			for _, m := range marked {
				if !handled[m.SendID] {
					back = append(back, update{ID: m.SendID, State: "queued", Why: "not_attempted"})
					handled[m.SendID] = true
				}
			}
			settle("sending", back)
			if blocked != "" {
				stop = true
				break
			}
		}
		if stop {
			break
		}
	}
	// Claimed, not marked: release the lease.
	var rest []queueRow
	for _, r := range cands {
		if !handled[r.ID] {
			rest = append(rest, r)
		}
	}
	release(rest)
	return progress, sent, blocked
}

// modelBytes is the size of a reader's template model on the wire.
func modelBytes(m map[string]string) int {
	n := 2
	for k, v := range m {
		n += len(k) + len(v) + 6
	}
	return n
}

// markSending moves the batch's rows to sending in one UPDATE and returns the
// messages whose row it moved: a row cancelled meanwhile (an unsubscribe) or
// of an issue stopped meanwhile is not sent.
func markSending(batch []outMsg) ([]outMsg, error) {
	want := make([]int64, len(batch))
	for i, m := range batch {
		want[i] = m.SendID
	}
	var got []int64
	if err := dbJSON(sqlMarkSending, &got, idsJSON(want), timeArg(now().Add(leaseTime))); err != nil {
		return nil, err
	}
	var out []outMsg
	for _, m := range batch {
		if slices.Contains(got, m.SendID) {
			out = append(out, m)
		}
	}
	return out, nil
}

// resultUpdate maps a provider result to the row's next state.
func resultUpdate(res sendResult, r queueRow) update {
	u := update{ID: res.SendID, Why: res.Reason, Msg: res.MessageID, Tries: 1}
	switch res.Outcome {
	case outSent:
		u.State = "sent"
	case outUnknown:
		u.State = "unknown"
	case outBlocked:
		// The account, not the message: back to the queue at no attempt cost.
		u.State, u.Why, u.Tries = "queued", "blocked", 0
	case outRetry:
		tries := r.Attempts + 1
		switch {
		case res.Reason == budgetCode || res.Reason == "rate_limited" || res.Reason == "unavailable":
			// Definitely not sent and not the message's fault: try again at once.
			u.State, u.Tries = "queued", 0
		case tries >= maxAttempts:
			u.State, u.Why = "failed", "gave_up_"+res.Reason
		default:
			u.State = "queued"
			u.Next = timeArg(now().Add(retryDelays[min(tries-1, len(retryDelays)-1)]))
		}
	default:
		u.State = "failed"
	}
	return u
}

// settle writes the updates of rows that are in state from and returns how
// many there were.
func settle(from string, ups []update) int {
	if len(ups) == 0 {
		return 0
	}
	b, _ := json.Marshal(ups)
	if err := dbExec(sqlSettle, string(b), from, timeArg(now())); err != nil {
		logWarn("send: settle " + hostCode(err))
		return 0
	}
	return len(ups)
}

// release returns claimed rows to the queue at once.
func release(rows []queueRow) {
	if len(rows) == 0 {
		return
	}
	if err := dbExec(sqlRelease, idsJSON(ids(rows))); err != nil {
		logWarn("send: release " + hostCode(err))
	}
}
