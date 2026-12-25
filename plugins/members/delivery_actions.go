package main

import (
	"net/http"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

// Marking items and mailing the member. A mail goes out only when a guarded
// UPDATE (mailed_at or ready_mailed_at still NULL) changes one row, so a
// repeated click or a second request never mails an item twice.

// Mail kinds: the contract names.
const (
	mailDeliverySent   = "delivery_sent"
	mailReadyToCollect = "ready_to_collect"
)

// deliveryBatch is how many items a bulk op handles per request, so that the
// mails fit the 10 s http_handle limit; the UI repeats while remaining > 0.
const deliveryBatch = 20

// deliveryBudget is the time one bulk request may spend starting items (the
// renewals.go pattern); the 10 s limit leaves room for the item in flight.
const deliveryBudget = 6 * time.Second

const (
	sqlMarkSent      = `UPDATE delivery_items SET state = 'sent', done_at = $3::timestamptz WHERE run = $1::bigint AND member = $2::bigint AND state = 'to_send'`
	sqlMarkCollected = `UPDATE delivery_items SET state = 'collected', done_at = $3::timestamptz WHERE run = $1::bigint AND member = $2::bigint AND state = 'to_collect'`

	sqlClaimSentMail    = `UPDATE delivery_items SET mailed_at = $3::timestamptz WHERE run = $1::bigint AND member = $2::bigint AND state = 'sent' AND mailed_at IS NULL`
	sqlClaimReadyMail   = `UPDATE delivery_items SET ready_mailed_at = $3::timestamptz WHERE run = $1::bigint AND member = $2::bigint AND state = 'to_collect' AND ready_mailed_at IS NULL`
	sqlUnclaimSentMail  = `UPDATE delivery_items SET mailed_at = NULL WHERE run = $1::bigint AND member = $2::bigint`
	sqlUnclaimReadyMail = `UPDATE delivery_items SET ready_mailed_at = NULL WHERE run = $1::bigint AND member = $2::bigint`

	// deliveryItemCols is what an item's mails need. The address is
	// the item's snapshot, never the member's current one.
	deliveryItemCols = `i.member, m.email, i.method, i.state, coalesce(i.address->>'line1', '') AS line1, coalesce(i.address->>'city', '') AS city, ` +
		`r.name AS run_name, t.name AS tier_name, t.pickup_text`
	deliveryItemFrom = ` FROM delivery_items i JOIN members m ON m.id = i.member JOIN delivery_runs r ON r.id = i.run JOIN tiers t ON t.id = r.tier `

	sqlDeliveryItem = `SELECT coalesce(jsonb_agg(to_jsonb(x)), '[]'::jsonb) FROM (SELECT ` + deliveryItemCols + deliveryItemFrom +
		`WHERE i.run = $1::bigint AND i.member = $2::bigint) x`

	// The pending queries answer the total and the first $2 items of a bulk op.
	// An item sent whose mail failed is still pending for the sent mail.
	sqlPendingSent = `WITH p AS (SELECT ` + deliveryItemCols + deliveryItemFrom +
		`WHERE i.run = $1::bigint AND (i.state = 'to_send' OR (i.state = 'sent' AND i.mailed_at IS NULL))) ` + pendingTail
	sqlPendingReady = `WITH p AS (SELECT ` + deliveryItemCols + deliveryItemFrom +
		`WHERE i.run = $1::bigint AND i.state = 'to_collect' AND i.ready_mailed_at IS NULL) ` + pendingTail

	pendingTail = `SELECT jsonb_build_object('total', (SELECT count(*) FROM p), 'rows', coalesce((SELECT jsonb_agg(to_jsonb(x) ORDER BY x.member) ` +
		`FROM (SELECT * FROM p ORDER BY member LIMIT $2::int) x), '[]'::jsonb))`
)

// markItem is an item as the mark ops read it.
type markItem struct {
	Member    int64  `json:"member"`
	Email     string `json:"email"`
	Method    string `json:"method"`
	State     string `json:"state"`
	Line1     string `json:"line1"`
	City      string `json:"city"`
	RunName   string `json:"run_name"`
	TierName  string `json:"tier_name"`
	PickupTxt string `json:"pickup_text"`
}

type pendingItems struct {
	Total int        `json:"total"`
	Rows  []markItem `json:"rows"`
}

func sentMail(it markItem) courseMail {
	line := "Your " + it.TierName + " delivery " + it.RunName + " is on its way"
	if it.Line1 != "" {
		line += " to " + oneLine(it.Line1)
		if it.City != "" {
			line += ", " + oneLine(it.City)
		}
	}
	return courseMail{Kind: mailDeliverySent, Subject: it.RunName + ": on its way", Lines: []string{line + "."}}
}

func readyMail(it markItem) courseMail {
	lines := []string{"Your " + it.TierName + " " + it.RunName + " is ready to collect."}
	if t := strings.TrimSpace(it.PickupTxt); t != "" {
		lines = append(lines, t)
	}
	return courseMail{Kind: mailReadyToCollect, Subject: it.RunName + ": ready to collect", Lines: lines}
}

// claimAndMail mails the item once: the claim UPDATE must change one row. A
// failed send releases the claim so that the next call mails again. It answers
// whether a mail went out.
func claimAndMail(run int64, it markItem, claim, unclaim string, m courseMail, s settings) (bool, error) {
	n, err := dbExecN(claim, run, it.Member, timeArg(now()))
	if err != nil || n != 1 {
		return false, err
	}
	if err := sendCourseMail(it.Email, m, s); err != nil {
		logWarn("delivery: mail " + m.Kind + " " + hostCode(err))
		if uerr := dbExec(unclaim, run, it.Member); uerr != nil {
			logWarn("delivery: unclaim " + m.Kind + " " + hostCode(uerr))
		}
		return false, err
	}
	return true, nil
}

// markSent moves a to_send item to sent and mails it. It answers whether
// anything changed (the state or a mail).
func markSent(run int64, it markItem, s settings) (bool, error) {
	n, err := dbExecN(sqlMarkSent, run, it.Member, timeArg(now()))
	if err != nil {
		return false, err
	}
	mailed, err := claimAndMail(run, it, sqlClaimSentMail, sqlUnclaimSentMail, sentMail(it), s)
	return n == 1 || mailed, err
}

func markReady(run int64, it markItem, s settings) (bool, error) {
	return claimAndMail(run, it, sqlClaimReadyMail, sqlUnclaimReadyMail, readyMail(it), s)
}

// markCollected sends no mail.
func markCollected(run int64, it markItem) (bool, error) {
	n, err := dbExecN(sqlMarkCollected, run, it.Member, timeArg(now()))
	return n == 1, err
}

func notReady() sdk.HTTPResponse { return failReply(http.StatusConflict, "Not ready to send.") }

func doneReply(done, remaining int) sdk.HTTPResponse {
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "done": done, "remaining": remaining})
}

// serveDeliveryMark runs one of the mark ops on an open run.
func serveDeliveryMark(in deliveryOp) sdk.HTTPResponse {
	if in.Run < 1 {
		return badRequest("bad run")
	}
	bulk := in.Op == "sent_all" || in.Op == "ready_all"
	if !bulk && in.Member < 1 {
		return badRequest("bad member")
	}
	run, err := runByID(in.Run)
	if err != nil {
		return deliveryFail("run", err)
	}
	if run.State != runOpen {
		return deliveryFail("run", errRunClosed)
	}
	var s settings
	if in.Op != "collected" {
		if s, err = loadSettings(); err != nil {
			logWarn("delivery: settings " + hostCode(err))
			return unavailable()
		}
	}
	if bulk {
		return serveDeliveryBulk(in, s)
	}
	var found []markItem
	if err := dbJSON(sqlDeliveryItem, &found, in.Run, in.Member); err != nil {
		return deliveryFail("item", err)
	}
	if len(found) == 0 {
		return failReply(http.StatusNotFound, "No such item.")
	}
	it := found[0]
	var changed bool
	switch in.Op {
	case "sent":
		if it.Method != "delivery" || (it.State != itemToSend && it.State != itemSent) {
			return notReady()
		}
		changed, err = markSent(in.Run, it, s)
	case "ready":
		if it.State == itemCollected {
			return doneReply(0, 0)
		}
		if it.State != itemToCollect {
			return notReady()
		}
		changed, err = markReady(in.Run, it, s)
	default: // collected
		if it.State == itemCollected {
			return doneReply(0, 0)
		}
		if it.State != itemToCollect {
			return notReady()
		}
		changed, err = markCollected(in.Run, it)
	}
	if err != nil {
		return markFail(in.Op, err)
	}
	done := 0
	if changed {
		done = 1
	}
	return doneReply(done, 0)
}

func serveDeliveryBulk(in deliveryOp, s settings) sdk.HTTPResponse {
	query, mark := sqlPendingSent, func(it markItem) (bool, error) { return markSent(in.Run, it, s) }
	if in.Op == "ready_all" {
		query, mark = sqlPendingReady, func(it markItem) (bool, error) { return markReady(in.Run, it, s) }
	}
	var p pendingItems
	if err := dbJSON(query, &p, in.Run, deliveryBatch); err != nil {
		return deliveryFail("pending", err)
	}
	done, handled := 0, 0
	deadline := now().Add(deliveryBudget)
	for _, it := range p.Rows {
		// Stop starting items near the 10 s limit: a mail cut off after its claim
		// committed would never be sent. The rest is answered as remaining.
		if !now().Before(deadline) {
			break
		}
		handled++
		changed, err := mark(it)
		if err != nil {
			return markFail(in.Op, err)
		}
		if changed {
			done++
		}
	}
	remaining := p.Total - handled
	return doneReply(done, remaining)
}

// markFail answers a failed mark or mail without the host's text.
func markFail(op string, err error) sdk.HTTPResponse {
	logWarn("delivery: " + op + " " + hostCode(err))
	return failReply(http.StatusServiceUnavailable, "The mail could not be sent. Try again later.")
}
