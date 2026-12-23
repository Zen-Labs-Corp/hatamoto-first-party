package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"
)

const (
	vecKey   = "pik1_AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8"
	vecD     = "oKGio6SlpqeoqaqrSOpegCnirXob1EngzCk8xCpc8Vyk3Fyryn1fxfXEysVjhC0e-GsxEsEP_KbxJPfB94qFq4okG4vP1wphkDQZu2HImLQ-NO80Edq3KuuAcK4qAbXZh51roQzglaEL8KIixMIHjM_RbyzpF0bg8Qq-xgW7doLyIxbUNS3UzgLB5_RdQr5mIuD1hhLO9EfzfNaCaMQvacYCXvDZvw5tgngmE8M"
	vecPlain = `{"f":"first-visit","b":"K7M2QX","at":"2027-01-12T10:00:00Z","n":"Alex Example","e":"alex@example.com","p":"Sam","bd":"1990-05-17","x":1800352800}`
)

func TestLinkVector(t *testing.T) {
	ikm, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(vecKey, "pik1_"))
	if err != nil || len(ikm) != 32 {
		t.Fatalf("link key: %v, %d bytes", err, len(ikm))
	}
	key, err := hkdf.Key(sha256.New, ikm, nil, "intake-link v1", 32)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(vecD)
	if err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	got, err := gcm.Open(nil, raw[:12], raw[12:], nil)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if string(got) != vecPlain {
		t.Fatalf("plaintext = %s", got)
	}
	raw[len(raw)-1] ^= 1
	if _, err := gcm.Open(nil, raw[:12], raw[12:], nil); err == nil {
		t.Fatal("tampered link opened")
	}
}
