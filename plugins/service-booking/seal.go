package main

import (
	"errors"
	"strconv"

	"hatamoto.dev/sdk"
)

// A client's notes and test notes are sealed by the host, one value per row,
// and stored only in sbk_client_notes.body_sealed and
// sbk_test_records.notes_sealed. The sealed text is opaque: this file never
// parses or inspects it, and no error or log line carries it or the plaintext.

// The field half of a seal context (CONTRACT section 15).
const (
	sealNote = "note"
	sealTest = "test"
	// sealBirth is the field half of a client's birth date context.
	sealBirth = "birth_date"
	// sealVideo is the field half of a person's video link context.
	sealVideo = "video_link"
)

// clientSealContext is client:<id>:<field>. It is built from the row id only,
// so a value copied to another client does not open.
func clientSealContext(clientID int64, field string) string {
	return "client:" + strconv.FormatInt(clientID, 10) + ":" + field
}

// sealClient seals plain for one field of a client. An empty value returns ""
// without a host call: the host refuses an empty plaintext, and there is
// nothing to protect.
func sealClient(clientID int64, field, plain string) (string, error) {
	return sealWith(clientSealContext(clientID, field), plain)
}

// openClient opens a sealed value with the row's own context. Only the client
// record route and the form link builder call it, never a list, an export or a
// page. Any failure (no sealing on this host, a changed key, another row's
// value) answers false.
func openClient(clientID int64, field, sealed string) (string, bool) {
	return openWith(clientSealContext(clientID, field), sealed)
}

// staffSealContext is staff:<id>:video_link.
func staffSealContext(staffID int64) string {
	return "staff:" + strconv.FormatInt(staffID, 10) + ":" + sealVideo
}

// sealStaff seals a person's video link; an empty value returns "" without a
// host call.
func sealStaff(staffID int64, plain string) (string, error) {
	return sealWith(staffSealContext(staffID), plain)
}

// openStaff opens a person's video link. Only the confirmed page, the manage
// page and the confirmation and reminder mails call it. Any failure answers
// false and the caller leaves the link out.
func openStaff(staffID int64, sealed string) (string, bool) {
	return openWith(staffSealContext(staffID), sealed)
}

// sealWith seals plain under ctx.
func sealWith(ctx, plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	if !sdk.ValidSealContext(ctx) {
		return "", errors.New("seal context refused")
	}
	if len(plain) > sdk.MaxSealPlaintextBytes {
		return "", errors.New("sealed text too large")
	}
	var res sdk.DataSealResult
	if err := callHost(sdk.FnDataSeal, sdk.DataSealArgs{Plaintext: plain, Context: ctx}, &res); err != nil {
		return "", errors.New("seal failed")
	}
	if res.Sealed == "" {
		return "", errors.New("seal returned nothing")
	}
	return res.Sealed, nil
}

// openWith opens sealed under ctx; an empty value opens to "" without a host
// call.
func openWith(ctx, sealed string) (string, bool) {
	if sealed == "" {
		return "", true
	}
	if !sdk.ValidSealContext(ctx) {
		return "", false
	}
	var res sdk.DataOpenResult
	if err := callHost(sdk.FnDataOpen, sdk.DataOpenArgs{Sealed: sealed, Context: ctx}, &res); err != nil {
		return "", false
	}
	return res.Plaintext, true
}
