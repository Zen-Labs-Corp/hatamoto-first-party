package main

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"

	"hatamoto.dev/sdk"
)

const (
	sesTopic = "arn:aws:sns:us-east-1:123456789012:ses-events"
	certURL  = "https://sns.us-east-1.amazonaws.com/SimpleNotificationService-test.pem"
)

// snsSigner is a self-signed certificate the fake fetch serves and its key.
type snsSigner struct {
	key *rsa.PrivateKey
	pem string
}

func newSNSSigner(t *testing.T) snsSigner {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "sns.test"},
		NotBefore: clock0.Add(-time.Hour), NotAfter: clock0.Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return snsSigner{key, string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))}
}

// message builds a signed SNS message; version is "1" (SHA1) or "2" (SHA256).
func (s snsSigner) message(t *testing.T, m snsMsg, version string) string {
	t.Helper()
	m.SignatureVersion = version
	text, ok := snsStringToSign(m)
	if !ok {
		t.Fatalf("type %q", m.Type)
	}
	var sig []byte
	var err error
	if version == "1" {
		h := sha1.Sum([]byte(text))
		sig, err = rsa.SignPKCS1v15(rand.Reader, s.key, crypto.SHA1, h[:])
	} else {
		h := sha256.Sum256([]byte(text))
		sig, err = rsa.SignPKCS1v15(rand.Reader, s.key, crypto.SHA256, h[:])
	}
	if err != nil {
		t.Fatal(err)
	}
	m.Signature = base64.StdEncoding.EncodeToString(sig)
	b, _ := json.Marshal(m)
	return string(b)
}

func notification(id, topic, inner string) snsMsg {
	return snsMsg{Type: "Notification", MessageID: id, TopicArn: topic, Message: inner, Timestamp: "2026-12-07T10:00:00.000Z", SigningCertURL: certURL}
}

const sesBounce = `{"notificationType":"Bounce","bounce":{"bounceType":"Permanent","bouncedRecipients":[{"emailAddress":"Gone@Example.com"},{"emailAddress":"two@example.com"}]}}`

func sesPost(body string) sdk.HTTPResponse {
	return serveSESHook(hookReq("/hooks/ses", "text/plain; charset=UTF-8", body))
}

func sesSettingsJSON() string { return `{"ses_topic_arn":"` + sesTopic + `"}` }

func sesHookCases() []hookCase {
	key := unsubKey()
	var signer snsSigner
	serve := func(t *testing.T, r *hookRig) {
		if signer.key == nil {
			signer = newSNSSigner(t)
		}
		r.h.answer = func(q fetchReq) fetchResp {
			if q.URL == certURL {
				return fetchResp{Status: 200, Body: signer.pem}
			}
			return fetchResp{Status: 200, Body: "confirmed"}
		}
	}
	sign := func(t *testing.T, m snsMsg, v string) string { return signer.message(t, m, v) }
	return []hookCase{
		{name: "ses permanent bounce suppresses, certificate cached", settings: sesSettingsJSON(), status: []int{200, 200},
			run: func(t *testing.T, r *hookRig) []sdk.HTTPResponse {
				serve(t, r)
				a := sesPost(sign(t, notification("m1", sesTopic, sesBounce), "2"))
				b := sesPost(sign(t, notification("m2", sesTopic, sesBounce), "2"))
				if len(r.h.reqs) != 1 {
					t.Errorf("%d certificate fetches, want 1 (kv cache)", len(r.h.reqs))
				}
				return []sdk.HTTPResponse{a, b}
			},
			check: func(t *testing.T, r *hookRig) {
				if r.suppress[suppressHash(key, "gone@example.com")] != "bounce" || r.suppress[suppressHash(key, "two@example.com")] != "bounce" || len(r.suppress) != 2 {
					t.Errorf("suppress %v", r.suppress)
				}
				if len(r.h.kv) != 1 {
					t.Errorf("kv %v", r.h.kv)
				}
			}},
		{name: "ses complaint with signature version 1", settings: sesSettingsJSON(), status: []int{200},
			run: func(t *testing.T, r *hookRig) []sdk.HTTPResponse {
				serve(t, r)
				return []sdk.HTTPResponse{sesPost(sign(t, notification("m1", sesTopic, `{"notificationType":"Complaint","complaint":{"complainedRecipients":[{"emailAddress":"a@example.com"}]}}`), "1"))}
			},
			check: func(t *testing.T, r *hookRig) {
				if r.suppress[suppressHash(key, "a@example.com")] != "complaint" {
					t.Errorf("suppress %v", r.suppress)
				}
			}},
		{name: "ses transient bounce and other notifications ignored", settings: sesSettingsJSON(), status: []int{200, 200, 200}, noWrite: true,
			run: func(t *testing.T, r *hookRig) []sdk.HTTPResponse {
				serve(t, r)
				return []sdk.HTTPResponse{
					sesPost(sign(t, notification("m1", sesTopic, `{"notificationType":"Bounce","bounce":{"bounceType":"Transient","bouncedRecipients":[{"emailAddress":"a@example.com"}]}}`), "2")),
					sesPost(sign(t, notification("m2", sesTopic, `{"notificationType":"Delivery"}`), "2")),
					sesPost(sign(t, notification("m3", sesTopic, `not json`), "2")),
				}
			}},
		{name: "ses foreign topic", settings: sesSettingsJSON(), status: []int{403}, noWrite: true,
			run: func(t *testing.T, r *hookRig) []sdk.HTTPResponse {
				serve(t, r)
				res := sesPost(sign(t, notification("m1", "arn:aws:sns:us-east-1:999999999999:other", sesBounce), "2"))
				if len(r.h.reqs) != 0 {
					t.Errorf("fetched for a foreign topic")
				}
				return []sdk.HTTPResponse{res}
			}},
		{name: "ses bad signature", settings: sesSettingsJSON(), status: []int{403, 403, 403, 403}, noWrite: true,
			run: func(t *testing.T, r *hookRig) []sdk.HTTPResponse {
				serve(t, r)
				good := sign(t, notification("m1", sesTopic, sesBounce), "2")
				var m snsMsg
				_ = json.Unmarshal([]byte(good), &m)
				tampered := m
				tampered.Message = strings.ReplaceAll(m.Message, "Gone", "Else")
				wrongVersion := m
				wrongVersion.SignatureVersion = "1"
				unsigned := m
				unsigned.Signature = ""
				junk := m
				junk.Signature = "!!not base64"
				enc := func(x snsMsg) string { b, _ := json.Marshal(x); return string(b) }
				return []sdk.HTTPResponse{sesPost(enc(tampered)), sesPost(enc(wrongVersion)), sesPost(enc(unsigned)), sesPost(enc(junk))}
			}},
		{name: "ses another key signs", settings: sesSettingsJSON(), status: []int{403}, noWrite: true,
			run: func(t *testing.T, r *hookRig) []sdk.HTTPResponse {
				serve(t, r)
				other := newSNSSigner(t)
				return []sdk.HTTPResponse{sesPost(other.message(t, notification("m1", sesTopic, sesBounce), "2"))}
			}},
		{name: "ses certificate url off the allowed hosts", settings: sesSettingsJSON(), status: []int{403, 403, 403, 403, 403, 403, 403}, noWrite: true,
			run: func(t *testing.T, r *hookRig) []sdk.HTTPResponse {
				serve(t, r)
				var out []sdk.HTTPResponse
				for _, u := range []string{
					"https://evil.example/SimpleNotificationService-test.pem",
					"http://sns.us-east-1.amazonaws.com/SimpleNotificationService-test.pem",
					"https://sns.us-east-1.amazonaws.com/cert.txt",
					"https://sns.us-east-1.amazonaws.com/c.pem?x=1",
					"https://sns.us-east-1.amazonaws.com.evil.example/c.pem",
					"https://user@sns.us-east-1.amazonaws.com/c.pem",
					"https://sns.ap-south-1.amazonaws.com/c.pem",
				} {
					m := notification("m1", sesTopic, sesBounce)
					m.SigningCertURL = u
					out = append(out, sesPost(signer.message(t, m, "2")))
				}
				if len(r.h.reqs) != 0 {
					t.Errorf("fetched %v", r.h.reqs)
				}
				return out
			}},
		{name: "ses replay", settings: sesSettingsJSON(), status: []int{200, 200},
			run: func(t *testing.T, r *hookRig) []sdk.HTTPResponse {
				serve(t, r)
				body := sign(t, notification("m1", sesTopic, sesBounce), "2")
				a := sesPost(body)
				n := len(r.writes())
				b := sesPost(body)
				if len(r.writes()) != n {
					t.Errorf("the replay wrote: %v", r.writes()[n:])
				}
				return []sdk.HTTPResponse{a, b}
			}},
		{name: "ses subscription confirmation fetches the subscribe url once", settings: sesSettingsJSON(), status: []int{200, 403},
			run: func(t *testing.T, r *hookRig) []sdk.HTTPResponse {
				serve(t, r)
				sub := snsMsg{Type: "SubscriptionConfirmation", MessageID: "s1", TopicArn: sesTopic, Token: "tok", Message: "confirm",
					Timestamp: "2026-12-07T10:00:00.000Z", SigningCertURL: certURL, SubscribeURL: "https://sns.us-east-1.amazonaws.com/?Action=ConfirmSubscription&Token=tok"}
				a := sesPost(signer.message(t, sub, "2"))
				var gets []string
				for _, q := range r.h.reqs {
					if q.URL != certURL {
						gets = append(gets, q.URL)
					}
				}
				if len(gets) != 1 || gets[0] != sub.SubscribeURL {
					t.Errorf("subscribe fetches %v", gets)
				}
				bad := sub
				bad.SubscribeURL = "https://evil.example/?Token=tok"
				n := len(r.h.reqs)
				b := sesPost(signer.message(t, bad, "2"))
				if len(r.h.reqs) != n {
					t.Errorf("fetched a subscribe url off the SNS hosts")
				}
				return []sdk.HTTPResponse{a, b}
			}, noWrite: true},
		{name: "ses not configured or bad shape", settings: `{}`, status: []int{404}, noWrite: true,
			run: func(t *testing.T, r *hookRig) []sdk.HTTPResponse {
				serve(t, r)
				return []sdk.HTTPResponse{sesPost(sign(t, notification("m1", sesTopic, sesBounce), "2"))}
			}},
		{name: "ses wrong content type and junk", settings: sesSettingsJSON(), status: []int{400, 400, 400}, noWrite: true,
			run: func(t *testing.T, r *hookRig) []sdk.HTTPResponse {
				wrong := hookReq("/hooks/ses", "text/html", `{}`)
				return []sdk.HTTPResponse{serveSESHook(wrong), sesPost(`{broken`), sesPost(``)}
			}},
		{name: "ses certificate fetch fails", settings: sesSettingsJSON(), status: []int{503}, noWrite: true,
			run: func(t *testing.T, r *hookRig) []sdk.HTTPResponse {
				serve(t, r)
				r.h.answer = func(fetchReq) fetchResp { return fetchResp{Status: 500} }
				return []sdk.HTTPResponse{sesPost(sign(t, notification("m1", sesTopic, sesBounce), "2"))}
			}},
	}
}

func TestCertURLOK(t *testing.T) {
	for u, want := range map[string]bool{
		certURL: true,
		"https://sns.eu-central-1.amazonaws.com/x.pem":   true,
		"https://sns.us-east-1.amazonaws.com:8443/x.pem": false,
		"https://sns.us-east-1.amazonaws.com/../x.pem":   false,
		"": false,
	} {
		if got := certURLOK(u); got != want {
			t.Errorf("%q: %v, want %v", u, got, want)
		}
	}
}
