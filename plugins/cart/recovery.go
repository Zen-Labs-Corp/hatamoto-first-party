package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// Recovery mail (checkout_reminder, stock_alert_confirm, stock_alert_back) does
// not go through mail_queue: the rows of reminders and stock_alerts hold the
// state (sent_at, confirm_sent_at, token_hash), and recoverMail runs after
// drainMail so order mail always goes first. Every send claims its row first
// and mails second, so a marketing mail is never sent twice.

const (
	// sqlRecoveryCounts counts the recovery mails sent in the hour that starts
	// at $1: all three kinds ("mails") and the confirms among them ("confirms").
	sqlRecoveryCounts = `SELECT jsonb_build_object(
 'confirms', (SELECT count(*) FROM stock_alerts WHERE confirm_sent_at >= $1::timestamptz),
 'mails', (SELECT count(*) FROM reminders WHERE sent_at >= $1::timestamptz)
        + (SELECT count(*) FROM stock_alerts WHERE sent_at >= $1::timestamptz)
        + (SELECT count(*) FROM stock_alerts WHERE confirm_sent_at >= $1::timestamptz))`
)

// recoveryBudget is what the current hour still allows.
type recoveryBudget struct {
	Mails, Confirms int // mails of all three kinds, and confirms among them, left
}

// readRecoveryBudget counts the sends in the current UTC hour from the rows
// themselves, so no counter table is needed.
func readRecoveryBudget() (recoveryBudget, error) {
	var c struct{ Mails, Confirms int }
	hour := now().UTC().Truncate(time.Hour)
	if err := dbJSON(sqlRecoveryCounts, &c, stamp(hour)); err != nil {
		return recoveryBudget{}, err
	}
	b := recoveryBudget{Mails: max(maxRecoveryMailsHour-c.Mails, 0), Confirms: max(maxAlertMailsHour-c.Confirms, 0)}
	b.Confirms = min(b.Confirms, b.Mails)
	return b, nil
}

// recoverMail sends the recovery mail that is due, within the hour's budget and
// the cron's time. It swallows its errors, like the rest of the mail cron.
func recoverMail(over func() bool) {
	b, err := readRecoveryBudget()
	if err != nil {
		logLine("cart recovery budget failed: " + hostCode(err))
		return
	}
	if b.Mails == 0 || over() {
		return
	}
	f, err := readFlow()
	if err != nil {
		logLine("cart recovery settings failed: " + hostCode(err))
		return
	}
	// Reminders first, so the mail the buyer asked for is not starved by alerts.
	if err := queueReminders(f); err != nil {
		logLine("cart reminder queue failed: " + hostCode(err))
	}
	sendReminders(f, &b, over)
	if f.ReviewRequests == "opt_in" {
		if err := queueReviews(f); err != nil {
			logLine("cart review queue failed: " + hostCode(err))
		}
		sendReviews(f, &b, over)
	}
	sendBack(f, &b, over)
	sendConfirms(f, &b, over)
}

// stopsRecovery reports the answers that end a send run: the host is limiting
// or cannot send now, so the claim is undone and the next cron tries again.
func stopsRecovery(err error) bool {
	var he *sdk.HostError
	return errors.As(err, &he) && (he.Code == sdk.ErrRateLimited || he.Code == sdk.ErrUnavailable)
}

// tokenHash is the token_hash of a token: the hex sha-256; the token itself is
// never stored.
func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// unsubscribeHeaders are the List-Unsubscribe headers of the reminder and the
// back in stock mail. The host takes https URLs only, so with any other origin
// (or none) there are no headers and the body link stays.
func unsubscribeHeaders(origin, token string) map[string]string {
	if !strings.HasPrefix(origin, "https://") || token == "" {
		return nil
	}
	return map[string]string{
		sdk.HeaderListUnsubscribe:     "<" + origin + actionPrefix + routeUnsubscribe + "?t=" + token + ">",
		sdk.HeaderListUnsubscribePost: sdk.ListUnsubscribeOneClick,
	}
}
