package main

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// mailInfo names one email of CONTRACT.md section 29. To is "customer" or "owner".
type mailInfo struct{ Name, Label, To string }

var mailInfos = []mailInfo{
	{mailOrderConfirmed, "Order confirmed", "customer"},
	{mailDownloadReady, "Downloads ready", "customer"},
	{mailOrderShipped, "Order shipped", "customer"},
	{mailOrderReady, "Ready to collect", "customer"},
	{mailOrderCollected, "Order collected", "customer"},
	{mailOrderRefunded, "Order refunded", "customer"},
	{mailOrderCancelled, "Order cancelled", "customer"},
	{mailWithdrawalReceived, "Withdrawal received", "customer"},
	{mailOrdersLookup, "Your orders (lookup)", "customer"},
	{mailGiftCardSent, "Gift card", "customer"},
	{mailGiftCardReceipt, "Gift card receipt", "customer"},
	{mailCheckoutReminder, "Checkout reminder", "customer"},
	{mailReviewRequest, "Review request", "customer"},
	{mailStockAlertConfirm, "Back in stock: confirm", "customer"},
	{mailStockAlertBack, "Back in stock", "customer"},
	{mailOwnerNewOrder, "New order", "owner"},
	{mailOwnerPaidShort, "Paid, stock ran out", "owner"},
	{mailOwnerAddressCheck, "Check the address", "owner"},
	{mailOwnerDoublePaid, "Paid twice", "owner"},
	{mailOwnerWithdrawal, "Withdrawal received (owner)", "owner"},
	{mailOwnerLowStock, "Low stock", "owner"},
	{mailOwnerGiftAlarm, "Gift card alarm", "owner"},
}

func mailInfoOf(name string) (mailInfo, bool) {
	for _, i := range mailInfos {
		if i.Name == name {
			return i, true
		}
	}
	return mailInfo{}, false
}

const (
	maxMailSubject = 150
	maxMailBlock   = 2000
	linksRefused   = "Links are not allowed in email texts."
)

// mailText is the owner's text of one email. An empty field is the built-in text of that field.
type mailText struct {
	Subject string `json:"subject"`
	Intro   string `json:"intro"`
	Footer  string `json:"footer"`
}

const sqlMailText = `SELECT COALESCE((SELECT jsonb_build_object('subject', subject, 'intro', intro, 'footer', footer)
  FROM mail_texts WHERE name = $1::text), 'null'::jsonb)`

// loadMailText reads the owner's text of one email; the zero value (built-in) when there is no row.
func loadMailText(name string) (mailText, error) {
	var t *mailText
	err := dbJSON(sqlMailText, &t, name)
	if t == nil {
		return mailText{}, err
	}
	return *t, err
}

// mailVars are the values of the three placeholders.
type mailVars struct{ Order, Name, Shop string }

func hasLink(s string) bool {
	s = strings.ToLower(s)
	return strings.Contains(s, "://") || strings.Contains(s, "www.") || strings.Contains(s, "mailto:")
}

func subjectErrs(s string) []string {
	var errs []string
	if utf8.RuneCountInString(s) > maxMailSubject {
		errs = append(errs, "Subject: at most 150 characters.")
	} else if len(s) > maxSubject {
		errs = append(errs, "Subject: too long (at most 200 bytes; accented and non-Latin letters count for more than one).")
	}
	if strings.IndexFunc(s, unicode.IsControl) >= 0 {
		errs = append(errs, "Subject: one line only.")
	}
	if hasLink(s) {
		errs = append(errs, "Subject: "+linksRefused)
	}
	return errs
}

func blockErrs(label, s string) []string {
	var errs []string
	if utf8.RuneCountInString(s) > maxMailBlock {
		errs = append(errs, label+": at most 2000 characters.")
	}
	if hasLink(s) {
		errs = append(errs, label+": "+linksRefused)
	}
	return errs
}

// validate returns one message per broken field, nil when the text is fine.
func (t mailText) validate() []string {
	errs := subjectErrs(t.Subject)
	errs = append(errs, blockErrs("Intro", t.Intro)...)
	return append(errs, blockErrs("Footer", t.Footer)...)
}

// clean trims the fields, unifies line breaks and turns control characters into spaces.
func (t mailText) clean() mailText {
	block := func(s string) string {
		return plainText(strings.ReplaceAll(s, "\r\n", "\n"), true)
	}
	return mailText{Subject: plainText(t.Subject, false), Intro: block(t.Intro), Footer: block(t.Footer)}
}

// expand replaces {order}, {name} and {shop} in one pass: a value is never expanded again and other braces stay.
func expand(s string, v mailVars) string {
	return strings.NewReplacer("{order}", v.Order, "{name}", v.Name, "{shop}", v.Shop).Replace(s)
}

// paragraphs splits s into its non-empty lines.
func paragraphs(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// apply puts the owner's text on a built-in document. A field that does not pass validate on its own is ignored.
// Rows, facts and links are never touched.
func (t mailText) apply(d mailDoc, v mailVars) mailDoc {
	if s := strings.TrimSpace(t.Subject); s != "" && subjectErrs(t.Subject) == nil {
		// The expanded text is checked too: {name} is the buyer's. A subject that comes out
		// blank (a placeholder with no value) or with a link keeps the built-in one.
		if x := strings.TrimSpace(expand(s, v)); x != "" && !hasLink(x) {
			d.Subject = x
		}
	}
	if x := expand(t.Intro, v); blockErrs("", t.Intro) == nil && !hasLink(x) {
		if p := paragraphs(x); len(p) > 0 {
			d.Intro, d.DefaultIntro = p, nil
		}
	}
	if x := expand(t.Footer, v); blockErrs("", t.Footer) == nil && !hasLink(x) {
		if p := paragraphs(x); len(p) > 0 {
			d.Footer = p
		}
	}
	return d
}

// shopLabel is the shop name in the placeholders: the shop name, else the sender name, else a plain word.
func shopLabel(f flow) string {
	for _, s := range []string{f.ShopName, f.Sender} {
		if s = plainText(s, false); s != "" {
			return s
		}
	}
	return "our shop"
}
