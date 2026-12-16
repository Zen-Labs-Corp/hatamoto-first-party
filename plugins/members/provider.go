package main

import (
	"fmt"
	"slices"
	"time"

	"hatamoto.dev/sdk"
)

const (
	// cronBudget is the wall time one send tick may use.
	cronBudget = 8 * time.Second
	// minCall is the least time left for which a request is started.
	minCall = 1500 * time.Millisecond
	// callTimeout caps one provider request.
	callTimeout = 6 * time.Second
)

// Send outcomes. unknown is never retried (the provider may have accepted).
const (
	outSent    = "sent"
	outFailed  = "failed"
	outRetry   = "retry"
	outUnknown = "unknown"
	// outBlocked is an answer about the account, not the message (a refused
	// key, an unverified sender): the same for every message, so the tick
	// stops and the row stays queued at no attempt cost.
	outBlocked = "blocked"
)

// Block reasons: fixed sentences for the Emails tab, never provider text.
const (
	accountDenied    = "The email provider refused the account or its credentials. Check the provider settings."
	accountPending   = "The email provider has not approved the account to send yet. Wait for its approval, or contact the provider."
	sesSandbox       = "SES account is in the sandbox: recipients must be verified."
	senderUnverified = "The email provider says the sender address is not verified. Verify it with the provider or change the sender address."
)

// accountBlock reports whether a stored reason is an account problem, which
// blocks the whole tab, and not a pause of one issue.
func accountBlock(reason string) bool {
	return reason == accountDenied || reason == senderUnverified || reason == accountPending || reason == sesSandbox
}

// outMsg is one message for one recipient. Code is the send's opaque code (the
// provider echoes it back as metadata); Variant is the body variant (full or
// teaser) the html and text were rendered for.
type outMsg struct {
	SendID  int64
	Code    string
	To      string
	Variant string
	Subject string
	HTML    string
	Text    string
	Headers [][2]string
	// Shared is the provider template alias when the body is stored at the
	// provider: Model is then the reader's tokens and HTML and Text are empty.
	Shared string
	Model  map[string]string
	// Wire is the provider's encoding of the message, set by chunk when the
	// provider measures marshalled bytes (Postmark), so send does not encode twice.
	Wire []byte
}

// sendResult is what became of one message.
type sendResult struct {
	SendID    int64
	Outcome   string
	MessageID string
	Reason    string // short code, never provider text or an address
	Suppress  string // "" or "bounce": the address must stop receiving
}

type provider interface {
	name() string
	// chunk groups msgs by the provider's batching rule (count, bytes, variant).
	chunk(msgs []outMsg) [][]outMsg
	// send makes one HTTP call (or one mail.send per message) for a batch and
	// returns one result per message it handled. A message left out was not
	// attempted: the queue releases it.
	send(batch []outMsg, b *budget) []sendResult
	// maxClaim is the most rows one tick may claim.
	maxClaim() int
}

// perRecipientClaim is the most rows one tick claims from a provider that
// takes one recipient per call (SES, Mailgun): the budget that is left for
// starting calls, at about 250 ms a call, is (8 s - 1.5 s) / 250 ms = 26.
// Rows claimed and not sent are released, so a larger claim buys nothing.
// Postmark claims 500 rows; they are rendered and sent a window at a time.
const perRecipientClaim = int((cronBudget - minCall) / (250 * time.Millisecond))

// budget is the time left for one tick.
type budget struct {
	end time.Time
	// siteUsed counts the site mails sent this tick outside the queue (the
	// welcome), so the queue's site provider sends only what is left of its share.
	siteUsed int
}

func newBudget() *budget { return &budget{end: now().Add(cronBudget)} }

func (b *budget) left() time.Duration { return b.end.Sub(now()) }

// ok reports whether a request may still be started.
func (b *budget) ok() bool { return b.left() >= minCall }

// pickProvider returns the adapter the settings choose.
func pickProvider(s nlSettings) (provider, error) {
	switch s.provider() {
	case "postmark":
		return postmark{s}, nil
	case "ses":
		if !slices.Contains(sesRegions, s.SESRegion) {
			return nil, fmt.Errorf("ses region not allowed")
		}
		return ses{s}, nil
	case "site":
		return &siteMail{}, nil
	case "mailgun":
		return mailgun{s}, nil
	}
	return nil, fmt.Errorf("unknown provider")
}

// classify maps a failed fetch to an outcome and a short reason; ok is true
// when the call was an HTTP 2xx and the caller must read the body.
func classify(r fetchResp) (outcome, reason string, ok bool) {
	switch r.Code {
	case "":
	case budgetCode:
		return outRetry, "budget", false
	case sdk.ErrRateLimited, sdk.ErrUnavailable:
		return outRetry, r.Code, false
	case sdk.ErrBlocked, sdk.ErrCapabilityDenied, sdk.ErrInvalidArgument:
		return outFailed, r.Code, false
	default:
		// A timeout after the request started, or any other host error: the
		// provider may have accepted it.
		return outUnknown, r.Code, false
	}
	switch {
	case r.Status >= 200 && r.Status < 300:
		return "", "", true
	case r.Status == 401 || r.Status == 403:
		return outBlocked, accountDenied, false
	case r.Status == 429 || r.Status >= 500:
		return outRetry, fmt.Sprintf("http_%d", r.Status), false
	}
	return outFailed, fmt.Sprintf("http_%d", r.Status), false
}

// all returns the same outcome for every message of a batch.
func all(batch []outMsg, outcome, reason string) []sendResult {
	out := make([]sendResult, len(batch))
	for i, m := range batch {
		out[i] = sendResult{SendID: m.SendID, Outcome: outcome, Reason: reason}
	}
	return out
}
