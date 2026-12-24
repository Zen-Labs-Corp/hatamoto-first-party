package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

// Mail kinds the invite, the reminders and the closing notice log.
const (
	mailKindInvite   = "invite"
	mailKindReminder = "reminder"
	mailKindClosed   = "closed"
)

// sqlMailLogKind records a mail that went out. $1 gallery, $2 visitor (0 =
// none), $3 kind, $4 sha256 of the lower-case address (never the address).
const sqlMailLogKind = `INSERT INTO cg_mail_log (gallery_id, visitor_id, kind, recipient_hash) VALUES ($1, NULLIF($2::bigint, 0), $3, $4)`

// galleryOrigin is scheme://host of an absolute http(s) entry address, else "".
func galleryOrigin(entryURL string) string {
	u, err := url.Parse(entryURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// serviceMail sends one plain-text mail. It returns the host error code, ""
// on success, and logs a warning with that code only.
func serviceMail(to, subject, text string, headers map[string]string) string {
	err := callHost(sdk.FnMailSend, sdk.MailSendArgs{To: []string{to}, Subject: subject, Text: text, Headers: headers}, nil)
	if err == nil {
		return ""
	}
	code := hostCode(err)
	_ = callHost(sdk.FnLog, map[string]any{"level": "warn", "message": "client-gallery mail failed: " + code}, nil)
	return code
}

// addressHash is the sha256 of the lower-case address in hex; the mail log keeps only this.
func addressHash(to string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(to)))
	return hex.EncodeToString(sum[:])
}

// logMail stores the kind and the hash of the address of a mail that went out.
func logMail(gallery, visitor int64, kind, to string) {
	if err := dbExec(sqlMailLogKind, gallery, visitor, kind, addressHash(to)); err != nil {
		warnLog("mail log failed", err)
	}
}

// mailFooter is the closing line that says where to ask; "" without an owner address.
func mailFooter(site, ownerEmail string) string {
	switch {
	case ownerEmail == "":
		return ""
	case site != "":
		return fmt.Sprintf("\nQuestions? Write to %s at %s.\n", site, ownerEmail)
	}
	return fmt.Sprintf("\nQuestions? Write to %s.\n", ownerEmail)
}

// maxSubject is core's limit for a mail subject in bytes.
const maxSubject = 200

// mailSubject is prefix + title + suffix with the title stripped of control characters and cut on a
// rune boundary so the whole subject fits core's one-line limit.
func mailSubject(prefix, title, suffix string) string {
	title = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, title))
	room := maxSubject - len(prefix) - len(suffix)
	for len(title) > room && title != "" {
		_, n := utf8.DecodeLastRuneInString(title)
		title = title[:len(title)-n]
	}
	return prefix + title + suffix
}
