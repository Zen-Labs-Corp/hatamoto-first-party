package main

import (
	"crypto/rand"
	"errors"
	"strings"
)

// certAlphabet has 32 symbols (no 0, 1, I, O), so `byte & 31` is unbiased.
const certAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"

const certCodeLen = 8

// newCertCode is a fresh random certificate code, stored without a dash.
func newCertCode() string {
	b := make([]byte, certCodeLen)
	if _, err := rand.Read(b); err != nil {
		// The host gives the guest no weaker source to fall back on.
		panic("members: no randomness: " + err.Error())
	}
	for i := range b {
		b[i] = certAlphabet[b[i]&31]
	}
	return string(b)
}

// showCode is the code as people read and type it: XXXX-XXXX.
func showCode(c string) string {
	if len(c) != certCodeLen {
		return c
	}
	return c[:4] + "-" + c[4:]
}

// normCode turns what a visitor typed into the stored form: upper case, dashes
// and spaces dropped. ok is false when it cannot be a code.
func normCode(s string) (string, bool) {
	s = strings.NewReplacer("-", "", " ", "").Replace(strings.ToUpper(s))
	if len(s) != certCodeLen {
		return "", false
	}
	for i := 0; i < len(s); i++ {
		if strings.IndexByte(certAlphabet, s[i]) < 0 {
			return "", false
		}
	}
	return s, true
}

const sqlCertExists = `SELECT EXISTS (SELECT 1 FROM course_certificates k JOIN course_map c ON c.id = k.course_id WHERE k.member_id = $1::bigint AND c.entity_id = $2::text)`

// sqlCertInsert is idempotent: a second insert for the same member and course,
// or a code that is taken, inserts nothing and the result is null.
const sqlCertInsert = `WITH i AS (INSERT INTO course_certificates (code, member_id, course_id, name, title, lessons, minutes, issued_at) ` +
	`SELECT $3::text, m.id, c.id, left(m.name, 120), c.title, $4::int, $5::int, $6::timestamptz FROM members m, course_map c WHERE m.id = $1::bigint AND c.entity_id = $2::text ` +
	`ON CONFLICT DO NOTHING RETURNING code, title) SELECT coalesce((SELECT jsonb_build_object('code', i.code, 'title', i.title, 'email', m.email, 'name', m.name) FROM i, members m WHERE m.id = $1::bigint), 'null'::jsonb)`

const sqlCertByCode = `SELECT coalesce((SELECT jsonb_build_object('code', code, 'name', name, 'title', title, 'lessons', lessons, 'minutes', minutes, 'issued_at', issued_at, 'revoked_at', revoked_at) FROM course_certificates WHERE code = $1::text), 'null'::jsonb)`

// issued is a certificate that was just created.
type issued struct {
	Code  string `json:"code"`
	Title string `json:"title"`
	Email string `json:"email"`
	Name  string `json:"name"`
}

// courseFinished reports whether every published lesson of the course is done.
// A course with no lessons is never finished. It also returns the lesson count
// and the total of the known lesson minutes.
func courseFinished(lessons []listedEntity, courseEntityID string, done []string) (ok bool, n, minutes int) {
	v := viewer{Enrolled: true, Done: map[string]bool{}}
	for _, id := range done {
		v.Done[id] = true
	}
	o := buildOutline(lessons, courseEntityID, v, "")
	for _, it := range o.Items {
		minutes += it.Minutes
	}
	return len(o.Items) > 0 && o.DoneCount == len(o.Items), len(o.Items), minutes
}

// issueCertificate creates the member's certificate for the course. It returns
// nil, nil when one already exists (also when a concurrent request made it
// first), so only the request that created the row sends the mail.
func issueCertificate(memberID int64, courseEntityID string, n, minutes int) (*issued, error) {
	var exists bool
	if err := dbJSON(sqlCertExists, &exists, memberID, courseEntityID); err != nil {
		return nil, err
	}
	if exists {
		return nil, nil
	}
	for try := 0; try < 3; try++ {
		var got *issued
		if err := dbJSON(sqlCertInsert, &got, memberID, courseEntityID, newCertCode(), n, minutes, timeArg(now())); err != nil {
			return nil, err
		}
		if got != nil {
			return got, nil
		}
		if err := dbJSON(sqlCertExists, &exists, memberID, courseEntityID); err != nil {
			return nil, err
		}
		if exists {
			return nil, nil
		}
		// Nothing inserted and no certificate: the code was taken, or the
		// member or course row is gone. Try another code.
	}
	return nil, errors.New("certificate not created")
}
