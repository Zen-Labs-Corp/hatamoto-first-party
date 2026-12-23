package main

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"time"
)

// errRotatedMeanwhile is returned by rotateLinkKey when another rotate won.
var errRotatedMeanwhile = errors.New("rotated meanwhile")

// linkKeyState is what the store holds. State is none, ok or unreadable; the
// keys are empty unless they open. Previous is empty once the overlap passed.
type linkKeyState struct {
	State    string
	Prefix   string
	Current  string
	Previous string
}

// $1 the current key row, $2 the previous one. One jsonb cell with the sealed
// values and when the previous one became previous.
const sqlLoadLinkKeys = `SELECT jsonb_build_object(
  'cur', (SELECT value FROM pti_meta WHERE key = $1),
  'prev', (SELECT value FROM pti_meta WHERE key = $2),
  'prev_at', (SELECT rotated_at FROM pti_meta WHERE key = $2))`

// loadLinkKeys reads and opens both link keys. at decides whether the
// previous key is still kept (24 hours after it became previous).
func loadLinkKeys(at time.Time) (linkKeyState, error) {
	var res struct {
		Cur    *string `json:"cur"`
		Prev   *string `json:"prev"`
		PrevAt *string `json:"prev_at"`
	}
	if err := dbJSON(sqlLoadLinkKeys, &res, metaLinkKey, metaLinkKeyPrev); err != nil {
		return linkKeyState{}, err
	}
	if res.Cur == nil {
		return linkKeyState{State: "none"}, nil
	}
	cur, ok := openValue(linkKeyContext, *res.Cur)
	if !ok || !strings.HasPrefix(cur, linkKeyPrefix) {
		return linkKeyState{State: "unreadable"}, nil
	}
	st := linkKeyState{State: "ok", Prefix: keyPrefix(cur), Current: cur}
	if res.Prev != nil && res.PrevAt != nil {
		when, err := time.Parse(time.RFC3339Nano, *res.PrevAt)
		if err == nil && when.After(at.Add(-linkOverlap)) {
			if prev, ok := openValue(linkKeyPrevContext, *res.Prev); ok && strings.HasPrefix(prev, linkKeyPrefix) {
				st.Previous = prev
			}
		}
	}
	return st, nil
}

// newLinkKey makes a key: the prefix and 32 random bytes in base64url.
func newLinkKey() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", errors.New("no randomness")
	}
	return linkKeyPrefix + base64.RawURLEncoding.EncodeToString(raw), nil
}

// keyPrefix is the part of a key that may be shown: the prefix and the first
// 4 characters after it.
func keyPrefix(k string) string {
	rest := strings.TrimPrefix(k, linkKeyPrefix)
	if len(rest) > 4 {
		rest = rest[:4]
	}
	return linkKeyPrefix + rest
}

// $1 the sealed current key as read ("" = none), $2 the sealed previous key
// to keep ("" = none), $3 the new sealed current key. The new key is written
// only when the current row still holds $1; the previous key and the pairing
// mark follow only then. One jsonb cell: ok.
const sqlRotateLinkKey = `WITH cur AS (
  INSERT INTO pti_meta (key, value, rotated_at) VALUES ('link-key', $3, now())
  ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, rotated_at = EXCLUDED.rotated_at
    WHERE pti_meta.value = $1
  RETURNING 1),
prev_set AS (
  INSERT INTO pti_meta (key, value, rotated_at) SELECT 'link-key-prev', $2, now() FROM cur WHERE $2 <> ''
  ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, rotated_at = EXCLUDED.rotated_at
  RETURNING 1),
prev_del AS (
  DELETE FROM pti_meta USING cur WHERE pti_meta.key = 'link-key-prev' AND $2 = '' RETURNING 1),
mark_del AS (
  DELETE FROM pti_meta USING cur WHERE pti_meta.key = 'link-opened' RETURNING 1)
SELECT jsonb_build_object('ok', EXISTS (SELECT 1 FROM cur))`

// rotateLinkKey makes the first key or the next one and returns it. The old
// current key becomes the previous one, and the pairing mark is cleared. If
// another rotate got in between, it returns errRotatedMeanwhile.
func rotateLinkKey(at time.Time) (string, error) {
	oldSealed, err := readMeta(metaLinkKey)
	if err != nil {
		return "", err
	}
	prevSealed := ""
	if oldPlain, ok := openValue(linkKeyContext, oldSealed); ok && oldPlain != "" {
		if prevSealed, err = sealValue(linkKeyPrevContext, oldPlain); err != nil {
			return "", err
		}
	}
	key, err := newLinkKey()
	if err != nil {
		return "", err
	}
	newSealed, err := sealValue(linkKeyContext, key)
	if err != nil {
		return "", err
	}
	var res struct {
		OK bool `json:"ok"`
	}
	if err := dbJSON(sqlRotateLinkKey, &res, oldSealed, prevSealed, newSealed); err != nil {
		return "", err
	}
	if !res.OK {
		return "", errRotatedMeanwhile
	}
	return key, nil
}

// markLinkOpened records that a link made with the current key opened the form
// with this slug. A failure is logged with its code only.
func markLinkOpened(slug string) {
	err := dbExec(`INSERT INTO pti_meta (key, value, rotated_at) VALUES ($1, $2, now())
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, rotated_at = EXCLUDED.rotated_at`, metaLinkOpened, slug)
	if err != nil {
		logLine("pairing mark failed code=" + hostCode(err))
	}
}

// linkOpened returns the pairing mark: the slug and when it was set, or "" and
// nil when no link opened with the current key since the last rotate.
func linkOpened() (string, *time.Time, error) {
	var res struct {
		V  *string `json:"v"`
		At *string `json:"at"`
	}
	err := dbJSON(`SELECT jsonb_build_object('v', (SELECT value FROM pti_meta WHERE key = $1),
  'at', (SELECT rotated_at FROM pti_meta WHERE key = $1))`, &res, metaLinkOpened)
	if err != nil || res.V == nil {
		return "", nil, err
	}
	var at *time.Time
	if res.At != nil {
		if t, perr := time.Parse(time.RFC3339Nano, *res.At); perr == nil {
			at = &t
		}
	}
	return *res.V, at, nil
}
