package main

import (
	"net/http"

	"hatamoto.dev/sdk"
)

func init() {
	publicRoute("POST /waitlist/join", serveWaitlistJoin)
	publicRoute("POST /waitlist/leave", serveWaitlistLeave)
}

// joinSQL puts the customer on the waitlist of a full session, or says why
// not. Only a customer who could pay with a membership or a credit may join
// (the desk does not count), or one the class is included for. It applies the
// class's booking rule like bookSQL, stores whether the customer joined with an
// included tier (a promotion has no visitor to ask), and bumps the session's
// claim_seq like bookSQL. $1 session, $2 customer, $3 class category, $4 terms
// version, $5 waitlist max, $6 cutoff minutes, $7 time zone, $8 the visitor's
// level, $9 the visitor's tiers (a JSON array).
var joinSQL = `WITH s AS (SELECT s.id, s.starts_at, s.status, s.claim_seq, ` + spacesLeftExpr + ` AS spaces_left FROM cb_sessions s WHERE s.id = $1::bigint),
 ` + ruleCTE("$1::bigint") + `,
 inc AS (SELECT ` + ruleIncluded(tiersArray("$9")) + ` IS TRUE AS included),
 mem AS (` + usableMembershipSQL("1") + `),
 lot AS (` + usableLotSQL("1") + `),
 why AS (SELECT CASE
    WHEN NOT EXISTS (SELECT 1 FROM s) OR (SELECT status FROM s) <> 'scheduled' OR (SELECT starts_at FROM s) <= now()
      OR ($6::int > 0 AND (SELECT starts_at FROM s) - make_interval(mins => $6::int) <= now()) OR ` + ruleNone + ` THEN 'closed'
    WHEN EXISTS (SELECT 1 FROM cb_bookings a WHERE a.session_id = $1::bigint AND a.customer_id = $2::bigint AND a.status IN ('held', 'booked')) THEN 'already'
    WHEN EXISTS (SELECT 1 FROM cb_waitlist l WHERE l.session_id = $1::bigint AND l.customer_id = $2::bigint) THEN 'listed'
    WHEN ` + ruleMembersOnly("$8::text", tiersArray("$9")) + ` THEN 'members_only'
    WHEN NOT EXISTS (SELECT 1 FROM cb_terms_acceptances t WHERE t.customer_id = $2::bigint AND t.version = $4::int) THEN 'terms'
    WHEN (SELECT spaces_left FROM s) > 0 THEN 'not_full'
    WHEN (SELECT count(*) FROM cb_waitlist n WHERE n.session_id = $1::bigint) >= $5::int THEN 'list_full'
    WHEN NOT (SELECT included FROM inc) AND NOT EXISTS (SELECT 1 FROM mem) AND NOT EXISTS (SELECT 1 FROM lot) THEN 'no_payment'
    ELSE 'ok' END AS reason),
 ls AS (UPDATE cb_sessions x SET claim_seq = x.claim_seq + 1 FROM s WHERE x.id = s.id AND x.claim_seq = s.claim_seq AND (SELECT reason FROM why) = 'ok' RETURNING x.id),
 w AS (INSERT INTO cb_waitlist (session_id, customer_id, included) SELECT $1::bigint, $2::bigint, (SELECT included FROM inc) FROM ls ON CONFLICT ON CONSTRAINT cb_waitlist_entry_key DO NOTHING RETURNING id),
 q AS (INSERT INTO cb_mail_queue (kind, ref_id) SELECT 'waitlist_joined', id FROM w ON CONFLICT ON CONSTRAINT cb_mail_queue_kind_ref_key DO NOTHING RETURNING id)
SELECT jsonb_build_object('reason', CASE WHEN EXISTS (SELECT 1 FROM w) THEN 'joined' WHEN (SELECT reason FROM why) = 'ok' THEN 'retry' ELSE (SELECT reason FROM why) END)`

// leaveSQL takes the customer off the waitlist of a session. $1 session, $2
// customer.
const leaveSQL = `WITH d AS (DELETE FROM cb_waitlist WHERE session_id = $1::bigint AND customer_id = $2::bigint RETURNING id) SELECT to_jsonb(EXISTS (SELECT 1 FROM d))`

// dropWaiterSQL removes one waitlist entry by id. $1 id.
const dropWaiterSQL = `DELETE FROM cb_waitlist WHERE id = $1::bigint`

// waitersSQL is the first entries of a session's waitlist, in order, and the
// class of the session. $1 session.
const waitersSQL = `SELECT jsonb_build_object('class_id', (SELECT class_id FROM cb_sessions WHERE id = $1::bigint),
 'waiters', COALESCE((SELECT jsonb_agg(jsonb_build_object('id', w.id, 'customer_id', w.customer_id, 'included', w.included) ORDER BY w.created_at, w.id)
   FROM (SELECT id, customer_id, included, created_at FROM cb_waitlist WHERE session_id = $1::bigint ORDER BY created_at, id LIMIT 100) w), '[]'::jsonb))`

// joinWaitlist runs joinSQL until it does not lose a race, at most bookTries
// times. level and tiers are the visitor's, read by the server. The reason is
// one of joined, closed, already, listed, members_only, terms, not_full,
// list_full, no_payment, or busy.
func joinWaitlist(sessionID, customerID int64, s settings, level string, tiers []string) (string, error) {
	level, tiers = visitorArgs(level, tiers)
	var classID *string
	if err := dbJSON(sessionClassSQL, &classID, sessionID); err != nil {
		return "", err
	}
	category := ""
	if classID != nil {
		category = classCategory(*classID)
	}
	for range bookTries {
		var res struct {
			Reason string `json:"reason"`
		}
		if err := dbJSON(joinSQL, &res, sessionID, customerID, category, s.TermsVersion, s.WaitlistMax, s.WaitlistCutoffMinutes, s.Loc.String(), level, tiers); err != nil {
			return "", err
		}
		if res.Reason != "retry" {
			return res.Reason, nil
		}
	}
	return "busy", nil
}

// promoteSession books waiters of a session into the places that are free, in
// the order they joined, at most limit of them, and returns how many it booked.
// It uses bookSQL (membership, credit or the included snapshot of the entry,
// never the desk), which also removes the entry and queues the mail. A waiter who cannot pay or has not accepted
// the current terms is skipped and stays listed; a full or closed session, or
// an error, ends the run.
func promoteSession(sessionID int64, s settings, limit int) int {
	return promoteWaiters(sessionID, s, limit, func() bool { return false })
}

// promoteWaiters is promoteSession that also stops, between two waiters, when
// over reports the caller's time budget is used.
func promoteWaiters(sessionID int64, s settings, limit int, over func() bool) int {
	var list struct {
		ClassID *string `json:"class_id"`
		Waiters []struct {
			ID         int64 `json:"id"`
			CustomerID int64 `json:"customer_id"`
			Included   bool  `json:"included"`
		} `json:"waiters"`
	}
	if err := dbJSON(waitersSQL, &list, sessionID); err != nil {
		logStep("waiters", err)
		return 0
	}
	if len(list.Waiters) == 0 || list.ClassID == nil {
		return 0
	}
	category := classCategory(*list.ClassID)
	opens := opensBefore(s, now())
	booked := 0
	for _, w := range list.Waiters {
		if booked >= limit || over() {
			break
		}
		res, err := bookSeat(bookArgs{
			Session: sessionID, Customer: w.CustomerID, Category: category, AllowDesk: false,
			TermsVersion: s.TermsVersion, OpensBefore: opens, TZ: s.Loc.String(),
			WaitlistID: w.ID, CutoffMinutes: s.WaitlistCutoffMinutes, Included: w.Included,
		})
		if err != nil {
			logStep("promote", err)
			return booked
		}
		switch res.Reason {
		case "booked":
			booked++
		case "already":
			if err := dbExec(dropWaiterSQL, w.ID); err != nil {
				logStep("promote drop", err)
				return booked
			}
		case "no_payment", "terms", "changed":
			// stays listed
		default: // full, closed, busy
			return booked
		}
	}
	return booked
}

// waitlistPost is the common start of the two waitlist posts.
func waitlistPost(r sdk.HTTPRequest) (sess *customerSession, session int64, cookies []sdk.SetCookie, refuse *sdk.HTTPResponse) {
	_, sess, cookies, id, refuse := bookingPost(r, "waitlist")
	if refuse != nil {
		return nil, 0, nil, refuse
	}
	return sess, id, cookies, nil
}

// joinStep is the screen each answer of joinWaitlist sends the customer to;
// the page explains why a join did not happen.
var joinStep = map[string]string{"terms": "terms", "already": "booked"}

// serveWaitlistJoin answers POST /waitlist/join.
func serveWaitlistJoin(r sdk.HTTPRequest) sdk.HTTPResponse {
	sess, id, cookies, refuse := waitlistPost(r)
	if refuse != nil {
		return *refuse
	}
	st, err := loadSettings()
	if err != nil {
		logStep("waitlist settings", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	reason, err := joinWaitlist(id, sess.CustomerID, st, sess.Level, sess.Tiers)
	if err != nil {
		logStep("waitlist join", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	step, ok := joinStep[reason]
	if !ok {
		step = "waitlist"
	}
	return seeBook(id, step, cookies)
}

// serveWaitlistLeave answers POST /waitlist/leave.
func serveWaitlistLeave(r sdk.HTTPRequest) sdk.HTTPResponse {
	sess, id, cookies, refuse := waitlistPost(r)
	if refuse != nil {
		return *refuse
	}
	if err := dbJSON(leaveSQL, new(bool), id, sess.CustomerID); err != nil {
		logStep("waitlist leave", err)
		return plain(http.StatusServiceUnavailable, "try again later")
	}
	return seeBook(id, "waitlist", cookies)
}
