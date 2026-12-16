package main

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

const maxPayloadBytes = 4096 // core refuses a longer run input

// stagePayload is the one input of the stage_suggestion run: compact JSON.
// It is not signed (kv, which holds the signing secret, is closed to runs);
// only the owner can start the run, and the run re-checks every field.
type stagePayload struct {
	K  string         `json:"k"`           // "edit" | "new"
	ID int64          `json:"id"`          // lst_suggestions.id or lst_submissions.id
	E  string         `json:"e,omitempty"` // entry id (edit)
	N  string         `json:"n,omitempty"` // entry name (new)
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

// decodePayload is strict: unknown keys, a bad kind, a missing id, an edit
// without an entry id, a new entry without a name or an empty field set fail.
func decodePayload(raw string) (stagePayload, error) {
	var p stagePayload
	if len(raw) > maxPayloadBytes {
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
	case p.K != "edit" && p.K != "new":
		return stagePayload{}, errors.New("payload kind unknown")
	case p.ID <= 0:
		return stagePayload{}, errors.New("payload id missing")
	case p.K == "edit" && !entityIDRe.MatchString(p.E):
		return stagePayload{}, errors.New("payload entry missing")
	case p.K == "new" && strings.TrimSpace(p.N) == "":
		return stagePayload{}, errors.New("payload name missing")
	case len(p.F) == 0:
		return stagePayload{}, errors.New("payload has no fields")
	}
	return p, nil
}
