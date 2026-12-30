package main

import (
	"html"
	"strconv"
	"strings"
)

// Mails of the customer part. Subjects hold the quote reference only: never a
// name, an address, a token or text the owner or the customer typed.

// greeting is "Hi <first name>," or "Hello,".
func greeting(customerName string) string {
	if first, _, _ := strings.Cut(strings.TrimSpace(customerName), " "); first != "" {
		return "Hi " + oneLine(first) + ","
	}
	return "Hello,"
}

// paragraphs joins plain paragraphs into a text body and an HTML body.
func paragraphs(ps ...string) (text, htmlBody string) {
	var h strings.Builder
	for _, p := range ps {
		h.WriteString("<p>" + html.EscapeString(p) + "</p>")
	}
	return strings.Join(ps, "\n\n") + "\n", h.String()
}

// signOff adds the business name to a closing line when there is one.
func signOff(business string) string {
	if business = oneLine(business); business != "" {
		return "Thank you, " + business
	}
	return "Thank you"
}

// followupMail reminds a customer who has not answered. It carries no link: the
// link in the first mail is the only one, as only the hash of its token is kept.
func followupMail(ref, customerName, sentOn, validUntil, business string) (subject, text, htmlBody string) {
	subject = "Your quote " + ref + " is waiting"
	text, htmlBody = paragraphs(
		greeting(customerName),
		"Your quote "+ref+" was sent on "+longDate(sentOn)+" and is valid until "+longDate(validUntil)+
			". You can open it with the link in that email.",
		"If you have a question or need a change, just reply to us.",
		signOff(business),
	)
	return subject, text, htmlBody
}

// expiredMail tells a customer the quote ran out.
func expiredMail(ref, customerName, validUntil, business string) (subject, text, htmlBody string) {
	subject = "Your quote " + ref + " has expired"
	text, htmlBody = paragraphs(
		greeting(customerName),
		"Your quote "+ref+" was valid until "+longDate(validUntil)+" and has now expired.",
		"If you still want the work done, contact us and we will send a new quote.",
		signOff(business),
	)
	return subject, text, htmlBody
}

// optoutPath is the public opt-out route; the token follows as ?t=.
const optoutPath = "/p/quotes/optout"

// mailLink is an escaped clickable link whose text is its address.
func mailLink(u string) string {
	e := html.EscapeString(u)
	return `<a href="` + e + `">` + e + "</a>"
}

// reviewMail asks a customer of a finished job for a review. Every finished job
// gets the same text: no rating, no filter. The subject holds no personal data.
func reviewMail(customerName, business, reviewLink, optoutURL string) (subject, text, htmlBody string) {
	subject = "How did we do?"
	thanks := "Thanks for choosing us."
	if b := oneLine(business); b != "" {
		thanks = "Thanks for choosing " + b + "."
	}
	intro := thanks + " If you have a minute, a review helps us a lot:"
	optoutLead := "Don't want emails like this? Use this link: "
	text = strings.Join([]string{greeting(customerName), intro, reviewLink, optoutLead + optoutURL, signOff(business)}, "\n\n") + "\n"
	htmlBody = "<p>" + html.EscapeString(greeting(customerName)) + "</p><p>" + html.EscapeString(intro) + "</p>" +
		"<p>" + mailLink(reviewLink) + "</p>" +
		"<p>" + html.EscapeString(optoutLead) + mailLink(optoutURL) + "</p>" +
		"<p>" + html.EscapeString(signOff(business)) + "</p>"
	return subject, text, htmlBody
}

// ownerNote is what an owner mail tells. Kind is accepted, declined, asked, paid or unmatched.
type ownerNote struct {
	Kind, Ref, Customer, Email string
	Version                    int
	// Latest is the newest sent version; set for an unmatched payment only.
	Latest             int
	Total, Deposit     string
	Reason, Text, Name string
	EarlyStart         bool
	// Resource, Day and Until describe the date of the hold notices.
	Resource, Day, Until string
}

// ownerMail composes a notice to the owner. The customer's own words appear in
// the body only, escaped in the HTML part.
func ownerMail(n ownerNote) (subject, text, htmlBody string) {
	switch n.Kind {
	case "hold_ending":
		return ownerHoldEnding(n)
	case "lost_date":
		return ownerLostDatePaid(n)
	case "hold_passed":
		return ownerHoldPassed(n)
	}
	who := oneLine(n.Customer)
	if who == "" {
		who = "A customer"
	}
	if e := oneLine(n.Email); e != "" {
		who += " (" + e + ")"
	}
	var lines []string
	switch n.Kind {
	case "accepted":
		subject = "Quote " + n.Ref + " accepted"
		lines = append(lines, who+" accepted version "+strconv.Itoa(n.Version)+" of quote "+n.Ref+".",
			"Typed name: "+oneLine(n.Name), "Total: "+n.Total, "Deposit: "+n.Deposit)
		if n.EarlyStart {
			lines = append(lines, "They asked to start within the cancellation period.")
		}
	case "declined":
		subject = "Quote " + n.Ref + " declined"
		lines = append(lines, who+" declined quote "+n.Ref+".", oneLine(n.Reason))
	case "asked":
		subject = "Question about quote " + n.Ref
		lines = append(lines, who+" asked about quote "+n.Ref+":", strings.TrimSpace(n.Text))
	case "unmatched":
		subject = "A Stripe payment needs your attention"
		if n.Version > 0 && n.Latest > n.Version {
			v, l := strconv.Itoa(n.Version), strconv.Itoa(n.Latest)
			lines = append(lines, "Stripe reports a paid Checkout session ("+oneLine(n.Text)+") of "+n.Deposit+" for version "+v+" of quote "+n.Ref+
				", but version "+l+" was sent after it, so the job was not accepted at the old price.",
				"Refund this payment in your Stripe dashboard. The customer can accept version "+l+" from their quote link.")
			break
		}
		lines = append(lines, "Stripe reports a paid Checkout session ("+oneLine(n.Text)+") of "+n.Deposit+
			" that does not match the deposit stored for it: the session is unknown, or the amount or currency differs.")
		if n.Ref != "" {
			lines = append(lines, "It belongs to quote "+n.Ref+".")
		}
		lines = append(lines, "Nothing was marked paid. Check the payment in your Stripe dashboard, then refund it or fix the cause and resend the event from Stripe.")
	default:
		subject = "Deposit paid for quote " + n.Ref
		paid := who + " paid the deposit for quote " + n.Ref + "."
		if n.Version > 0 {
			paid = who + " paid the deposit for version " + strconv.Itoa(n.Version) + " of quote " + n.Ref + "."
		}
		lines = append(lines, paid, "Deposit: "+n.Deposit)
	}
	text, htmlBody = paragraphs(lines...)
	return subject, text, htmlBody
}

// notifyOwner mails the owner when notify_email is set. A failure is logged
// with a plain reason and never returned: it must not undo what was recorded.
func notifyOwner(s settings, n ownerNote) {
	if s.NotifyEmail == "" {
		return
	}
	subject, text, htmlBody := ownerMail(n)
	if err := sendQuoteMail(s.NotifyEmail, subject, text, htmlBody); err != nil {
		logf("warn", "quotes: owner mail (%s) not sent: %s", n.Kind, mailErrorText(err))
	}
}
