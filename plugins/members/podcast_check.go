package main

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"hatamoto.dev/sdk"
)

// sqlPodcastCheckItems lists the public items for the feed check, newest
// first. The access level is an argument; gated entries never reach the check.
const sqlPodcastCheckItems = `SELECT coalesce(jsonb_agg(jsonb_build_object('title', c.title, 'guid', c.guid, 'problems', c.problems)), '[]'::jsonb) ` +
	`FROM (SELECT title, guid, problems FROM podcast_items WHERE access_level = $1::text ` +
	`ORDER BY published_at DESC NULLS LAST, entity_id LIMIT 1000) c`

const (
	artworkMin = 1400
	artworkMax = 3000

	// A feed under this many items cannot reach feedMaxBytes (items are
	// under 10 KB), so the size cap is only measured above it.
	podcastCapProbe = 100
	podcastNamed    = 10
)

// podcastLine is one line of the feed check.
type podcastLine struct {
	Level string `json:"level"`
	Code  string `json:"code"`
	Text  string `json:"text"`
}

type checkItem struct {
	Title    string   `json:"title"`
	GUID     string   `json:"guid"`
	Problems []string `json:"problems"`
}

func (c checkItem) has(problem string) bool {
	for _, p := range c.Problems {
		if p == problem || strings.HasPrefix(p, problem+":") {
			return true
		}
	}
	return false
}

// servePodcastCheck is GET /admin/members?view=podcast_check: what a
// directory would refuse. Read-only; public items only.
func servePodcastCheck(sdk.HTTPRequest) sdk.HTTPResponse {
	show, err := loadShow()
	if err != nil {
		logWarn("podcast: show " + hostCode(err))
		return unavailable()
	}
	var items []checkItem
	if err := dbJSON(sqlPodcastCheckItems, &items, podcastPublic); err != nil {
		logWarn("podcast: check " + hostCode(err))
		return unavailable()
	}
	var out []podcastLine
	add := func(level, code, text string) { out = append(out, podcastLine{level, code, text}) }
	checkArtwork(show, add)
	checkEpisodes(show, items, add)
	checkGUIDs(items, add)
	checkNotes(items, add)
	checkChannel(show, len(items), add)
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "lines": out})
}

func checkArtwork(show podcastShow, add func(level, code, text string)) {
	if show.ArtworkURL == "" {
		add("fail", "artwork", "No artwork: directories need a square image of 1400 to 3000 pixels")
		return
	}
	info, err := (&mediaLookup{}).find(show.ArtworkURL)
	switch {
	case errors.Is(err, errMediaDenied):
		add("warn", "artwork", "Artwork size unknown: allow media access for this plugin")
	case err != nil || info == nil:
		add("warn", "artwork", "Artwork size unknown: the image is not in the media library")
	case info.Width != info.Height:
		add("fail", "artwork", fmt.Sprintf("Artwork %d × %d is not square", info.Width, info.Height))
	case info.Width < artworkMin || info.Width > artworkMax:
		add("fail", "artwork", fmt.Sprintf("Artwork %d × %d: directories need 1400 to 3000 pixels", info.Width, info.Height))
	case info.MimeType != "image/jpeg" && info.MimeType != "image/png":
		add("fail", "artwork", "Artwork must be a JPEG or PNG image")
	default:
		add("ok", "artwork", fmt.Sprintf("Artwork %d × %d, square", info.Width, info.Height))
	}
}

func checkEpisodes(show podcastShow, items []checkItem, add func(level, code, text string)) {
	if len(items) == 0 {
		add("fail", "episodes", "No public episodes of type "+show.ContentType+" yet")
		return
	}
	noun := strconv.Itoa(len(items)) + " episodes"
	if len(items) == 1 {
		noun = "1 episode"
	}
	var bad []string
	denied := false
	var priv []string
	for _, it := range items {
		if it.has("private_audio") {
			priv = append(priv, it.Title)
		}
		if it.has("no_audio") || it.has("no_size") || it.has("no_type") {
			bad = append(bad, it.Title)
		}
		denied = denied || it.has("no_media_access")
	}
	if len(bad) == 0 {
		add("ok", "episodes", noun+" of type "+show.ContentType+", every one with audio size and type")
	} else {
		add("warn", "episodes", fmt.Sprintf("%d of %s lack audio, size or type: %s", len(bad), noun, named(bad)))
	}
	if len(priv) > 0 {
		add("warn", "private_audio", fmt.Sprintf("Public episodes whose audio is a private file get no audio in the public feed: %s", named(priv)))
	}
	if denied {
		add("warn", "media_access", "Allow media access for this plugin so sizes and types can be read from the library")
	}
}

// named lists up to podcastNamed titles.
func named(titles []string) string {
	more := ""
	if len(titles) > podcastNamed {
		more = fmt.Sprintf(" and %d more", len(titles)-podcastNamed)
		titles = titles[:podcastNamed]
	}
	return strings.Join(titles, ", ") + more
}

func checkGUIDs(items []checkItem, add func(level, code, text string)) {
	count := map[string]int{}
	var order []string
	kept := 0
	for _, it := range items {
		if count[it.GUID]++; count[it.GUID] == 2 {
			order = append(order, it.GUID)
		}
		if !strings.HasPrefix(it.GUID, "urn:uuid:") {
			kept++
		}
	}
	for _, g := range order {
		add("fail", "guid", fmt.Sprintf("Episode ID %s is used by %d episodes", truncRunes(g, 80), count[g]))
	}
	if len(order) == 0 && len(items) > 0 {
		text := "Episode IDs unique"
		if kept > 0 {
			text += fmt.Sprintf(" (%d kept from your old host)", kept)
		}
		add("ok", "guid", text)
	}
}

func checkNotes(items []checkItem, add func(level, code, text string)) {
	for _, it := range items {
		for _, p := range it.Problems {
			if n, ok := strings.CutPrefix(p, "notes_cut:"); ok {
				if v, err := strconv.Atoi(n); err == nil {
					add("warn", "notes", fmt.Sprintf("Episode %s notes are %s characters; apps cut at %s",
						truncRunes(it.Title, 80), groupDigits(v), groupDigits(notesMax)))
				}
			}
		}
	}
}

// groupDigits prints n with a comma between thousands.
func groupDigits(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func checkChannel(show podcastShow, count int, add func(level, code, text string)) {
	var info sdk.SiteInfo
	if err := callHost(sdk.FnSiteInfo, struct{}{}, &info); err != nil {
		logWarn("podcast: site info " + hostCode(err))
	}
	okParts := 0
	switch {
	case show.Category == "":
		add("fail", "category", "Category not set")
	case !validCategory(show.Category, show.Subcategory):
		add("fail", "category", "Category is not in the Apple Podcasts list")
	default:
		okParts++
	}
	switch {
	case show.OwnerEmail == "" && show.Locked:
		add("fail", "owner_email", "Owner e-mail not set: needed to lock the feed and to verify the show")
	case show.OwnerEmail == "":
		add("warn", "owner_email", "Owner e-mail not set: Apple Podcasts asks for one")
	default:
		okParts++
	}
	if show.Language == "" && info.Language == "" {
		add("fail", "language", "Language not set")
	} else {
		okParts++
	}
	if okParts == 3 {
		add("ok", "channel", "Category, owner e-mail and language set")
	}
	if _, err := siteBase(); err != nil {
		add("warn", "origin", "Site address not set: the feed cannot link to your site")
	}
	if count > podcastCapProbe {
		if _, _, left, err := assembleFeed(); err == nil && left > 0 {
			add("warn", "size", fmt.Sprintf("The feed is at its size limit: the %d oldest episodes are left out", left))
		}
	}
	if show.ReconcileCursor != "" {
		add("warn", "reconcile", "Still reading episodes: the list completes within the hour")
	}
}
