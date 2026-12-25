package main

import (
	"strconv"
	"strings"
)

// mailVars are the values of a decision mail's placeholders. AnswerBy is a
// label such as "2 January". Format and Track are the proposal's own values.
type mailVars struct{ Name, Title, Link, AnswerBy, Format, Track string }

// fillMail replaces {name}, {title}, {link} and {answer_by} in text. Every value is
// flattened to one line first; the text itself is never read as markup.
func fillMail(text string, v mailVars) string {
	return strings.NewReplacer(
		"{name}", singleLine(v.Name), "{title}", singleLine(v.Title),
		"{link}", singleLine(v.Link), "{answer_by}", singleLine(v.AnswerBy),
	).Replace(text)
}

// talkLine describes the talk as "Talk, 30 minutes, Frontend track"; parts that
// are not known are left out.
func talkLine(s settings, formatName, track string) string {
	var parts []string
	if f := singleLine(formatName); f != "" {
		parts = append(parts, f)
		for _, lf := range s.Formats {
			if lf.Name == formatName && lf.Minutes > 0 {
				parts = append(parts, strconv.Itoa(lf.Minutes)+" minutes")
				break
			}
		}
	}
	if t := singleLine(track); t != "" {
		parts = append(parts, t+" track")
	}
	return strings.Join(parts, ", ")
}

// decisionText is the subject (no personal data) and plain text of a
// decision-* or answer-reminder mail: the owner's setting when there is one,
// else the built-in text. An unknown mail gives empty strings.
func decisionText(mail string, s settings, v mailVars) (subject, text string) {
	var custom, def string
	switch mail {
	case "decision-accepted":
		subject, custom = "Your talk is in", s.MailAccepted
		def = "Hello {name},\n\nAccepted: {title}\n"
		if line := talkLine(s, v.Format, v.Track); line != "" {
			def += line + ". "
		}
		def += "We will tell you the day and room once the agenda is set.\n\n" +
			"Please answer by {answer_by}: {link}\n" +
			"Your answer page has two buttons: Yes, I will speak, or I can no longer come.\n"
	case "decision-waitlisted":
		subject, custom = "About your proposal", s.MailWaitlisted
		def = "Hello {name},\n\nThank you for proposing \"{title}\". We cannot offer you a place yet. " +
			"You are on the waiting list, and we will write to you if a place opens.\n"
	case "decision-declined":
		subject, custom = "About your proposal", s.MailDeclined
		def = "Hello {name},\n\nThank you for proposing \"{title}\". We are sorry: we cannot include it in the agenda this time.\n"
	case "answer-reminder":
		subject, custom = "Please answer about your talk", s.MailReminder
		def = "Hello {name},\n\nA reminder about your accepted talk \"{title}\". Please answer by {answer_by}: {link}\n"
	default:
		return "", ""
	}
	if custom != "" {
		def = custom + "\n"
	}
	text = fillMail(def, v)
	if s.SenderName != "" {
		text += "\n" + singleLine(s.SenderName) + "\n"
	}
	return subject, text
}

// noticeText is the owner's notice that a speaker answered; answer is
// "confirmed" or "declined".
func noticeText(answer string, v mailVars) (subject, text string) {
	name, title := singleLine(v.Name), singleLine(v.Title)
	if answer == "confirmed" {
		return "A speaker answered", name + " confirmed: " + title + "\n"
	}
	return "A speaker answered", name + " can no longer come: " + title + ". The proposal is withdrawn.\n"
}
