package main

import "strings"

// Mails of the dates. Like the quote mails, a subject holds the quote
// reference only (or nothing): never a name, a resource, a day or any text
// someone typed. Every interpolated value goes through oneLine; the HTML part
// is escaped by paragraphs. The words stay neutral: "your date", "the booking".

// dateMailSubject adds the reference to a subject when there is one.
func dateMailSubject(base, ref string) string {
	if ref = oneLine(ref); ref != "" {
		return base + " (" + ref + ")"
	}
	return base
}

// dateMailBody builds the text and HTML of a customer mail about a date.
// link is an optional address to open the quote.
func dateMailBody(name, link, business string, ps ...string) (text, htmlBody string) {
	all := append([]string{greeting(name)}, ps...)
	if link = oneLine(link); link != "" {
		all = append(all, "You can open your quote here:")
	}
	all = append(all, signOff(business))
	text, htmlBody = paragraphs(all...)
	if link != "" {
		// The link sits after the sentence that introduces it.
		text = strings.Replace(text, "You can open your quote here:", "You can open your quote here: "+link, 1)
		htmlBody = strings.Replace(htmlBody, "You can open your quote here:</p>", "You can open your quote here: "+mailLink(link)+"</p>", 1)
	}
	return text, htmlBody
}

func heldLine(resourceName, day string) string {
	return oneLine(resourceName) + " on " + longDate(oneLine(day))
}

// holdPlacedMail tells the customer a date is held for them.
func holdPlacedMail(ref, name, resourceName, day, until, business, link string) (subject, text, htmlBody string) {
	subject = dateMailSubject("Your date is held", ref)
	text, htmlBody = dateMailBody(name, link, business,
		"We are holding "+heldLine(resourceName, day)+" for you until the end of "+longDate(oneLine(until))+".",
		"To keep the date, accept your quote and pay the deposit before then. If you need more time, reply to this email.")
	return subject, text, htmlBody
}

// holdReminderMail reminds the customer that the hold is about to end.
func holdReminderMail(ref, name, resourceName, day, until, business, link string) (subject, text, htmlBody string) {
	subject = dateMailSubject("Your held date ends soon", ref)
	text, htmlBody = dateMailBody(name, link, business,
		"Your hold on "+heldLine(resourceName, day)+" ends at the end of "+longDate(oneLine(until))+".",
		"To keep the date, accept your quote and pay the deposit before then. If you need more time, reply to this email and we will see what we can do.")
	return subject, text, htmlBody
}

// holdEndedMail tells the customer the hold is over and the date is free again.
func holdEndedMail(ref, name, resourceName, day, business string) (subject, text, htmlBody string) {
	subject = dateMailSubject("Your date hold has ended", ref)
	text, htmlBody = dateMailBody(name, "", business,
		"We were holding "+heldLine(resourceName, day)+" for you and the hold has now ended, so the date is open to others.",
		"If you still want it, contact us. The date may still be free.")
	return subject, text, htmlBody
}

// queueHoldPassedMail tells the next customer in line that the date is now
// held for them.
func queueHoldPassedMail(ref, name, resourceName, day, until, business, link string) (subject, text, htmlBody string) {
	subject = dateMailSubject("The date you waited for is held for you", ref)
	text, htmlBody = dateMailBody(name, link, business,
		"Good news: "+heldLine(resourceName, day)+" has come free and is now held for you until the end of "+longDate(oneLine(until))+".",
		"To keep the date, accept your quote and pay the deposit before then. If it no longer suits you, reply to this email.")
	return subject, text, htmlBody
}

// ownerWho is the customer as the owner notices name them.
func ownerWho(n ownerNote) string {
	who := oneLine(n.Customer)
	if who == "" {
		who = "A customer"
	}
	if e := oneLine(n.Email); e != "" {
		who += " (" + e + ")"
	}
	return who
}

// ownerHoldEnding tells the owner a hold is about to end (or has ended and
// was kept, with hold_expiry warn). It uses Resource, Day and Until.
func ownerHoldEnding(n ownerNote) (subject, text, htmlBody string) {
	subject = dateMailSubject("A date hold is ending", n.Ref)
	text, htmlBody = paragraphs(
		ownerWho(n)+" has a hold on "+heldLine(n.Resource, n.Day)+" that ends at the end of "+longDate(oneLine(n.Until))+".",
		"Extend it or release it in Quotes, Calendar.",
	)
	return subject, text, htmlBody
}

// ownerLostDatePaid tells the owner a deposit was paid for a date that is no
// longer free. It uses Resource, Day and Deposit.
func ownerLostDatePaid(n ownerNote) (subject, text, htmlBody string) {
	subject = dateMailSubject("A deposit was paid for a date that is no longer free", n.Ref)
	lines := []string{ownerWho(n) + " paid a deposit of " + oneLine(n.Deposit) + " for " + heldLine(n.Resource, n.Day) +
		", but that date is no longer free."}
	if r := oneLine(n.Ref); r != "" {
		lines = append(lines, "It belongs to quote "+r+".")
	}
	lines = append(lines, "The date was not booked. Refund the payment in Quotes, Calendar, or get in touch with the customer.")
	text, htmlBody = paragraphs(lines...)
	return subject, text, htmlBody
}

// ownerHoldPassed tells the owner a freed date was held for the next request
// in the queue. It is a plain notice, not a template of its own.
func ownerHoldPassed(n ownerNote) (subject, text, htmlBody string) {
	subject = dateMailSubject("A date hold passed to the next in line", n.Ref)
	text, htmlBody = paragraphs(
		ownerWho(n) + " was next in line for " + heldLine(n.Resource, n.Day) + ", so the date is now held for them until the end of " + longDate(oneLine(n.Until)) + ".",
	)
	return subject, text, htmlBody
}
