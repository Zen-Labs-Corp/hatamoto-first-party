package main

import (
	"html"
	"strconv"
	"strings"
	"time"
)

// Course mails: the enrolment welcome, the receipt, the withdrawal
// acknowledgement and the refund notice. They carry members' sender footer.

const courseDateLayout = "2 January 2006"

// orderView is a course order as the course mails and the order grant read it.
type orderView struct {
	ID              int64      `json:"id"`
	OfferID         int64      `json:"offer_id"`
	MemberID        int64      `json:"member_id"`
	Email           string     `json:"email"`
	Name            string     `json:"name"`
	Courses         []int64    `json:"courses"`
	Amount          int64      `json:"amount"`
	Currency        string     `json:"currency"`
	Status          string     `json:"status"`
	Newsletter      bool       `json:"newsletter"`
	SessionID       string     `json:"stripe_session_id"`
	PaymentIntentID string     `json:"payment_intent_id"`
	WaiverAt        *time.Time `json:"waiver_at"`
	PaidAt          *time.Time `json:"paid_at"`
	AmountTotal     *int64     `json:"amount_total"`
	Tax             *int64     `json:"tax"`
	Title           string     `json:"title"`
	EntityID        string     `json:"entity_id"`
}

// courseMail is one course mail: text lines, an optional link with its lead
// line. Kind names the mail in logs only. Queue keeps the mail for the retry
// cron when the host quota refuses it; set it only for a mail whose caller
// does not retry on its own, or the member gets it twice.
type courseMail struct {
	Kind, Subject string
	Queue         bool
	Lines         []string
	LinkLead      string
	Link          string
}

// sendCourseMail sends m with the sender footer. It logs the kind and a host
// error code on failure, never the address, the link or a token.
func sendCourseMail(to string, m courseMail, s settings) error {
	var text, page strings.Builder
	for _, l := range m.Lines {
		text.WriteString(l + "\n")
		page.WriteString("<p>" + html.EscapeString(l) + "</p>\n")
	}
	if m.Link != "" {
		if text.Len() > 0 {
			text.WriteString("\n")
		}
		text.WriteString(m.LinkLead + "\n\n" + m.Link + "\n")
		page.WriteString("<p>" + html.EscapeString(m.LinkLead) + "</p>\n")
		page.WriteString(`<p><a href="` + html.EscapeString(m.Link) + `">` + html.EscapeString(m.Link) + "</a></p>\n")
	}
	if name := oneLine(s.SenderName); name != "" {
		text.WriteString("\n" + name + "\n")
		page.WriteString("<p>" + html.EscapeString(name))
		if rt := oneLine(s.ReplyTo); rt != "" {
			page.WriteString("<br>\nReply to: " + html.EscapeString(rt))
		}
		page.WriteString("</p>\n")
	} else if rt := oneLine(s.ReplyTo); rt != "" {
		page.WriteString("<p>Reply to: " + html.EscapeString(rt) + "</p>\n")
	}
	if rt := oneLine(s.ReplyTo); rt != "" {
		if oneLine(s.SenderName) == "" {
			text.WriteString("\n")
		}
		text.WriteString("Reply to: " + rt + "\n")
	}
	if addr := strings.TrimSpace(s.PostalAddress); addr != "" {
		text.WriteString("\n-- \n" + addr + "\n")
		page.WriteString("<p><small>" + strings.ReplaceAll(html.EscapeString(addr), "\n", "<br>\n") + "</small></p>\n")
	}
	err := sendMail(mailOut{Kind: m.Kind, To: to, Subject: m.Subject, Text: text.String(), HTML: page.String(), TTL: courseMailTTL, Queue: m.Queue})
	if err != nil {
		logWarn("courses: mail " + m.Kind + " " + hostCode(err))
	}
	return err
}

func welcomeFreeMail(title, link string) courseMail {
	title = oneLine(title)
	return courseMail{
		Kind:     "course_welcome_free",
		Queue:    true,
		Subject:  "You're enrolled in " + title,
		Lines:    []string{"You're enrolled in " + title + "."},
		LinkLead: "Open the course:",
		Link:     link,
	}
}

// certificateMail tells a student that they finished a course; link is the
// certificate and its check page.
func certificateMail(title, link string) courseMail {
	title = oneLine(title)
	return courseMail{
		Kind:     "course_certificate",
		Queue:    true,
		Subject:  "Your certificate: " + title,
		Lines:    []string{"You finished " + title + "."},
		LinkLead: "Your certificate:",
		Link:     link,
	}
}

// receiptMail is the receipt of a paid order. waiver is true when the buyer
// asked to start at once. A non-zero until is the last day to withdraw when
// the waiver was not ticked. A signinLink (held order) adds the link that
// puts the course on the account.
func receiptMail(o orderView, title string, waiver bool, until time.Time, signinLink string) courseMail {
	title = oneLine(title)
	total := o.Amount
	if o.AmountTotal != nil {
		total = *o.AmountTotal
	}
	m := courseMail{Kind: "course_receipt", Subject: "Receipt: " + title, Queue: true}
	m.Lines = append(m.Lines, "Paid: "+formatAmount(total, o.Currency))
	if o.Tax != nil && *o.Tax > 0 {
		m.Lines = append(m.Lines, "Tax: "+formatAmount(*o.Tax, o.Currency))
	}
	when := time.Time{}
	if o.PaidAt != nil {
		when = *o.PaidAt
	}
	m.Lines = append(m.Lines, "Order "+strconv.FormatInt(o.ID, 10)+", "+when.UTC().Format(courseDateLayout))
	switch {
	case waiver:
		at := when
		if o.WaiverAt != nil {
			at = *o.WaiverAt
		}
		m.Lines = append(m.Lines, "You asked to start at once on "+at.UTC().Format(courseDateLayout)+" and agreed that you lose the 14-day right to withdraw.")
	case !until.IsZero():
		line := "You can withdraw until " + until.UTC().Format(courseDateLayout) + " from your account"
		if base, err := siteBase(); err == nil {
			line += ": " + base + "/account"
		} else {
			line += "."
		}
		m.Lines = append(m.Lines, line)
	}
	if signinLink != "" {
		m.LinkLead = "Open this link to add " + title + " to your account:"
		m.Link = signinLink
	}
	return m
}

func withdrawalAckMail(title string, refunded int64, cur string) courseMail {
	title = oneLine(title)
	return courseMail{
		Kind:    "course_withdrawal_ack",
		Queue:   true,
		Subject: "Your withdrawal: " + title,
		Lines: []string{
			"We received your withdrawal from " + title + ". Your access has ended.",
			"Refund: " + formatAmount(refunded, cur),
			"It can take 5 to 10 days to show on your statement.",
		},
	}
}

func refundMail(title string, refunded int64, cur string, full bool) courseMail {
	title = oneLine(title)
	m := courseMail{
		Kind:    "course_refund",
		Queue:   true,
		Subject: "Refund: " + title,
		Lines: []string{
			"We refunded " + formatAmount(refunded, cur) + " for " + title + ".",
			"It can take 5 to 10 days to show on your statement.",
		},
	}
	if full {
		m.Lines = append(m.Lines, "Your access has ended.")
	}
	return m
}
