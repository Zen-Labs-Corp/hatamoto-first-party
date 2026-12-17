package main

import (
	"encoding/json"
	"encoding/json/jsontext"

	"hatamoto.dev/sdk/guest"
)

func init() { guest.OnFunc("claimed", claimedFunc) }

// claimedFunc is the template func claimed: "1" when the entry whose id is the
// argument has an approved manager, "" otherwise. It reads lst_claims, not the
// cached lst_entries.claimed, so it is right before the index catches up. It
// never returns an error: a failing func is paused by the host.
func claimedFunc(args []jsontext.Value) (out string, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = "", nil
		}
	}()
	if len(args) != 1 {
		return "", nil
	}
	var id string
	if err := json.Unmarshal(args[0], &id); err != nil || !entryIDRe.MatchString(id) {
		return "", nil
	}
	if !entryClaimed(id) {
		return "", nil
	}
	return "1", nil
}

// entryClaimed reports whether the entry has an approved manager; false on any error.
func entryClaimed(id string) bool {
	if !entryIDRe.MatchString(id) {
		return false
	}
	var yes bool
	return dbJSON(`SELECT to_jsonb(EXISTS (SELECT 1 FROM lst_claims WHERE entity_id = $1::text AND status = 'approved'))`, &yes, id) == nil && yes
}
