package main

import (
	"encoding/hex"
	"testing"
	"time"
)

// Vectors from the AWS documentation: the signing-key derivation example and
// the Signature Version 4 test suite case get-vanilla.
func TestSigV4Vectors(t *testing.T) {
	k := signingKey("wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY", "20120215", "us-east-1", "iam")
	if got := hex.EncodeToString(k); got != "f4780e2d9f65fa895f9c67b32ce1baf0b0d8a43505a000a1a9e090d414db404d" {
		t.Errorf("signing key %s", got)
	}

	c := awsCreds{KeyID: "AKIDEXAMPLE", Secret: "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY", Region: "us-east-1", Service: "service"}
	h := map[string]string{}
	at := time.Date(2015, 8, 30, 12, 36, 0, 0, time.UTC)
	if err := signV4(c, "GET", "https://example.amazonaws.com/", h, "", at); err != nil {
		t.Fatal(err)
	}
	want := "AWS4-HMAC-SHA256 Credential=AKIDEXAMPLE/20150830/us-east-1/service/aws4_request, " +
		"SignedHeaders=host;x-amz-date, Signature=5fa00fa31553b73ebf1942676e86291e8372ff2a2260956d9b8aae1d763fbf31"
	if h["Authorization"] != want || h["x-amz-date"] != "20150830T123600Z" {
		t.Errorf("authorization %q", h["Authorization"])
	}
}
