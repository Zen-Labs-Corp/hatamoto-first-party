package main

import "strings"

// Dues mails: the invoice notice and the renewal reminder. They go through
// sendCourseMail, so they carry members' sender footer and log a kind and a
// host error code only.

// stripeInvoicePrefix is the only host a hosted invoice link may point at.
const stripeInvoicePrefix = "https://invoice.stripe.com/"

// sendInvoiceSent mails the member that the membership invoice is issued.
// amount and due are ready-made text ("GBP 480.00", "6 December 2027");
// hostedURL is Stripe's invoice page, used and never stored: anything else
// than a Stripe invoice link is left out of the mail.
func sendInvoiceSent(to, tierName, amount, due, hostedURL string, s settings) error {
	m := courseMail{
		Kind:    "invoice_sent",
		Subject: "Your membership invoice",
		Lines: []string{
			"Your invoice for " + oneLine(tierName) + " membership is ready.",
			"Amount: " + amount,
			"Pay by card or bank transfer by " + due + ".",
		},
	}
	if strings.HasPrefix(hostedURL, stripeInvoicePrefix) && !strings.ContainsAny(hostedURL, " \r\n\t\"<>") {
		m.LinkLead = "Open your invoice:"
		m.Link = hostedURL
	}
	return sendCourseMail(to, m, s)
}

// sendRenewalReminder mails the member that the plan renews on periodEnd.
// days is the lead time the owner set; byInvoice says how the plan is paid.
func sendRenewalReminder(to, tierName, periodEnd string, byInvoice bool, days int, s settings) error {
	lines := []string{"Your " + oneLine(tierName) + " membership renews on " + periodEnd + "."}
	if byInvoice {
		lines = append(lines, "We will send you the invoice for the next year; you can pay it by card or bank transfer.")
	} else {
		lines = append(lines, "Your card is charged on that day.")
	}
	m := courseMail{Kind: "renewal_reminder", Subject: "Your membership renews on " + periodEnd, Lines: lines}
	if base, err := siteBase(); err == nil {
		m.LinkLead = "Check your details:"
		m.Link = base + pathAccount
	}
	return sendCourseMail(to, m, s)
}
