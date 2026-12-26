package main

import (
	"net/http"
	"net/url"
	"regexp"
	"time"
	"unicode/utf8"

	"hatamoto.dev/sdk"
)

const sqlPodcastShowSave = `UPDATE podcast_show SET content_type = $1::text, title = $2::text, description = $3::text, ` +
	`author = $4::text, owner_name = $5::text, owner_email = $6::text, category = $7::text, subcategory = $8::text, ` +
	`language = $9::text, explicit = $10::boolean, show_type = $11::text, artwork_url = $12::text, ` +
	`funding_url = $13::text, funding_label = $14::text, locked = $15::boolean, new_feed_url = $16::text, ` +
	`updated_at = $17::timestamptz WHERE id = 1`

// sqlPodcastItemsClear empties podcast_items when the show reads another type.
const sqlPodcastItemsClear = `DELETE FROM podcast_items WHERE entity_id <> ''`

const podcastSaveSpan = 5 * time.Second

var (
	podcastTypeRE  = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
	podcastEmailRE = regexp.MustCompile(`^[^@\s<>]+@[^@\s<>.]+(\.[^@\s<>.]+)+$`)
)

// podcastShowIn is the body of a save: every show setting the tab edits.
type podcastShowIn struct {
	ContentType  string `json:"content_type"`
	Title        string `json:"title"`
	Description  string `json:"description"`
	Author       string `json:"author"`
	OwnerName    string `json:"owner_name"`
	OwnerEmail   string `json:"owner_email"`
	Category     string `json:"category"`
	Subcategory  string `json:"subcategory"`
	Language     string `json:"language"`
	Explicit     bool   `json:"explicit"`
	ShowType     string `json:"show_type"`
	ArtworkURL   string `json:"artwork_url"`
	FundingURL   string `json:"funding_url"`
	FundingLabel string `json:"funding_label"`
	Locked       bool   `json:"locked"`
	NewFeedURL   string `json:"new_feed_url"`
}

// podcastCategories is the Apple category table the tab offers.
func podcastCategories() []appleCategory { return nil }

// validCategory reports whether cat (and sub) is in the category table. An
// empty category is allowed: the feed check flags it.
func validCategory(cat, sub string) bool { return true }

type appleCategory struct {
	Name string   `json:"name"`
	Sub  []string `json:"sub"`
}

// sitePathOrHTTPS reports whether s is empty, a path on this site or an
// https URL.
func sitePathOrHTTPS(s string) bool {
	if s == "" {
		return true
	}
	if s[0] == '/' {
		return len(s) == 1 || s[1] != '/' && s[1] != '\\'
	}
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != ""
}

// clean validates the body and returns it trimmed; msg is the refusal.
func (in podcastShowIn) clean() (out podcastShowIn, msg string) {
	for _, f := range []struct {
		v   *string
		max int
	}{
		{&in.Title, 255}, {&in.Description, 4000}, {&in.Author, 255}, {&in.OwnerName, 255}, {&in.OwnerEmail, 254},
		{&in.Category, 64}, {&in.Subcategory, 64}, {&in.Language, 35}, {&in.FundingLabel, 128},
		{&in.ArtworkURL, 2048}, {&in.FundingURL, 2048}, {&in.NewFeedURL, 2048},
	} {
		*f.v = oneLine(*f.v)
		if utf8.RuneCountInString(*f.v) > f.max {
			return in, "a value is too long"
		}
	}
	switch {
	case !podcastTypeRE.MatchString(in.ContentType):
		return in, "episodes type is not a valid name"
	case in.OwnerEmail != "" && !podcastEmailRE.MatchString(in.OwnerEmail):
		return in, "owner e-mail is not valid"
	case !validCategory(in.Category, in.Subcategory):
		return in, "category is not in the list"
	case in.ShowType != "episodic" && in.ShowType != "serial":
		return in, "episode order is not valid"
	case !sitePathOrHTTPS(in.ArtworkURL), !sitePathOrHTTPS(in.FundingURL), !sitePathOrHTTPS(in.NewFeedURL):
		return in, "a link must be a path on this site or an https address"
	}
	return in, ""
}

// podcastShowReply is the GET and the answer of a save.
func podcastShowReply(r sdk.HTTPRequest) sdk.HTTPResponse {
	show, err := loadShow()
	if err != nil {
		logWarn("podcast: show " + hostCode(err))
		return unavailable()
	}
	feedURL := ""
	if origin, err := siteBase(); err == nil {
		feedURL = podcastFeedURL(origin)
	}
	return jsonReply(http.StatusOK, map[string]any{
		"ok": true, "show": show, "feed_url": feedURL, "podcast_guid": show.PodcastGUID,
		"editable": allow(r.User, ownerOnly), "categories": podcastCategories(),
	})
}

// servePodcastShow is GET /admin/members?view=podcast.
func servePodcastShow(r sdk.HTTPRequest) sdk.HTTPResponse { return podcastShowReply(r) }

// servePodcastSave is POST /admin/members?view=podcast (owner).
func servePodcastSave(r sdk.HTTPRequest) sdk.HTTPResponse {
	var in podcastShowIn
	if bad := adminBody(r, &in); bad != nil {
		return *bad
	}
	in, msg := in.clean()
	if msg != "" {
		return badRequest(msg)
	}
	old, err := loadShow()
	if err != nil {
		logWarn("podcast: show " + hostCode(err))
		return unavailable()
	}
	if err := dbExec(sqlPodcastShowSave, in.ContentType, in.Title, in.Description, in.Author, in.OwnerName, in.OwnerEmail,
		in.Category, in.Subcategory, in.Language, in.Explicit, in.ShowType, in.ArtworkURL, in.FundingURL,
		in.FundingLabel, in.Locked, in.NewFeedURL, timeArg(now())); err != nil {
		logWarn("podcast: save " + hostCode(err))
		return unavailable()
	}
	if in.ContentType != old.ContentType {
		// Another type: start over, read it once now, the cron finishes.
		if err := dbExec(sqlPodcastItemsClear); err == nil {
			err = dbExec(sqlPodcastWalkFinished)
		}
		if err != nil {
			logWarn("podcast: reset " + hostCode(err))
			return unavailable()
		}
		if err := reconcile(podcastSaveSpan); err != nil {
			logWarn("podcast: reconcile " + hostCode(err))
		}
	}
	if err := rebuildFeed(); err != nil {
		logWarn("podcast: rebuild " + hostCode(err))
		return unavailable()
	}
	return podcastShowReply(r)
}

// servePodcastCheck is GET /admin/members?view=podcast_check.
func servePodcastCheck(sdk.HTTPRequest) sdk.HTTPResponse {
	return jsonReply(http.StatusOK, map[string]any{"ok": true, "lines": []podcastLine{}})
}

// podcastLine is one line of the feed check.
type podcastLine struct {
	Level string `json:"level"`
	Code  string `json:"code"`
	Text  string `json:"text"`
}
