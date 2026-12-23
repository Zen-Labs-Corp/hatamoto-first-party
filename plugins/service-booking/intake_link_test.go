package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"
)

const (
	vectorKey   = "pik1_AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8"
	vectorNonce = "a0a1a2a3a4a5a6a7a8a9aaab"
	vectorPlain = `{"f":"first-visit","b":"K7M2QX","at":"2027-01-12T10:00:00Z","n":"Alex Example","e":"alex@example.com","p":"Sam","bd":"1990-05-17","x":1800352800}`
	vectorD     = "oKGio6SlpqeoqaqrSOpegCnirXob1EngzCk8xCpc8Vyk3Fyryn1fxfXEysVjhC0e-GsxEsEP_KbxJPfB94qFq4okG4vP1wphkDQZu2HImLQ-NO80Edq3KuuAcK4qAbXZh51roQzglaEL8KIixMIHjM_RbyzpF0bg8Qq-xgW7doLyIxbUNS3UzgLB5_RdQr5mIuD1hhLO9EfzfNaCaMQvacYCXvDZvw5tgngmE8M"
)

// openTestLink decrypts a link the way the reader does, for the round trip.
func openTestLink(t *testing.T, key, d string) string {
	t.Helper()
	raw, _ := linkKey(key)
	aesKey, err := hkdf.Key(sha256.New, raw, nil, "intake-link v1", 32)
	if err != nil {
		t.Fatal(err)
	}
	blob, err := base64.RawURLEncoding.DecodeString(d)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := aes.NewCipher(aesKey)
	gcm, _ := cipher.NewGCM(block)
	pt, err := gcm.Open(nil, blob[:12], blob[12:], nil)
	if err != nil {
		t.Fatal(err)
	}
	return string(pt)
}

// setVectorNonce pins the nonce for one test.
func setVectorNonce(t *testing.T) {
	t.Helper()
	nonce, _ := hex.DecodeString(vectorNonce)
	old := linkNonce
	linkNonce = bytes.NewReader(nonce)
	t.Cleanup(func() { linkNonce = old })
}

func TestIntakeLinkVector(t *testing.T) {
	raw, ok := linkKey(vectorKey)
	if !ok {
		t.Fatal("vector key refused")
	}
	aesKey, _ := hkdf.Key(sha256.New, raw, nil, "intake-link v1", 32)
	if got := hex.EncodeToString(aesKey); got != "c1610a58fb915722d9ad8b331e991a3dd325e28e74dea79b50670db6c1cd7dbe" {
		t.Fatalf("derived key %s", got)
	}
	setVectorNonce(t)
	at := time.Date(2027, 1, 12, 10, 0, 0, 0, time.UTC)
	link := intakeLink("https://site.example", vectorKey, "first-visit", "K7M2QX", at, "Alex Example", "alex@example.com", "Sam", "1990-05-17")
	u, err := url.Parse(link)
	if err != nil || u.Query().Get("v") != "1" {
		t.Fatalf("link %q: %v", link, err)
	}
	d := u.Query().Get("d")
	if d != vectorD || len(d) != 231 {
		t.Errorf("d = %q (%d)", d, len(d))
	}
	if got := openTestLink(t, vectorKey, d); got != vectorPlain {
		t.Errorf("plaintext %s", got)
	}
}

func TestIntakeLinkEdges(t *testing.T) {
	at := time.Date(2027, 1, 12, 11, 0, 0, 0, time.FixedZone("x", 3600))
	for _, bad := range []string{"", "pik1_short", "pik2_AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8", "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8"} {
		if got := intakeLink("https://site.example", bad, "f", "R", at, "A", "a@example.test", "", ""); got != "" {
			t.Errorf("key %q gave a link", bad)
		}
	}
	if intakeLink("", vectorKey, "f", "R", at, "A", "a@example.test", "", "") != "" ||
		intakeLink("https://site.example", vectorKey, "", "R", at, "A", "a@example.test", "", "") != "" ||
		intakeLink("https://site.example", vectorKey, "f", "", at, "A", "a@example.test", "", "") != "" {
		t.Error("a missing part gave a link")
	}
	link := intakeLink("https://site.example", vectorKey, "f", "R", at, "A <&> B", "a@example.test", "", "")
	u, _ := url.Parse(link)
	got := openTestLink(t, vectorKey, u.Query().Get("d"))
	want := `{"f":"f","b":"R","at":"2027-01-12T10:00:00Z","n":"A <&> B","e":"a@example.test","x":1800352800}`
	if got != want {
		t.Errorf("plaintext %s", got)
	}
	var back linkData
	if err := json.Unmarshal([]byte(got), &back); err != nil || back.P != "" || back.BD != "" {
		t.Errorf("round trip %+v %v", back, err)
	}
	if strings.Contains(link, "a@example.test") {
		t.Error("the email is readable in the link")
	}
	linkNonceOld := linkNonce
	linkNonce = bytes.NewReader([]byte("short"))
	defer func() { linkNonce = linkNonceOld }()
	if intakeLink("https://site.example", vectorKey, "f", "R", at, "A", "a@example.test", "", "") != "" {
		t.Error("a short nonce gave a link")
	}
}
