package main

import (
	"errors"
	"fmt"

	"hatamoto.dev/sdk"
)

// Answers and keys are sealed by the host, one value per row. The sealed text
// is opaque: this file never parses or inspects it, and no error or log line
// carries it or the plaintext.

var errTooLarge = errors.New("sealed text too large")

// responseStepContext is the seal context of one step of a response (contract
// section 10). It is built from ids only, so a value copied to another row
// does not open.
func responseStepContext(responseID int64, step int) string {
	return fmt.Sprintf("response:%d:%d", responseID, step)
}

// sealValue seals plain under ctx. An empty value returns "" without a host
// call: the host refuses an empty plaintext, and there is nothing to protect.
func sealValue(ctx, plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	if !sdk.ValidSealContext(ctx) {
		return "", errors.New("seal context refused")
	}
	if len(plain) > sdk.MaxSealPlaintextBytes {
		return "", errTooLarge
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

// openValue opens a sealed value with the context it was sealed under. Any
// failure (no sealing on this host, a changed key, another row's value)
// answers false.
func openValue(ctx, sealed string) (string, bool) {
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
