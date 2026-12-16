package main

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"hatamoto.dev/sdk"
)

const (
	maxSubject = 200
	pathManage = "/donate/manage"
	dateLayout = "2 January 2006"
)

// giftView is a paid gift as the mail needs it.
type giftView struct {
	ID                                                   int64
	FirstName, LastName, Email, Tribute, Label, Currency string
	AmountMinor                                          int64
	PaidAt                                               time.Time
	// Frequency is monthly, yearly or weekly for an instalment, else empty.
	// ManageURL is the donor's link to manage it, filled by sendReceipt.
	Frequency, ManageURL string
}

// perWord is how a recurring gift reads after its amount; "" for a one-off.
var perWord = map[string]string{"monthly": " a month", "yearly": " a year", "weekly": " a week"}

// outMail is one text message for one recipient.
type outMail struct{ To, Subject, Text string }

// plainText trims s and turns control characters into spaces.
func plainText(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

func (g giftView) donorName() string {
	n := plainText(g.FirstName + " " + g.LastName)
	if n == "" {
		return "Anonymous"
	}
	return n
}

// receiptMail is the receipt for a paid gift, sent to the donor.
func receiptMail(s settings, g giftView) outMail {
	amount := formatAmount(g.AmountMinor, g.Currency)
	name := plainText(g.FirstName)
	if name == "" {
		name = "friend"
	}
	var b strings.Builder
	per := perWord[g.Frequency]
	if per == "" {
		fmt.Fprintf(&b, "Dear %s,\n\nThank you for your gift.\n\n", name)
	} else {
		fmt.Fprintf(&b, "Dear %s,\n\nThank you for giving %s%s to %s. This is your receipt.\n\n", name, amount, per, plainText(g.Label))
	}
	if v := plainText(s.ReceiptSender); v != "" {
		fmt.Fprintf(&b, "Received by: %s\n", v)
	}
	if v := plainText(s.RegisteredNumber); v != "" {
		fmt.Fprintf(&b, "Registered number: %s\n", v)
	}
	fmt.Fprintf(&b, "Amount: %s\nDate: %s\nFor: %s\n", amount, g.PaidAt.UTC().Format(dateLayout), plainText(g.Label))
	if v := plainText(g.Tribute); v != "" {
		fmt.Fprintf(&b, "In memory of: %s\n", v)
	}
	if per != "" {
		fmt.Fprintf(&b, "Frequency: %s\n", g.Frequency)
	}
	fmt.Fprintf(&b, "Gift reference: G-%d\n", g.ID)
	if v := plainText(s.StatementText); v != "" {
		fmt.Fprintf(&b, "\n%s\n", v)
	}
	if per != "" && g.ManageURL != "" {
		fmt.Fprintf(&b, "\nNeed to change your card or stop? Manage your %s gift: %s\n", g.Frequency, g.ManageURL)
	}
	subject := "Receipt for your gift of " + amount
	if per != "" {
		subject = "Receipt for your " + g.Frequency + " gift of " + amount
	}
	return outMail{To: g.Email, Subject: subject, Text: b.String()}
}

// noticeMail tells the owner about one gift. It holds no email address.
func noticeMail(s settings, g giftView) outMail {
	amount := formatAmount(g.AmountMinor, g.Currency)
	label := plainText(g.Label)
	text := fmt.Sprintf("New gift: %s\nFor: %s\nDate: %s\nFrom: %s\n",
		amount, label, g.PaidAt.UTC().Format(dateLayout), g.donorName())
	return outMail{To: s.NotifyEmail, Subject: "New gift: " + amount + " for " + label, Text: text}
}

// digestMail lists the gifts of one day. It is the zero value for no gifts.
func digestMail(s settings, day time.Time, gifts []giftView, totalMinor int64) outMail {
	if len(gifts) == 0 {
		return outMail{}
	}
	date := day.UTC().Format(dateLayout)
	total := formatAmount(totalMinor, s.Currency)
	var b strings.Builder
	for _, g := range gifts {
		fmt.Fprintf(&b, "%s  %s  %s  %s\n", g.PaidAt.UTC().Format("15:04"),
			formatAmount(g.AmountMinor, g.Currency), plainText(g.Label), g.donorName())
	}
	return outMail{
		To:      s.NotifyEmail,
		Subject: fmt.Sprintf("Gifts on %s: %d, total %s", date, len(gifts), total),
		Text:    b.String(),
	}
}

// sendMail sends one message to one recipient. The subject is one line.
func sendMail(m outMail) error {
	return callHost(sdk.FnMailSend, map[string]any{
		"to":      []string{m.To},
		"subject": capRunes(plainText(m.Subject), maxSubject),
		"text":    m.Text,
	}, nil)
}

func sendReceipt(s settings, g giftView) error {
	if g.Email == "" {
		return nil
	}
	if perWord[g.Frequency] != "" && g.ManageURL == "" {
		g.ManageURL = siteOrigin() + pathManage
	}
	return sendMail(receiptMail(s, g))
}

// sendNotice sends the per-gift owner notice when the mode is each.
func sendNotice(s settings, g giftView) error {
	if s.NotifyEmail == "" || s.NotifyMode != "each" {
		return nil
	}
	return sendMail(noticeMail(s, g))
}
