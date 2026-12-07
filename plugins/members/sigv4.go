package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"sort"
	"strings"
	"time"
)

type awsCreds struct{ KeyID, Secret, Region, Service string }

func hmacSHA256(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// signingKey derives the SigV4 signing key for a date (YYYYMMDD).
func signingKey(secret, date, region, service string) []byte {
	k := hmacSHA256([]byte("AWS4"+secret), date)
	k = hmacSHA256(k, region)
	k = hmacSHA256(k, service)
	return hmacSHA256(k, "aws4_request")
}

// awsEncode is the SigV4 URI encoding: everything but A-Z a-z 0-9 - _ . ~ is
// percent-encoded; "/" only when encodeSlash.
func awsEncode(s string, encodeSlash bool) string {
	const hexd = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-', c == '_', c == '.', c == '~':
			b.WriteByte(c)
		case c == '/' && !encodeSlash:
			b.WriteByte(c)
		default:
			b.WriteByte('%')
			b.WriteByte(hexd[c>>4])
			b.WriteByte(hexd[c&15])
		}
	}
	return b.String()
}

// signV4 adds x-amz-date and Authorization to h for the request at time t. The
// host comes from the URL and is signed with every header already in h.
func signV4(c awsCreds, method, rawURL string, h map[string]string, body string, t time.Time) error {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return errors.New("sigv4: bad url")
	}
	t = t.UTC()
	stamp := t.Format("20060102T150405Z")
	date := t.Format("20060102")
	h["x-amz-date"] = stamp

	hdr := map[string]string{"host": u.Host}
	for k, v := range h {
		if l := strings.ToLower(k); l != "authorization" && l != "host" {
			hdr[l] = strings.Join(strings.Fields(v), " ")
		}
	}
	names := make([]string, 0, len(hdr))
	for k := range hdr {
		names = append(names, k)
	}
	sort.Strings(names)
	var canonHeaders strings.Builder
	for _, k := range names {
		canonHeaders.WriteString(k + ":" + hdr[k] + "\n")
	}
	signed := strings.Join(names, ";")

	// The path is encoded once more for every service but S3.
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	raw, _ := url.PathUnescape(path)
	canonPath := awsEncode(awsEncode(raw, false), false)

	var q []string
	for k, vs := range u.Query() {
		for _, v := range vs {
			q = append(q, awsEncode(k, true)+"="+awsEncode(v, true))
		}
	}
	sort.Strings(q)

	canon := strings.Join([]string{
		method, canonPath, strings.Join(q, "&"), canonHeaders.String(), signed, sha256Hex(body),
	}, "\n")
	scope := date + "/" + c.Region + "/" + c.Service + "/aws4_request"
	toSign := "AWS4-HMAC-SHA256\n" + stamp + "\n" + scope + "\n" + sha256Hex(canon)
	sig := hex.EncodeToString(hmacSHA256(signingKey(c.Secret, date, c.Region, c.Service), toSign))
	h["Authorization"] = "AWS4-HMAC-SHA256 Credential=" + c.KeyID + "/" + scope +
		", SignedHeaders=" + signed + ", Signature=" + sig
	return nil
}
