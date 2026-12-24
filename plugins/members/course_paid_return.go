package main

import (
	"errors"
	"strconv"
	"time"

	"hatamoto.dev/sdk"
)

// The return from Checkout for a course order. The Stripe session was read
// by completeCheckoutReturn with the plugin's key; this settles the order the
// same way the webhook does (whichever comes first wins, the other changes
// nothing) and signs the buyer in when the session proves they are the
// member.

// courseReturn is what the welcome page says about a course purchase: the
// course title, where "Go to the course" leads, and the withdrawal line.
type courseReturn struct{ Title, Start, Note string }

const withdrawDays = 14

// courseCheckoutReturn claims the return once, settles the order and says
// what the welcome page shows. Stripe or database trouble leaves the page with
// the plain note; the webhook still settles the order.
func courseCheckoutReturn(sessionID string, cs courseSession, orderID int64, at time.Time, current *session) returnOutcome {
	var none returnOutcome
	claim := "ret_" + hashHex(sessionID)
	n, err := dbExecN(sqlClaimReturn, claim)
	if err != nil {
		logWarn("return: claim " + hostCode(err))
		return returnOutcome{Note: paidNote}
	}
	if n != 1 { // used before
		return none
	}
	release := func() {
		if err := dbExec(sqlReleaseReturn, claim); err != nil {
			logWarn("return: release " + hostCode(err))
		}
	}
	out, err := applyCourseCompleted(cs, orderID, at)
	if err != nil {
		release() // the buyer may reload, and the webhook still settles the order
		if errors.Is(err, errNotOurs) {
			return none
		}
		logWarn("return: course " + hostCode(err))
		return returnOutcome{Note: paidNote}
	}
	title := oneLine(out.Title)
	switch {
	case out.Held:
		return returnOutcome{Course: &courseReturn{Title: title},
			Note: "Payment received. We sent a link to " + out.Email + ". Open it to add " + title + " to your account."}
	case !out.Granted:
		return none
	}

	// The session proves the buyer when this server started the Checkout for a
	// signed-in member, or made the member from this very Checkout.
	proven := cs.ClientRef == strconv.FormatInt(out.MemberID, 10)
	if !proven {
		if err := dbJSON(sqlCheckoutOwner, &proven, out.MemberID, hashHex(sessionID)); err != nil {
			logWarn("return: owner " + hostCode(err))
			return returnOutcome{Note: paidNote}
		}
	}
	ret := returnOutcome{Course: &courseReturn{Title: title, Start: pathAccount, Note: courseWithdrawNote(out)}}
	if out.EntityID != "" {
		ret.Course.Start = coursePath(out.EntityID)
	}
	switch {
	case current != nil && current.MemberID == out.MemberID:
		ret.Session = current
	case proven:
		raw, csrf, err := createSession(out.MemberID)
		if err != nil {
			logWarn("return: session " + hostCode(err))
			return returnOutcome{Note: paidNote}
		}
		ret.Session = &session{MemberID: out.MemberID, Email: out.Email, Status: "active", CSRF: csrf}
		ret.Cookie = &sdk.SetCookie{Name: sessionCookie, Value: raw, MaxAge: sessionMaxAge, Path: "/"}
	default:
		return returnOutcome{Note: paidNote}
	}
	return ret
}

// courseWithdrawNote is the line under "Go to the course": the choice the
// buyer made, or until when they can withdraw. Empty when the owner switched
// the waiver off.
func courseWithdrawNote(o grantOutcome) string {
	if o.Waiver {
		return "The receipt records that you chose to start now."
	}
	cfg, err := loadSettings()
	if err != nil || !cfg.euWaiver() {
		return ""
	}
	return "If you change your mind, you can withdraw from Your account until " + o.PaidAt.AddDate(0, 0, withdrawDays).UTC().Format(courseDateLayout) + "."
}

// courseWelcome adds a course purchase to the welcome content: the line, the
// way to the course and the withdrawal note for a buyer who is signed in, and
// the plain note otherwise.
func courseWelcome(c map[string]any, ret returnOutcome) map[string]any {
	if ret.Session != nil {
		c["paid_line"] = ret.Course.Title + " is now in your account."
		c["course_start"] = ret.Course.Start
		if ret.Course.Note != "" {
			c["course_note"] = ret.Course.Note
		}
	}
	if ret.Note != "" {
		c["paid_note"] = ret.Note
	}
	return c
}
