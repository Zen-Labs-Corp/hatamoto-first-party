package main

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"time"
)

// download is one file of a paid digital line, as orderDoc reads it.
type download struct {
	Pos     int       `json:"pos"`
	MediaID string    `json:"media_id"`
	Used    int       `json:"used"`
	MaxUses int       `json:"max_uses"`
	Until   time.Time `json:"until"`
}

// dlToken is the token in a download link: derived from the order token, the
// line and the file, so it is never stored (only its hash is). The minting SQL
// computes the same value.
func dlToken(orderToken string, pos int, mediaID string) string {
	sum := sha256.Sum256([]byte(dlTokenPrefix + orderToken + ":" + strconv.Itoa(pos) + ":" + mediaID))
	return hex.EncodeToString(sum[:16])
}

// dlHash is the token_hash of a download token.
func dlHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// digitalLine reports whether the line at pos has download rows, that is a
// paid digital line.
func (o *orderView) digitalLine(pos int) bool {
	for _, d := range o.Downloads {
		if d.Pos == pos {
			return true
		}
	}
	return false
}

// downloadStarted reports whether any file of the line at pos was downloaded.
func (o *orderView) downloadStarted(pos int) bool {
	for _, d := range o.Downloads {
		if d.Pos == pos && d.Used > 0 {
			return true
		}
	}
	return false
}
