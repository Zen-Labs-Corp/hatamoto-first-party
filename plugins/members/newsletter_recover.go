package main

import (
	"encoding/json"
	"strconv"
	"time"
)

// Recovery of unknown sends. A row left unknown (lease expired, timeout,
// unreadable answer) is armed, then looked up at the provider: found means it
// was sent; missing twice, ten minutes apart, means it goes back to the queue.
// An inconclusive look-up never re-queues.
const (
	checkDelay    = 5 * time.Minute  // first look after arming (arming is at least leaseTime after the call)
	recheckDelay  = 10 * time.Minute // second look after a miss (search indexing lag)
	checkErrDelay = 2 * time.Minute  // retry after an inconclusive look-up
	maxChecks     = 6                // look-ups before a row is given up as unchecked
	maxChecksTick = 25               // look-ups in one pass
	// maxCheckAge bounds arming by the row's age: Postmark keeps messages for a
	// limited time, so an older send cannot be proven missing. Such rows stay
	// unknown, as they were before look-ups existed, and are never re-queued.
	maxCheckAge = 30 * 24 * time.Hour
	// recoverSlice is how much of the tick the look-ups before the drain may
	// take: they start only within it, so the drain keeps most of the budget.
	recoverSlice = minCall + time.Second
)

const (
	// sqlArmChecks makes unknown rows of sending Postmark issues wait for a look-up.
	sqlArmChecks = `UPDATE sends s SET check_after = $1::timestamptz WHERE s.state = 'unknown' AND s.check_after IS NULL ` +
		`AND s.created_at > $2::timestamptz AND s.reason <> 'unchecked' AND EXISTS (SELECT 1 FROM issues i WHERE i.id = s.issue_id AND i.state = 'sending' AND i.provider = 'postmark')`
	sqlDueChecks = `SELECT coalesce(jsonb_agg(jsonb_build_object('id', s.id, 'code', s.code, 'email', m.email, ` +
		`'attempts', s.attempts, 'checks', s.checks, 'reason', s.reason) ORDER BY s.check_after, s.id), '[]'::jsonb) ` +
		`FROM (SELECT * FROM sends t WHERE t.state = 'unknown' AND t.check_after <= $1::timestamptz ` +
		`AND EXISTS (SELECT 1 FROM issues i WHERE i.id = t.issue_id AND i.state = 'sending') ORDER BY t.check_after, t.id LIMIT $2::int) s ` +
		`JOIN members m ON m.id = s.member_id`
	sqlResolveChecks = `UPDATE sends s SET state = x.st, reason = x.r, ` +
		`provider_message_id = CASE WHEN x.p <> '' THEN x.p ELSE s.provider_message_id END, attempts = s.attempts + x.a, checks = s.checks + x.k, ` +
		`check_after = nullif(x.c, '')::timestamptz, next_attempt_at = CASE WHEN x.st = 'queued' THEN $2::timestamptz ELSE s.next_attempt_at END, ` +
		`sent_at = CASE WHEN x.st = 'sent' THEN $2::timestamptz ELSE s.sent_at END, lease_until = '-infinity'::timestamptz ` +
		`FROM jsonb_to_recordset($1::jsonb) AS x(i bigint, st text, r text, p text, a int, k int, c text) WHERE s.id = x.i AND s.state = 'unknown'`
	sqlGiveUpChecks = `UPDATE sends SET reason = 'unchecked', check_after = NULL WHERE state = 'unknown' AND check_after IS NOT NULL`
)

// dueCheck is an unknown row whose look-up is due.
type dueCheck struct {
	ID       int64  `json:"id"`
	Code     string `json:"code"`
	Email    string `json:"email"`
	Reason   string `json:"reason"`
	Attempts int    `json:"attempts"`
	Checks   int    `json:"checks"`
}

// checkUpdate is one row's state after a look-up.
type checkUpdate struct {
	ID     int64  `json:"i"`
	State  string `json:"st"`
	Why    string `json:"r"`
	Msg    string `json:"p"`
	Tries  int    `json:"a"`
	Checks int    `json:"k"`
	After  string `json:"c"`
}

// decideCheck turns a look-up into the row's next state.
func decideCheck(r dueCheck, res lookupResult, t time.Time) checkUpdate {
	u := checkUpdate{ID: r.ID, State: "unknown", Why: r.Reason, Checks: 1}
	switch {
	case res.Found:
		u.State, u.Why, u.Msg = "sent", "recovered", res.MessageID
	case res.Err != "":
		if r.Checks+1 >= maxChecks {
			u.Why = "unchecked"
		} else {
			u.After = timeArg(t.Add(checkErrDelay))
		}
	case r.Reason != "not_found":
		u.Why = "not_found"
		u.After = timeArg(t.Add(recheckDelay))
	case r.Attempts+1 >= maxAttempts:
		u.State, u.Why, u.Tries = "failed", "gave_up_unknown", 1
	default:
		u.State, u.Why, u.Tries = "queued", "requeued", 1
	}
	return u
}

// armChecks schedules the first look-up of rows that went unknown.
func armChecks() {
	n, err := dbExecN(sqlArmChecks, timeArg(now().Add(checkDelay)), timeArg(now().Add(-maxCheckAge)))
	if err != nil {
		logWarn("send: arm checks " + hostCode(err))
	} else if n > 0 {
		logWarn("send: " + strconv.FormatInt(n, 10) + " unknown messages will be looked up at the provider")
	}
}

// giveUpChecks stops every pending look-up (the provider is no longer one that
// can answer), so the issues can close.
func giveUpChecks() {
	if err := dbExec(sqlGiveUpChecks); err != nil {
		logWarn("send: give up checks " + hostCode(err))
	}
}

// recoverUnknown looks up the rows that are due and writes what it learned in
// one statement. It stops when the budget or the provider's rate limit says so,
// leaving the rest due. It returns how many rows it settled.
func recoverUnknown(l looker, b *budget) int {
	if !b.ok() {
		return 0
	}
	var due []dueCheck
	if err := dbJSON(sqlDueChecks, &due, timeArg(now()), maxChecksTick); err != nil {
		logWarn("send: due checks " + hostCode(err))
		return 0
	}
	var ups []checkUpdate
	for _, r := range due {
		if !b.ok() {
			break
		}
		res := l.lookup(r.Code, r.Email, b)
		if res.Err == budgetCode || res.Err == "rate_limited" {
			break
		}
		if res.Err != "" {
			logWarn("send: look-up " + res.Err)
		}
		ups = append(ups, decideCheck(r, res, now()))
	}
	if len(ups) == 0 {
		return 0
	}
	raw, _ := json.Marshal(ups)
	if err := dbExec(sqlResolveChecks, string(raw), timeArg(now())); err != nil {
		logWarn("send: resolve checks " + hostCode(err))
		return 0
	}
	return len(ups)
}
