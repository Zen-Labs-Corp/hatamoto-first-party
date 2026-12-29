package main

import (
	"regexp"
	"strings"

	"hatamoto.dev/sdk"
)

// An episode whose audio file is private (a private folder or a private
// attachment: a library item with no public_url) is stored with a marker in
// place of its enclosure address, because the stored fragments are built by
// sync runs, where media.sign is not allowed. The public feed drops the
// marker with the whole enclosure; the private feed swaps it for a signed
// link once the member gate has passed.
const privateAudioPrefix = "urn:members-private-media:"

var privateAudioRe = regexp.MustCompile(`<enclosure url="` + regexp.QuoteMeta(privateAudioPrefix) + `([0-9a-f-]+)"[^>]*/>`)

// hasPrivateAudio reports whether body holds a marker.
func hasPrivateAudio(body string) bool { return strings.Contains(body, privateAudioPrefix) }

// stripPrivateAudio removes every marked enclosure: what the public feed and
// any feed without a link shows.
func stripPrivateAudio(body string) string {
	if !hasPrivateAudio(body) {
		return body
	}
	return privateAudioRe.ReplaceAllString(body, "")
}

// signPrivateAudio swaps each marked enclosure of body for a link minted by
// media.sign (original size, the longest life, at most MaxMediaSignIDs ids a
// call). It never fails the feed: on any host error (the grant missing, an
// older core, a wrong phase, an item that is no longer private) every marked
// enclosure is dropped, never replaced by a public address. ok is false when
// at least one enclosure was dropped.
func signPrivateAudio(body, origin string) (out string, ok bool) {
	ms := privateAudioRe.FindAllStringSubmatch(body, -1)
	if len(ms) == 0 {
		return body, true
	}
	var ids []string
	seen := map[string]bool{}
	for _, m := range ms {
		if !seen[m[1]] {
			seen[m[1]] = true
			ids = append(ids, m[1])
		}
	}
	urls := map[string]string{}
	for len(ids) > 0 {
		n := min(len(ids), sdk.MaxMediaSignIDs)
		var links []sdk.MediaLink
		err := callHost(sdk.FnMediaSign, sdk.MediaSignArgs{
			IDs: ids[:n], Size: sdk.MediaSizeOriginal, TTLSeconds: sdk.MaxMediaLinkTTL,
		}, &links)
		if err != nil {
			logWarn("podcast: private audio " + hostCode(err))
			urls = nil
			break
		}
		for _, l := range links {
			if l.URL != "" {
				urls[l.ID] = siteURL(origin, l.URL)
			}
		}
		ids = ids[n:]
	}
	ok = true
	out = privateAudioRe.ReplaceAllStringFunc(body, func(el string) string {
		id := privateAudioRe.FindStringSubmatch(el)[1]
		u := urls[id]
		if u == "" {
			ok = false
			return ""
		}
		return strings.Replace(el, privateAudioPrefix+id, xmlAttr(u), 1)
	})
	return out, ok
}

// dayETag is the validator of a private feed that holds signed links. The
// links live 24 hours, so the validator changes with the UTC day and an app
// that keeps getting 304 never holds a link older than its life. The cached
// body keeps the markers, never a link.
func dayETag(base, day string) string {
	return strings.TrimSuffix(base, `"`) + "-d" + day + `"`
}

// partialETag is the validator of a feed that lost an enclosure to a signing
// error. It never equals dayETag, so the next poll builds the feed again.
func partialETag(base string) string { return strings.TrimSuffix(base, `"`) + `-f"` }
