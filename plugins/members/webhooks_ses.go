package main

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"hatamoto.dev/sdk"
)

// snsHosts are the SNS endpoints the plugin may fetch from (plugin.json
// allowed_hosts): the same four regions as SES.
var snsHosts = map[string]bool{
	"sns.us-east-1.amazonaws.com":    true,
	"sns.us-west-2.amazonaws.com":    true,
	"sns.eu-west-1.amazonaws.com":    true,
	"sns.eu-central-1.amazonaws.com": true,
}

// certCacheSeconds is how long a signing certificate stays in kv.
const certCacheSeconds = 24 * 3600

type snsMsg struct {
	Type             string `json:"Type"`
	MessageID        string `json:"MessageId"`
	Token            string `json:"Token"`
	TopicArn         string `json:"TopicArn"`
	Subject          string `json:"Subject"`
	Message          string `json:"Message"`
	Timestamp        string `json:"Timestamp"`
	SignatureVersion string `json:"SignatureVersion"`
	Signature        string `json:"Signature"`
	SigningCertURL   string `json:"SigningCertURL"`
	SubscribeURL     string `json:"SubscribeURL"`
}

// certURLOK reports whether u is where SNS publishes a signing certificate: an
// https URL on one of the SNS hosts, a .pem path, no query, userinfo or port.
func certURLOK(u string) bool {
	p, err := url.Parse(u)
	return err == nil && p.Scheme == "https" && snsHosts[p.Host] && p.Hostname() == p.Host && p.User == nil &&
		p.RawQuery == "" && p.Fragment == "" && strings.HasSuffix(p.Path, ".pem") && !strings.Contains(p.Path, "..")
}

// snsStringToSign is the text SNS signs: name and value lines, in the order of
// the message type.
func snsStringToSign(m snsMsg) (string, bool) {
	var pairs [][2]string
	switch m.Type {
	case "Notification":
		pairs = [][2]string{{"Message", m.Message}, {"MessageId", m.MessageID}}
		if m.Subject != "" {
			pairs = append(pairs, [2]string{"Subject", m.Subject})
		}
		pairs = append(pairs, [2]string{"Timestamp", m.Timestamp}, [2]string{"TopicArn", m.TopicArn}, [2]string{"Type", m.Type})
	case "SubscriptionConfirmation", "UnsubscribeConfirmation":
		pairs = [][2]string{{"Message", m.Message}, {"MessageId", m.MessageID}, {"SubscribeURL", m.SubscribeURL},
			{"Timestamp", m.Timestamp}, {"Token", m.Token}, {"TopicArn", m.TopicArn}, {"Type", m.Type}}
	default:
		return "", false
	}
	var b strings.Builder
	for _, p := range pairs {
		b.WriteString(p[0] + "\n" + p[1] + "\n")
	}
	return b.String(), true
}

// snsCert returns the certificate at u, from kv when cached; cached is false
// when it was just fetched (the caller stores it once the signature checks).
func snsCert(u string) (cert *x509.Certificate, raw string, cached bool, err error) {
	sum := sha256.Sum256([]byte(u))
	key := "nl.snscert." + hex.EncodeToString(sum[:16])
	var kv struct {
		Found bool   `json:"found"`
		Value string `json:"value"`
	}
	if err := callHost(sdk.FnKVGet, map[string]any{"key": key}, &kv); err == nil && kv.Found {
		if c, err := parseCert(kv.Value); err == nil {
			return c, kv.Value, true, nil
		}
	}
	resp := fetchFn(fetchReq{Method: "GET", URL: u}, nil)
	if resp.Code != "" || resp.Status != 200 || len(resp.Body) > 16<<10 {
		return nil, "", false, errors.New("certificate not fetched")
	}
	c, err := parseCert(resp.Body)
	return c, resp.Body, false, err
}

func parseCert(pemText string) (*x509.Certificate, error) {
	block, _ := pem.Decode([]byte(pemText))
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, errors.New("no certificate")
	}
	return x509.ParseCertificate(block.Bytes)
}

// verifySNS checks the message signature with the certificate's key.
func verifySNS(m snsMsg, cert *x509.Certificate) bool {
	text, ok := snsStringToSign(m)
	if !ok {
		return false
	}
	sig, err := base64.StdEncoding.DecodeString(m.Signature)
	if err != nil {
		return false
	}
	pub, ok := cert.PublicKey.(*rsa.PublicKey)
	if !ok {
		return false
	}
	switch m.SignatureVersion {
	case "1":
		h := sha1.Sum([]byte(text))
		return rsa.VerifyPKCS1v15(pub, crypto.SHA1, h[:], sig) == nil
	case "2":
		h := sha256.Sum256([]byte(text))
		return rsa.VerifyPKCS1v15(pub, crypto.SHA256, h[:], sig) == nil
	}
	return false
}

// sesNotification is the part of an SES feedback notification the plugin reads.
type sesNotification struct {
	Type   string `json:"notificationType"`
	Bounce struct {
		Type       string `json:"bounceType"`
		Recipients []struct {
			Address string `json:"emailAddress"`
		} `json:"bouncedRecipients"`
	} `json:"bounce"`
	Complaint struct {
		Recipients []struct {
			Address string `json:"emailAddress"`
		} `json:"complainedRecipients"`
	} `json:"complaint"`
}

// serveSESHook is POST /hooks/ses, the SNS endpoint of the topic that carries
// SES bounces and complaints. Nothing is written before the message is from the
// configured topic and its signature verifies against a certificate fetched
// from an SNS host. A message that fails either is a 403.
func serveSESHook(r sdk.HTTPRequest) sdk.HTTPResponse {
	s, err := loadNL()
	if err != nil {
		logWarn("webhook: ses settings " + hostCode(err))
		return hookReply(http.StatusServiceUnavailable, "unavailable")
	}
	if s.SESTopic == "" {
		return hookReply(http.StatusNotFound, "not found")
	}
	if !hookBody(r, "text/plain", "application/json") {
		return hookReply(http.StatusBadRequest, "bad request")
	}
	var m snsMsg
	if err := json.Unmarshal([]byte(r.Body), &m); err != nil {
		return hookReply(http.StatusBadRequest, "bad request")
	}
	if m.TopicArn != s.SESTopic || m.MessageID == "" || len(m.MessageID) > 200 || m.Signature == "" || !certURLOK(m.SigningCertURL) {
		return hookReply(http.StatusForbidden, "forbidden")
	}
	cert, raw, cached, err := snsCert(m.SigningCertURL)
	if err != nil {
		logWarn("webhook: ses certificate")
		return hookReply(http.StatusServiceUnavailable, "unavailable")
	}
	if !verifySNS(m, cert) {
		return hookReply(http.StatusForbidden, "forbidden")
	}
	if !cached {
		sum := sha256.Sum256([]byte(m.SigningCertURL))
		_ = callHost(sdk.FnKVSet, map[string]any{"key": "nl.snscert." + hex.EncodeToString(sum[:16]), "value": raw, "ttl_seconds": certCacheSeconds}, nil)
	}

	switch m.Type {
	case "SubscriptionConfirmation":
		u, err := url.Parse(m.SubscribeURL)
		if err != nil || u.Scheme != "https" || !snsHosts[u.Host] {
			return hookReply(http.StatusForbidden, "forbidden")
		}
		if resp := fetchFn(fetchReq{Method: "GET", URL: m.SubscribeURL}, nil); resp.Code != "" || resp.Status/100 != 2 {
			logWarn("webhook: ses subscription not confirmed")
			return hookReply(http.StatusServiceUnavailable, "unavailable")
		}
		return hookReply(http.StatusOK, "ok")
	case "Notification":
	default:
		return hookReply(http.StatusOK, "ignored")
	}

	seen, err := eventSeen("ses", m.MessageID)
	if err != nil {
		logWarn("webhook: ses seen " + hostCode(err))
		return hookReply(http.StatusServiceUnavailable, "unavailable")
	}
	if seen {
		return hookReply(http.StatusOK, "ok")
	}
	var n sesNotification
	if err := json.Unmarshal([]byte(m.Message), &n); err != nil {
		return hookReply(http.StatusOK, "ignored")
	}
	var events []hookEvent
	switch {
	case n.Type == "Bounce" && n.Bounce.Type == "Permanent":
		for _, rc := range n.Bounce.Recipients {
			events = append(events, hookEvent{Provider: "ses", Kind: "bounce", Recipient: rc.Address})
		}
	case n.Type == "Complaint":
		for _, rc := range n.Complaint.Recipients {
			events = append(events, hookEvent{Provider: "ses", Kind: "complaint", Recipient: rc.Address})
		}
	default:
		return hookReply(http.StatusOK, "ignored")
	}
	for _, e := range events {
		if err := applyEvent(e); err != nil {
			logWarn("webhook: ses apply " + hostCode(err))
			return hookReply(http.StatusServiceUnavailable, "unavailable")
		}
	}
	if err := recordEvent("ses", m.MessageID); err != nil {
		logWarn("webhook: ses record " + hostCode(err))
		return hookReply(http.StatusServiceUnavailable, "unavailable")
	}
	return hookReply(http.StatusOK, "ok")
}
