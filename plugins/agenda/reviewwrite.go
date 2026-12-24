package main

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const (
	maxReviewBody   = 4 << 10  // JSON body cap of a score
	maxCommentBody  = 16 << 10 // 2,000 characters of any script, escaped
	maxCommentRunes = 2000
)

// decodeBody reads a JSON body of at most limit bytes into v and refuses
// unknown keys and trailing data. It reports whether the body is fine.
func decodeBody(r sdk.HTTPRequest, v any, limit int) bool {
	if r.BodyB64 != "" || len(r.Body) > limit {
		return false
	}
	dec := json.NewDecoder(strings.NewReader(r.Body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return false
	}
	_, err := dec.Token()
	return err == io.EOF
}

// reviewer returns the signed-in owner or editor; the identity comes from the
// host session, never from the body.
func reviewer(r sdk.HTTPRequest) (string, bool) {
	if r.User == nil || r.User.ID == "" || (r.User.Role != "owner" && r.User.Role != "editor") {
		return "", false
	}
	return r.User.ID, true
}

func writeOK(v any) sdk.HTTPResponse {
	res := jsonReply(v)
	res.Headers["Cache-Control"] = "no-store"
	return res
}

type scoreIn struct {
	ProposalID int64          `json:"proposal_id"`
	Scores     map[string]int `json:"scores"`
}

// saveScoresSQL stores one row per reviewer, proposal and criterion; a second
// save replaces the values. It reads no speaker data.
const saveScoresSQL = `WITH p AS (SELECT id FROM proposals WHERE id = $1 AND status <> 'withdrawn'),
u AS (
  INSERT INTO scores (proposal_id, reviewer, criterion, score, created_at)
  SELECT p.id, $2, c.key, c.value::smallint, $4::timestamptz FROM p, jsonb_each_text($3::jsonb) c
  ON CONFLICT (proposal_id, reviewer, criterion) DO UPDATE SET score = EXCLUDED.score, created_at = EXCLUDED.created_at
  RETURNING 1)
SELECT jsonb_build_object('found', EXISTS (SELECT 1 FROM p), 'saved', (SELECT count(*) FROM u))`

// serveScore saves the caller's score for every current criterion of a proposal.
func serveScore(r sdk.HTTPRequest) sdk.HTTPResponse {
	who, ok := reviewer(r)
	if !ok {
		return failJSON(http.StatusForbidden, "Not allowed.")
	}
	var in scoreIn
	if !decodeBody(r, &in, maxReviewBody) || in.ProposalID < 1 || in.ProposalID > maxProposalID {
		return failJSON(http.StatusBadRequest, "Bad request.")
	}
	s := loadSettings()
	if s.unread {
		return failJSON(http.StatusServiceUnavailable, "The settings cannot be read yet.")
	}
	for name, v := range in.Scores {
		if !slices.Contains(s.Criteria, name) {
			return failJSON(http.StatusBadRequest, "Unknown criterion.")
		}
		if v < 1 || v > 5 {
			return failJSON(http.StatusBadRequest, "Scores go from 1 to 5.")
		}
	}
	for _, c := range s.Criteria {
		if _, ok := in.Scores[c]; !ok {
			return failJSON(http.StatusBadRequest, "Score every criterion.")
		}
	}
	doc, _ := json.Marshal(in.Scores)
	var res struct {
		Found bool `json:"found"`
		Saved int  `json:"saved"`
	}
	if dbJSON(saveScoresSQL, &res, in.ProposalID, who, string(doc), stamp(clock())) != nil {
		return failJSON(http.StatusServiceUnavailable, "The review cannot be saved yet.")
	}
	if !res.Found {
		return failJSON(http.StatusNotFound, "not found")
	}
	return writeOK(map[string]any{"ok": true, "saved": res.Saved})
}

type commentIn struct {
	ProposalID int64  `json:"proposal_id"`
	Body       string `json:"body"`
}

// cleanComment trims, drops control characters except line breaks and tabs and
// reports whether 1..2,000 characters are left.
func cleanComment(v string) (string, bool) {
	if !utf8.ValidString(v) {
		return "", false
	}
	v = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, v))
	n := utf8.RuneCountInString(v)
	return v, n >= 1 && n <= maxCommentRunes
}

// addCommentSQL appends a team comment; 0 when the proposal is unknown or withdrawn.
const addCommentSQL = `WITH i AS (
  INSERT INTO comments (proposal_id, author, body, created_at)
  SELECT id, $2, $3, $4::timestamptz FROM proposals WHERE id = $1 AND status <> 'withdrawn'
  RETURNING id)
SELECT to_jsonb(COALESCE((SELECT id FROM i), 0))`

// serveComment appends a comment for the team; speakers never see it.
func serveComment(r sdk.HTTPRequest) sdk.HTTPResponse {
	who, ok := reviewer(r)
	if !ok {
		return failJSON(http.StatusForbidden, "Not allowed.")
	}
	var in commentIn
	if !decodeBody(r, &in, maxCommentBody) || in.ProposalID < 1 || in.ProposalID > maxProposalID {
		return failJSON(http.StatusBadRequest, "Bad request.")
	}
	body, ok := cleanComment(in.Body)
	if !ok {
		return failJSON(http.StatusBadRequest, "Write 1 to 2,000 characters.")
	}
	var id int64
	if dbJSON(addCommentSQL, &id, in.ProposalID, who, body, stamp(clock())) != nil {
		return failJSON(http.StatusServiceUnavailable, "The comment cannot be saved yet.")
	}
	if id == 0 {
		return failJSON(http.StatusNotFound, "not found")
	}
	return writeOK(map[string]any{"ok": true, "id": id})
}
