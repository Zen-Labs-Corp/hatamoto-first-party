package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	maxPayloadBytes = 4096 // core refuses a longer run input
	maxPayloadParts = 4    // inputs payload, payload_2 .. payload_4 are joined
)

// stagePayload is the input of the stage_suggestion run (one text, or up to
// four joined): compact JSON.
// It is not signed (kv, which holds the signing secret, is closed to runs);
// only the owner can start the run, and the run re-checks every field.
type stagePayload struct {
	K  string         `json:"k"`           // "edit" | "new" | "post" | "post_edit"
	ID int64          `json:"id"`          // lst_suggestions.id, lst_submissions.id or lst_pending.id
	E  string         `json:"e,omitempty"` // entry id (edit, post_edit)
	N  string         `json:"n,omitempty"` // entry name (new, post, post_edit)
	O  int64          `json:"o,omitempty"` // post_edit: the pending id of the entry's create (its source key)
	S  string         `json:"s,omitempty"` // post: the entry type of the post
	D  int            `json:"d,omitempty"` // post: the days the entry stays listed, from the day it is staged
	F  map[string]any `json:"f"`
}

var entityIDRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// encodePayload returns the input text, or false when it is over 4096 bytes.
func encodePayload(p stagePayload) (string, bool) {
	raw, err := json.Marshal(p)
	if err != nil || len(raw) > maxPayloadBytes {
		return "", false
	}
	return string(raw), true
}

// encodePayloadParts returns the input texts of a payload: the JSON cut at rune
// boundaries into at most four parts of at most 4096 bytes. False when it
// needs more.
func encodePayloadParts(p stagePayload) ([]string, bool) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if enc.Encode(p) != nil {
		return nil, false
	}
	raw := bytes.TrimRight(buf.Bytes(), "\n")
	var parts []string
	for len(raw) > 0 {
		end := min(maxPayloadBytes, len(raw))
		for end < len(raw) && !utf8.RuneStart(raw[end]) {
			end--
		}
		parts = append(parts, string(raw[:end]))
		raw = raw[end:]
	}
	return parts, len(parts) > 0 && len(parts) <= maxPayloadParts
}

// decodePayload reads the joined input text. It is strict: unknown keys, a bad kind, a missing id, an edit
// without an entry id, a new entry without a name or an empty field set fail.
func decodePayload(raw string) (stagePayload, error) {
	var p stagePayload
	if len(raw) > maxPayloadBytes*maxPayloadParts {
		return p, errors.New("payload too long")
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return stagePayload{}, errors.New("payload is not valid")
	}
	if dec.More() {
		return stagePayload{}, errors.New("payload has trailing data")
	}
	switch {
	case p.K != "edit" && p.K != "new" && p.K != "post" && p.K != "post_edit":
		return stagePayload{}, errors.New("payload kind unknown")
	case p.ID <= 0:
		return stagePayload{}, errors.New("payload id missing")
	case (p.K == "edit" || p.K == "post_edit") && !entityIDRe.MatchString(p.E):
		return stagePayload{}, errors.New("payload entry missing")
	case p.K == "post_edit" && p.O <= 0:
		return stagePayload{}, errors.New("payload source missing")
	case (p.K == "new" || p.K == "post") && strings.TrimSpace(p.N) == "":
		return stagePayload{}, errors.New("payload name missing")
	case len(p.F) == 0:
		return stagePayload{}, errors.New("payload has no fields")
	}
	return p, nil
}
