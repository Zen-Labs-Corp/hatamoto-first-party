package main

import (
	"encoding/base64"
	"testing"
	"time"
)

const (
	vecKey   = "pik1_AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8"
	vecD     = "oKGio6SlpqeoqaqrSOpegCnirXob1EngzCk8xCpc8Vyk3Fyryn1fxfXEysVjhC0e-GsxEsEP_KbxJPfB94qFq4okG4vP1wphkDQZu2HImLQ-NO80Edq3KuuAcK4qAbXZh51roQzglaEL8KIixMIHjM_RbyzpF0bg8Qq-xgW7doLyIxbUNS3UzgLB5_RdQr5mIuD1hhLO9EfzfNaCaMQvacYCXvDZvw5tgngmE8M"
	vecPlain = `{"f":"first-visit","b":"K7M2QX","at":"2027-01-12T10:00:00Z","n":"Alex Example","e":"alex@example.com","p":"Sam","bd":"1990-05-17","x":1800352800}`
)

// vecAt is a moment inside the vector's validity.
var vecAt = time.Unix(1800352800-1, 0)

// TestLinkVector reads the contract vector through the production reader.
func TestLinkVector(t *testing.T) {
	p, slot, res := readLink("1", vecD, []string{vecKey}, vecAt)
	if res != linkOK || slot != 0 {
		t.Fatalf("readLink = %v, slot %d", res, slot)
	}
	want := linkPayload{Form: "first-visit", Ref: "K7M2QX", Name: "Alex Example", Email: "alex@example.com",
		Staff: "Sam", Birth: "1990-05-17",
		At:      time.Date(2027, 1, 12, 10, 0, 0, 0, time.UTC),
		Expires: time.Unix(1800352800, 0).UTC()}
	if !p.At.Equal(want.At) || !p.Expires.Equal(want.Expires) {
		t.Fatalf("times = %v %v", p.At, p.Expires)
	}
	p.At, want.At = time.Time{}, time.Time{}
	if p != want {
		t.Fatalf("payload = %+v", p)
	}
	raw, err := base64.RawURLEncoding.DecodeString(vecD)
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-1] ^= 1
	if _, _, res := readLink("1", base64.RawURLEncoding.EncodeToString(raw), []string{vecKey}, vecAt); res != linkBad {
		t.Fatal("tampered link opened")
	}
}
