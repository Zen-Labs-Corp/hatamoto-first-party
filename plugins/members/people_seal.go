package main

import (
	"errors"
	"strconv"

	"hatamoto.dev/sdk"
)

// Sealing of the sensitive details of people (medical notes, emergency
// contact, sensitive answers). The host seals with a key bound to a context,
// so a value copied to another row cannot be opened. Plaintext and sealed text
// are never logged.

// sealContext names what a sealed value belongs to: kind "person" or "member",
// the row id and the field key.
func sealContext(kind string, id int64, key string) string {
	return kind + ":" + strconv.FormatInt(id, 10) + ":" + key
}

// sealValue seals plain for ctx. An empty plaintext returns "" without a host
// call: the host refuses it and there is nothing to protect.
func sealValue(plain, ctx string) (string, error) {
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

// openValue opens a value sealed for ctx. Any failure (no sealing on this
// host, a changed key, another row's value) answers false.
func openValue(sealed, ctx string) (string, bool) {
	if sealed == "" || !sdk.ValidSealContext(ctx) {
		return "", false
	}
	var res sdk.DataOpenResult
	if err := callHost(sdk.FnDataOpen, sdk.DataOpenArgs{Sealed: sealed, Context: ctx}, &res); err != nil {
		return "", false
	}
	return res.Plaintext, true
}
