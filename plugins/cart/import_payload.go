package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	payloadParts     = 15   // inputs of a page-started run: payload, payload_2 .. payload_15
	payloadPartBytes = 4000 // under the 4096 bytes an input may hold
	maxBatchPayload  = payloadParts * payloadPartBytes
)

var importIDRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

// payloadEntry is one product entry the run upserts: slug, name, attributes.
type payloadEntry struct {
	S string         `json:"s"`
	N string         `json:"n"`
	A map[string]any `json:"a"`
}

// importPayload is the compact JSON carried to the run: import id, batch and
// batch count, and the entries of the batch.
type importPayload struct {
	I string         `json:"i"`
	B int            `json:"b"`
	N int            `json:"n"`
	E []payloadEntry `json:"e"`
}

// encodePayloadParts cuts the payload JSON at rune boundaries into the run
// inputs payload, payload_2 .. payload_15. False when it needs more.
func encodePayloadParts(p importPayload) (map[string]string, bool) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if enc.Encode(p) != nil {
		return nil, false
	}
	raw := bytes.TrimRight(buf.Bytes(), "\n")
	out := map[string]string{}
	for n := 1; len(raw) > 0; n++ {
		if n > payloadParts {
			return nil, false
		}
		end := min(payloadPartBytes, len(raw))
		for end < len(raw) && !utf8.RuneStart(raw[end]) {
			end--
		}
		key := "payload"
		if n > 1 {
			key += "_" + strconv.Itoa(n)
		}
		out[key] = string(raw[:end])
		raw = raw[end:]
	}
	return out, len(out) > 0
}

// joinPayload joins the inputs payload, payload_2 .. payload_15 in order.
func joinPayload(params map[string]string) string {
	out := params["payload"]
	for i := 2; i <= payloadParts; i++ {
		out += params["payload_"+strconv.Itoa(i)]
	}
	return out
}

// decodeImportPayload reads the joined input text. It is strict: unknown keys,
// a bad import id, batch or slug, or an empty entry list fail.
func decodeImportPayload(raw string) (importPayload, error) {
	var p importPayload
	if len(raw) > maxBatchPayload {
		return p, errors.New("payload too long")
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return importPayload{}, errors.New("payload is not valid")
	}
	if dec.More() {
		return importPayload{}, errors.New("payload has trailing data")
	}
	switch {
	case !importIDRe.MatchString(p.I):
		return importPayload{}, errors.New("payload import id missing")
	case p.N < 1 || p.B < 1 || p.B > p.N:
		return importPayload{}, errors.New("payload batch is not valid")
	case len(p.E) == 0:
		return importPayload{}, errors.New("payload has no entries")
	}
	for _, e := range p.E {
		if !importSlugRe.MatchString(e.S) || strings.TrimSpace(e.N) == "" {
			return importPayload{}, errors.New("payload entry is not valid")
		}
	}
	return p, nil
}

var importSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,99}$`)
