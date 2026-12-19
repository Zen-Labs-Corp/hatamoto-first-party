package main

import (
	"encoding/json"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Pure rules for contributor posts: the source key and slug of a create, the
// conservative prediction of core's automatic-update rule, and the hold rule.

const (
	pendingKeyPrefix = "pending:"
	closedStatus     = "closed"        // kit status enum open|closed|filled
	validThroughAttr = "valid_through" // rule field; the manifest is static
	readyWindow      = 150             // seconds a ready row stays visible to the run
	slugNameRunes    = 60
)

// ruleFields equals plugin.json standing_approval.fields; linkFields equals
// standing_approval.create.link_fields.
var (
	ruleFields = []string{"status", "valid_through", "featured", "featured_until"}
	linkFields = []string{"apply_url"}
)

// linkLikeRe flags text core's rule would treat as a link, a path or a file.
var linkLikeRe = regexp.MustCompile(`(?i)(://|\bwww\.|\b[a-z][a-z0-9+.-]*:[^\s]|\.(jpe?g|png|gif|webp|avif|svg|bmp|tiff?|ico|heic|mp4|m4v|mov|webm|avi|mkv|mp3|m4a|wav|ogg|flac|pdf)\b|url\(|image-set\()`)

var (
	hostRe     = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
	mediaExtRe = regexp.MustCompile(`(?i)\.(jpe?g|png|gif|webp|avif|svg|bmp|tiff?|ico|heic|mp4|m4v|mov|webm|avi|mkv|mp3|m4a|wav|ogg|flac|pdf)$`)
	allDigitRe = regexp.MustCompile(`^[0-9]+$`)
)

// pendingKey is the source key of a post's create; core maps every later
// update of the entry to it.
func pendingKey(id int64) string { return pendingKeyPrefix + strconv.FormatInt(id, 10) }

// entrySlug is the deterministic slug of a post's entry: the name as lower
// ascii words, at most 60 runes, then the pending id.
func entrySlug(name string, id int64) string {
	var b strings.Builder
	dash := true
	for _, r := range strings.ToLower(name) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			dash = false
		} else if !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	base := strings.Trim(b.String(), "-")
	if len(base) > slugNameRunes {
		base = strings.Trim(base[:slugNameRunes], "-")
	}
	if base == "" {
		base = "entry"
	}
	return base + "-" + strconv.FormatInt(id, 10)
}

// slugPendingID returns the pending id a slug made by entrySlug ends with.
func slugPendingID(slug string) (int64, bool) {
	i := strings.LastIndexByte(slug, '-')
	if i < 0 {
		return 0, false
	}
	digits := slug[i+1:]
	if len(digits) < 1 || len(digits) > 18 || !allDigitRe.MatchString(digits) {
		return 0, false
	}
	id, err := strconv.ParseInt(digits, 10, 64)
	return id, err == nil && id > 0
}

// strictLink mirrors core's link_fields value rule: https, a lower-case host
// with a dot, no userinfo, port or IP literal, at most 2048 bytes, none of the
// quote, bracket and backslash characters, one link only, and a path that is
// not a media or pdf file. Anything unsure is false.
func strictLink(v string) bool {
	const scheme = "https://"
	if len(v) > 2048 || !strings.HasPrefix(v, scheme) {
		return false
	}
	for _, r := range v {
		if r <= ' ' || r == 0x7f || strings.ContainsRune("\"'<>`\\", r) {
			return false
		}
	}
	rest := v[len(scheme):]
	if strings.Contains(rest, "://") || strings.Contains(rest, "](") {
		return false
	}
	end := strings.IndexAny(rest, "/?#")
	host, tail := rest, ""
	if end >= 0 {
		host, tail = rest[:end], rest[end:]
	}
	if !hostRe.MatchString(host) {
		return false // empty, upper case, port, userinfo, no dot
	}
	labels := strings.Split(host, ".")
	if allDigitRe.MatchString(labels[len(labels)-1]) {
		return false // IP literal
	}
	path := tail
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	return !mediaExtRe.MatchString(path)
}

// linkLikeText reports link-like text at any depth of v, map keys included:
// the plugin's own pattern plus the host's link, media path and markdown tests.
func linkLikeText(v any) bool {
	return anyString(v, func(t string) bool {
		return linkLikeRe.MatchString(t) || strings.HasPrefix(t, "/") || strings.HasPrefix(t, `\`) ||
			looksLikeURLOrPath(t) || mentionsMediaPath(t) || hasMarkdownLink(t)
	})
}

// imageMarkup reports image markup in the name or anywhere in attrs, keys
// included. The host never publishes such an item automatically.
func imageMarkup(name string, attrs map[string]any) bool {
	return mentionsImageMarkup(name) || anyString(attrs, mentionsImageMarkup)
}

// waitReason predicts whether core's rule would hold the item. "" is
// predicted clean. The reasons are "image_markup" (a create with image markup
// in the name or any attribute), "link", and "text_edit". It over-flags and
// never under-flags.
func waitReason(kind, name string, attrs map[string]any, urlAttrs []string, live map[string]any) string {
	if kind == "edit" {
		for k, v := range attrs {
			if k != "status" && slices.Contains(ruleFields, k) || sameValue(v, live[k]) {
				continue
			}
			return "text_edit"
		}
		return ""
	}
	if imageMarkup(name, attrs) {
		return "image_markup"
	}
	if linkLikeText(name) {
		return "link"
	}
	for k, v := range attrs {
		if slices.Contains(linkFields, k) {
			if s, _ := v.(string); s != "" && !strictLink(s) {
				return "link"
			}
			continue
		}
		if linkLikeText(v) {
			return "link"
		}
	}
	for _, k := range urlAttrs {
		if slices.Contains(linkFields, k) {
			continue
		}
		if s, _ := attrs[k].(string); s != "" {
			return "link"
		}
	}
	return ""
}

// sameValue compares two attribute values as JSON, so 3 and 3.0 are equal.
func sameValue(a, b any) bool {
	if reflect.DeepEqual(a, b) {
		return true
	}
	x, err1 := json.Marshal(a)
	y, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && string(x) == string(y)
}

// holdReason applies submit_hold to a create.
func holdReason(submitHold string, hasPublished bool) string {
	switch submitHold {
	case "all":
		return "all_posts"
	case "first":
		if !hasPublished {
			return "first_post"
		}
	}
	return ""
}

// spendAllowance spends one credit of the contributor for a post, renew or
// feature (ledger_seam.go). allowanceID is the spend row, 0 when nothing was
// spent.
func spendAllowance(contributorID int64, kind, entityID string, pendingID int64) (allowanceID int64, ok bool) {
	return ledgerAllowance(contributorID, kind, entityID, pendingID, now())
}

// renewDate is max(today, current) + days as YYYY-MM-DD in UTC; a current
// date that is empty or unparsable counts as today.
func renewDate(today time.Time, current string, days int) string {
	base := today.UTC().Truncate(24 * time.Hour)
	if c, err := time.Parse("2006-01-02", current); err == nil && c.After(base) {
		base = c
	}
	return base.AddDate(0, 0, days).Format("2006-01-02")
}
