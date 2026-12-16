package main

import (
	"fmt"
	"strings"
	"time"
)

// Enquiry mails are sent straight from the route, not through the booking mail
// queue. The owner mail carries every field; the guest mail carries none of the
// free text, so the form cannot relay text to a stranger.

const guestPromise = "We reply within one working day. Nothing is booked or charged yet."

func enquiryDay(d civilDate, layout string) string {
	return time.Date(d.Y, d.M, d.D, 12, 0, 0, 0, time.UTC).Format(layout)
}

// enquiryOwnerMail mails the venue contact. It reports whether a mail went out.
func enquiryOwnerMail(e enquiryIn, s engineSettings) bool {
	to := plainText(s.Contact, false)
	if to == "" {
		return false
	}
	subject := fmt.Sprintf("New enquiry: %d guests on %s", e.Party, enquiryDay(e.Day, "Mon 2 Jan"))
	lines := []string{
		"New private-space enquiry.",
		"Date: " + enquiryDay(e.Day, "Monday 2 January 2006"),
	}
	if e.Time != "" {
		lines = append(lines, "Time: "+e.Time)
	}
	lines = append(lines, fmt.Sprintf("Guests: %d", e.Party))
	if e.HasSpace {
		lines = append(lines, "Space: "+plainText(e.Space.Name, false))
	}
	lines = append(lines, "Name: "+plainText(e.Name, false), "Email: "+e.Email)
	for _, f := range [][2]string{{"Phone", e.Phone}, {"Occasion", e.Occasion}, {"Budget per head", e.Budget}} {
		if f[1] != "" {
			lines = append(lines, f[0]+": "+plainText(f[1], false))
		}
	}
	if e.Notes != "" {
		lines = append(lines, "Notes: "+plainText(e.Notes, true))
	}
	lines = append(lines, "", "Open the admin to reply.")
	if err := sendMail(to, subject, strings.Join(lines, "\n"), htmlOf(lines)); err != nil {
		logStep("enquiry_mail", err)
		return false
	}
	return true
}

// enquiryGuestMail confirms receipt to the guest. It reports whether a mail
// went out.
func enquiryGuestMail(e enquiryIn, s engineSettings) bool {
	lines := []string{"We have your enquiry.", "Date: " + enquiryDay(e.Day, "Monday 2 January 2006")}
	if e.Time != "" {
		lines = append(lines, "Time: "+e.Time)
	}
	lines = append(lines, fmt.Sprintf("Guests: %d", e.Party))
	if e.HasSpace {
		lines = append(lines, "Space: "+plainText(e.Space.Name, false))
	}
	lines = append(lines, "", guestPromise)
	if c := contactLine(s); c != "" {
		lines = append(lines, c)
	}
	subject := "We have your enquiry for " + enquiryDay(e.Day, "2 January 2006")
	if err := sendMail(e.Email, subject, strings.Join(lines, "\n"), htmlOf(lines)); err != nil {
		logStep("enquiry_mail", err)
		return false
	}
	return true
}
