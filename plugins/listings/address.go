package main

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// normAddress is the cache key text: parts trimmed and lower-cased, runs of
// whitespace and of , ; collapsed, empty parts dropped, joined with ", ".
func normAddress(parts ...string) string {
	var out []string
	for _, p := range parts {
		fields := strings.FieldsFunc(strings.ToLower(p), func(r rune) bool {
			return r == ',' || r == ';'
		})
		for _, f := range fields {
			if f = strings.Join(strings.Fields(f), " "); f != "" {
				out = append(out, f)
			}
		}
	}
	return strings.Join(out, ", ")
}

// addressHash is hex(sha256(norm)), "" for an empty address.
func addressHash(norm string) string {
	if norm == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:])
}

// entryAddress reads the address line, town and postcode attributes and
// returns them as one normalised address, "" when all are empty.
func entryAddress(attrs map[string]any, s settings) string {
	return normAddress(
		attrText(attrs[s.attr("address_line_attr")]),
		attrText(attrs[s.attr("town_attr")]),
		attrText(attrs[s.attr("postcode_attr")]),
	)
}
