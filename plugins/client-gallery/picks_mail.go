package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"hatamoto.dev/sdk"
)

const (
	mailKindOwner  = "picks_sent_owner"
	mailKindClient = "picks_sent_client"
)

// sqlMailLog records a mail that went out. $1 gallery id, $2 visitor id, $3
// kind, $4 sha256 of the lower-case address (never the address).
const sqlMailLog = `INSERT INTO cg_mail_log (gallery_id, visitor_id, kind, recipient_hash) VALUES ($1::bigint, $2::bigint, $3::text, $4::text)`

// sentWhen is the send time as "2 Jan 2006 15:04 UTC", or the stored text when it does not parse.
func sentWhen(s sentList) string {
	t, err := time.Parse(time.RFC3339, s.SentAt)
	if err != nil {
		return s.SentAt
	}
	return t.UTC().Format("2 Jan 2006 15:04") + " UTC"
}

// listLines is the file names, one per line, then the notes when there are any.
func listLines(s sentList) string {
	var b strings.Builder
	b.WriteString("Files:\n" + namesText(s.Rows) + "\n")
	if len(s.Notes) > 0 {
		b.WriteString("\nNotes:\n")
		for _, n := range s.Notes {
			fmt.Fprintf(&b, "%s: %s\n", n.Name, n.Body)
		}
	}
	return b.String()
}

// ownerMailText is the mail to the gallery owner: who sent what, the message,
// the files and notes, the filter text and where to find the list. The admin
// address is private to the site, so the mail names the menu path.
func ownerMailText(s sentList) string {
	who := "A visitor"
	switch {
	case s.VisitorEmail != nil && *s.VisitorEmail != "":
		who = *s.VisitorEmail
	case s.ClientName != "":
		who = s.ClientName
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s sent %d picks for \"%s\" on %s.\n", who, s.Count, s.Title, sentWhen(s))
	if s.Message != "" {
		fmt.Fprintf(&b, "Message: %s\n", s.Message)
	}
	b.WriteString("\n" + listLines(s))
	fmt.Fprintf(&b, "\nFilter for your editing tool:\n%s\n", filterText(s.Rows))
	fmt.Fprintf(&b, "\nOpen your site admin: Plugins > Client galleries > %s > Picks.\n", s.Title)
	return b.String()
}

// clientMailText is the client's copy of the list. The last line says where to
// ask: the site title and the owner address, as the site's other mails do.
func clientMailText(s sentList, siteTitle, ownerEmail string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Your %d picks for \"%s\" were sent on %s.\n", s.Count, s.Title, sentWhen(s))
	if s.Message != "" {
		fmt.Fprintf(&b, "Your message: %s\n", s.Message)
	}
	b.WriteString("\n" + listLines(s))
	b.WriteString("\nYou can still look at the gallery. Changes now need the gallery owner to reopen your picks.\n")
	switch {
	case ownerEmail == "":
	case siteTitle != "":
		fmt.Fprintf(&b, "\nQuestions? Write to %s at %s.\n", siteTitle, ownerEmail)
	default:
		fmt.Fprintf(&b, "\nQuestions? Write to %s.\n", ownerEmail)
	}
	return b.String()
}

// siteTitle is the site's title, or "" when the host does not give it.
func siteTitle() string {
	var info sdk.SiteInfo
	if err := callHost(sdk.FnSiteInfo, struct{}{}, &info); err != nil {
		return ""
	}
	return strings.TrimSpace(info.Title)
}

// sendPicksMails mails the owner and the client, one message each, so neither
// sees the other's address. A mail that fails is logged by its error code only:
// the send is already stored and the visitor's answer never depends on mail.
func sendPicksMails(s sentList) {
	warn := func(msg string) {
		_ = callHost(sdk.FnLog, map[string]any{"level": "warn", "message": msg}, nil)
	}
	owner := loadSettings().OwnerEmail
	client := s.ClientEmail
	if s.VisitorEmail != nil && *s.VisitorEmail != "" {
		client = *s.VisitorEmail
	}
	mail := func(kind, to, subject, text string) {
		err := callHost(sdk.FnMailSend, sdk.MailSendArgs{To: []string{to}, Subject: subject, Text: text}, nil)
		if err != nil {
			warn("client-gallery picks mail failed: " + hostCode(err))
			return
		}
		sum := sha256.Sum256([]byte(strings.ToLower(to)))
		_ = dbExec(sqlMailLog, s.Gallery, s.Visitor, kind, hex.EncodeToString(sum[:]))
	}
	if owner == "" {
		warn("client-gallery picks mail: no owner address")
	} else {
		mail(mailKindOwner, owner, "Picks sent: "+s.Title, ownerMailText(s))
	}
	if client != "" {
		mail(mailKindClient, client, "Your picks were sent", clientMailText(s, siteTitle(), owner))
	}
}
