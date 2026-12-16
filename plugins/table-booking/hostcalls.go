package main

import (
	"errors"
	"net/url"
	"strings"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const maxSubject = 200

// sendMail sends one message to one recipient. The subject is one line.
func sendMail(to, subject, text, html string) error {
	subject = strings.Join(strings.Fields(subject), " ")
	if utf8.RuneCountInString(subject) > maxSubject {
		subject = string([]rune(subject)[:maxSubject])
	}
	return callHost(sdk.FnMailSend, map[string]any{
		"to":      []string{to},
		"subject": subject,
		"text":    text,
		"html":    html,
	}, nil)
}

// seal seals plain for ctx. An empty plaintext returns "" without a host
// call: the host refuses it and there is nothing to protect.
func seal(plain, ctx string) (string, error) {
	if plain == "" {
		return "", nil
	}
	if !sdk.ValidSealContext(ctx) {
		return "", errors.New("seal context refused")
	}
	if len(plain) > sdk.MaxSealPlaintextBytes {
		return "", errors.New("sealed value too large")
	}
	var res sdk.DataSealResult
	if err := callHost(sdk.FnDataSeal, sdk.DataSealArgs{Plaintext: plain, Context: ctx}, &res); err != nil {
		return "", err
	}
	if res.Sealed == "" {
		return "", errors.New("seal returned nothing")
	}
	return res.Sealed, nil
}

// open opens a value sealed for ctx. Any failure (no sealing on this host, a
// changed key, another row's value) answers false.
func open(sealed, ctx string) (string, bool) {
	if sealed == "" || !sdk.ValidSealContext(ctx) {
		return "", false
	}
	var res sdk.DataOpenResult
	if err := callHost(sdk.FnDataOpen, sdk.DataOpenArgs{Sealed: sealed, Context: ctx}, &res); err != nil {
		return "", false
	}
	return res.Plaintext, true
}

// siteOrigin is the origin guests reach the site at: the origin of the
// /reserve page's url (filled when the site address is set), which the host
// provides. It is empty when that is not known. It is never read from the
// request: a header the sender controls must not decide where a mail link
// points, nor which Origin a form post may carry.
func siteOrigin() string {
	var e struct {
		URL string `json:"url"`
	}
	if err := callHost(sdk.FnEntitiesGet, map[string]any{"path": "/reserve"}, &e); err != nil {
		return ""
	}
	return originOf(e.URL)
}

// originOf is scheme and host of an http(s) URL, "" for anything else.
func originOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}
